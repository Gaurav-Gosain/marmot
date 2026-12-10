// WasmFrames.cpp: a frame chain in the module, for stacks on any wasm host.
//
// wasm has no instruction that reads the call stack, and a plain WASI host
// (wasmtime, wasmer, node's WASI) offers no import that does. So
// runtime.Callers, tracebacks and the block and mutex profiles had no frames
// there. With MARMOT_WASM_FRAMES=1 every function that makes calls keeps a
// record of two words in its frame, linked through the wasm global
// __marmot_frame:
//
//   entry:          rec.prev = __marmot_frame; __marmot_frame = &rec
//   before a call:  rec.site = &site (a word of the function's site block)
//   at a return:    __marmot_frame = rec.prev
//   after setjmp:   __marmot_frame = &rec (a longjmp left a deeper record)
//
// Before a tail call the record goes too. The site block of a function is a
// constant in the data section "marmot_sites":
//
//   u32 magic "MFR1", u32 nsites, u32 name, u32 file, u32 line[nsites]
//
// name and file point to NUL terminated strings; each line is the line of the
// call in the function (the outermost line of an inlined call). The address of
// a line word is the site's "pc". The runtime (wasm-frames.o, linked with the
// switch) walks the chain and builds the pc table from the blocks.
//
// MARMOT_WASM_FRAMES=fn stores the function's one site at entry and nothing
// before calls: names in profiles and tracebacks, no lines, less code.
//
// The pass runs before the stack limit checks, which then see the record's
// frame.

#include "llvm/IR/BasicBlock.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/DebugInfoMetadata.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/Module.h"
#include "llvm/TargetParser/Triple.h"

#include <cstdlib>
#include <cstring>
#include <string>

namespace {

enum class Mode { Off, Sites, Fn };

Mode frameMode() {
  const char *e = getenv("MARMOT_WASM_FRAMES");
  if (!e || !*e || !strcmp(e, "0"))
    return Mode::Off;
  if (!strcmp(e, "fn"))
    return Mode::Fn;
  return Mode::Sites;
}

// Calls that need no site: intrinsics and inline assembly.
bool realCall(llvm::Instruction &inst) {
  auto *cb = llvm::dyn_cast<llvm::CallBase>(&inst);
  return cb && !cb->isInlineAsm() && !llvm::isa<llvm::IntrinsicInst>(cb);
}

// The runtime's switch code runs with the shadow stack moved or unwinding:
// no record there (arch_wasm32.c, jspi_wasm32.c).
bool skipFunction(llvm::Function &f) {
  if (f.isDeclaration() || f.hasFnAttribute(llvm::Attribute::Naked))
    return true;
  llvm::StringRef n = f.getName();
  return n == "ctx_run" || n == "rt_ctx_switch" || n == "rt_spill_regs" || n == "unwind_to" ||
         n.starts_with("jspi_") || n == "rt_wasm_host_callers" || n == "rt_wasm_host_pcln";
}

std::string funcName(llvm::Function &f) {
  if (llvm::DISubprogram *sp = f.getSubprogram()) {
    if (!sp->getLinkageName().empty())
      return sp->getLinkageName().str();
    if (!sp->getName().empty())
      return sp->getName().str();
  }
  return f.getName().str();
}

std::string fileName(llvm::DIScope *s) {
  if (!s)
    return "";
  std::string file = s->getFilename().str(), dir = s->getDirectory().str();
  if (file.empty() || file[0] == '/' || dir.empty())
    return file;
  return dir + "/" + file;
}

// The line of a call in its physical function: the outermost location of an
// inlined call.
unsigned callLine(llvm::Instruction &inst, llvm::DISubprogram *sp) {
  llvm::DILocation *loc = inst.getDebugLoc().get();
  if (!loc)
    return sp ? sp->getLine() : 0;
  while (llvm::DILocation *at = loc->getInlinedAt())
    loc = at;
  return loc->getLine();
}

llvm::Constant *cstring(llvm::Module &m, llvm::StringMap<llvm::Constant *> &cache, const std::string &s) {
  auto [it, fresh] = cache.try_emplace(s, nullptr);
  if (fresh) {
    llvm::Constant *init = llvm::ConstantDataArray::getString(m.getContext(), s, true);
    auto *g = new llvm::GlobalVariable(m, init->getType(), true, llvm::GlobalValue::PrivateLinkage, init,
                                       ".marmot.frames.str");
    g->setUnnamedAddr(llvm::GlobalValue::UnnamedAddr::Global);
    g->setAlignment(llvm::Align(1));
    it->second = g;
  }
  return it->second;
}

} // namespace

bool marmotWasmFrames(llvm::Module &m) {
  llvm::Triple triple(m.getTargetTriple());
  if (!triple.isWasm())
    return true;
  Mode mode = frameMode();
  if (mode == Mode::Off)
    return true;
  llvm::LLVMContext &ctx = m.getContext();
  llvm::Type *i32 = llvm::Type::getInt32Ty(ctx);
  llvm::PointerType *ptr = llvm::PointerType::get(ctx, 0);
  llvm::Type *ip = m.getDataLayout().getIntPtrType(ctx);
  llvm::StructType *recTy = llvm::StructType::get(ctx, {ptr, ptr});
  llvm::GlobalVariable *head = m.getGlobalVariable("__marmot_frame");
  if (!head)
    // A wasm global (address space 1), which wasm-frames.o defines.
    head = new llvm::GlobalVariable(m, ip, false, llvm::GlobalValue::ExternalLinkage, nullptr, "__marmot_frame",
                                    nullptr, llvm::GlobalValue::NotThreadLocal, 1);
  llvm::StringMap<llvm::Constant *> strs;
  llvm::SmallVector<llvm::Function *, 0> funcs;
  for (llvm::Function &f : m)
    if (!skipFunction(f))
      funcs.push_back(&f);
  for (llvm::Function *fp : funcs) {
    llvm::Function &f = *fp;
    llvm::SmallVector<llvm::CallBase *, 16> calls;
    for (llvm::BasicBlock &bb : f)
      for (llvm::Instruction &inst : bb)
        if (realCall(inst))
          calls.push_back(llvm::cast<llvm::CallBase>(&inst));
    if (calls.empty())
      continue;
    llvm::DISubprogram *sp = f.getSubprogram();
    // The site block.
    llvm::SmallVector<llvm::Constant *, 16> lines;
    if (mode == Mode::Fn)
      lines.push_back(llvm::ConstantInt::get(i32, sp ? sp->getLine() : 0));
    else
      for (llvm::CallBase *cb : calls)
        lines.push_back(llvm::ConstantInt::get(i32, callLine(*cb, sp)));
    llvm::ArrayType *linesTy = llvm::ArrayType::get(i32, lines.size());
    llvm::StructType *blockTy = llvm::StructType::get(ctx, {i32, i32, ptr, ptr, linesTy});
    llvm::Constant *init = llvm::ConstantStruct::get(
        blockTy, {llvm::ConstantInt::get(i32, 0x3152464d), // "MFR1"
                  llvm::ConstantInt::get(i32, lines.size()), cstring(m, strs, funcName(f)),
                  cstring(m, strs, fileName(sp ? sp->getFile() : nullptr)),
                  llvm::ConstantArray::get(linesTy, lines)});
    auto *block = new llvm::GlobalVariable(m, blockTy, true, llvm::GlobalValue::PrivateLinkage, init,
                                           ".marmot.frames.block");
    block->setSection("marmot_sites");
    block->setAlignment(llvm::Align(4));
    auto site = [&](unsigned i) {
      return llvm::ConstantExpr::getInBoundsGetElementPtr(
          blockTy, block,
          llvm::ArrayRef<llvm::Constant *>{llvm::ConstantInt::get(i32, 0), llvm::ConstantInt::get(i32, 4),
                                           llvm::ConstantInt::get(i32, i)});
    };
    llvm::DebugLoc loc;
    if (sp)
      loc = llvm::DILocation::get(ctx, 0, 0, sp);
    // The record, a static alloca in the entry block, linked at entry.
    llvm::BasicBlock &entry = f.getEntryBlock();
    llvm::IRBuilder<> b(&entry, entry.getFirstInsertionPt());
    b.SetCurrentDebugLocation(loc);
    llvm::AllocaInst *rec = b.CreateAlloca(recTy, nullptr, "frame.rec");
    llvm::Value *prevSlot = b.CreateStructGEP(recTy, rec, 0);
    llvm::Value *siteSlot = b.CreateStructGEP(recTy, rec, 1);
    llvm::Value *recInt = b.CreatePtrToInt(rec, ip);
    b.CreateStore(b.CreateIntToPtr(b.CreateLoad(ip, head), ptr), prevSlot);
    b.CreateStore(recInt, head);
    if (mode == Mode::Fn)
      b.CreateStore(site(0), siteSlot);
    // Each call: its site; after setjmp, the record again.
    for (unsigned i = 0; i < calls.size(); i++) {
      llvm::CallBase *cb = calls[i];
      if (mode == Mode::Sites) {
        llvm::IRBuilder<> cbld(cb);
        cbld.CreateStore(site(i), siteSlot);
      }
      if (cb->hasFnAttr(llvm::Attribute::ReturnsTwice)) {
        if (auto *ci = llvm::dyn_cast<llvm::CallInst>(cb)) {
          llvm::IRBuilder<> after(ci->getNextNode());
          after.CreateStore(after.CreatePtrToInt(rec, ip), head);
        }
      }
    }
    // Each return, and each tail call (its frame goes first): unlink.
    for (llvm::BasicBlock &bb : f) {
      llvm::Instruction *term = bb.getTerminator();
      if (!term || !llvm::isa<llvm::ReturnInst>(term))
        continue;
      llvm::Instruction *at = term;
      if (llvm::CallInst *tc = bb.getTerminatingMustTailCall())
        at = tc;
      else if (auto *prev = llvm::dyn_cast_or_null<llvm::CallInst>(term->getPrevNode()); prev && prev->isTailCall())
        prev->setTailCallKind(llvm::CallInst::TCK_None);
      llvm::IRBuilder<> rb(at);
      rb.SetCurrentDebugLocation(loc);
      rb.CreateStore(rb.CreatePtrToInt(rb.CreateLoad(ptr, prevSlot), ip), head);
    }
  }
  return true;
}
