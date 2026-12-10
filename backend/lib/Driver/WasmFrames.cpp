// WasmFrames.cpp: a frame stack in the module, for stacks on any wasm host.
//
// wasm has no instruction that reads the call stack, and a plain WASI host
// (wasmtime, wasmer, node's WASI) offers no import that does. So
// runtime.Callers, tracebacks and the block and mutex profiles had no frames
// there. With MARMOT_WASM_FRAMES=1 every function that makes calls pushes one
// word on a frame stack, an array per goroutine whose top is the wasm global
// __marmot_ftop:
//
//   entry:          T = __marmot_ftop; if (T & kSegMask) == 0: T = grow(T)
//                   __marmot_ftop = T + 4
//   before a call:  *T = &site (a line word of the function's site block)
//   after setjmp:   __marmot_ftop = T + 4 (a longjmp left a deeper top)
//   at a return:    __marmot_ftop = the T read at entry
//
// The stack is a list of segments of kSeg bytes, aligned to their size: a
// top at a segment boundary (or 0) asks __marmot_frames_grow for the next
// segment (wasm-frames.o). A function needs no shadow stack frame for this,
// so the stack limit checks stay where they were. Before a tail call the
// frame goes too.
//
// The site block of a function is a constant in the data section
// "marmot_sites":
//
//   u32 magic "MFR1", u32 nsites, u32 name, u32 file, u32 line[nsites]
//
// name and file point to NUL terminated strings; each line is the line of the
// call in the function (the outermost line of an inlined call). The address of
// a line word is the site's "pc". The runtime (wasm-frames.o, linked with the
// switch) walks the stack and builds the pc table from the blocks.
//
// MARMOT_WASM_FRAMES=fn stores the function's one site at entry and nothing
// before calls: names in profiles and tracebacks, no lines, less code.
//
// The goroutine switch must keep each goroutine's top: in a module that holds
// the runtime (release: the runtime bitcode is linked in), the pass renames
// rt_ctx_switch and rt_ctx_init_wasm to __real_* and calls __wrap_*, which
// wasm-frames.o defines; dev links do the same with wasm-ld --wrap.

#include "llvm/IR/BasicBlock.h"
#include "llvm/IR/Constants.h"
#include "llvm/IR/DebugInfoMetadata.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/MDBuilder.h"
#include "llvm/IR/Module.h"
#include "llvm/TargetParser/Triple.h"

#include <cstdlib>
#include <cstring>
#include <string>

namespace {

// The segment size of the frame stack; wasm-frames.o uses the same.
constexpr uint32_t kSeg = 2048;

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

// The runtime's switch code runs with the shadow stack moved or unwinding,
// and the frame stack's own code runs below it: no push there.
bool skipFunction(llvm::Function &f) {
  if (f.isDeclaration() || f.hasFnAttribute(llvm::Attribute::Naked))
    return true;
  llvm::StringRef n = f.getName();
  return n == "ctx_run" || n == "rt_ctx_switch" || n == "rt_spill_regs" || n == "unwind_to" ||
         n == "rt_ctx_init_wasm" || n.starts_with("jspi_") || n.starts_with("__marmot_frames") ||
         n.starts_with("__wrap_") || n.starts_with("__real_") || n == "rt_wasm_host_callers" ||
         n == "rt_wasm_host_pcln";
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

// In a module that defines fn (the runtime bitcode), rename the definition
// to __real_<fn> and send every call to __wrap_<fn>, as wasm-ld --wrap does.
void wrap(llvm::Module &m, llvm::StringRef fn) {
  llvm::Function *f = m.getFunction(fn);
  if (!f || f->isDeclaration())
    return;
  llvm::FunctionCallee w = m.getOrInsertFunction(("__wrap_" + fn).str(), f->getFunctionType());
  f->setName("__real_" + fn);
  f->replaceUsesWithIf(w.getCallee(), [](llvm::Use &u) { return llvm::isa<llvm::CallBase>(u.getUser()); });
}

} // namespace

bool marmotWasmFrames(llvm::Module &m) {
  llvm::Triple triple(m.getTargetTriple());
  if (!triple.isWasm())
    return true;
  Mode mode = frameMode();
  if (mode == Mode::Off)
    return true;
  wrap(m, "rt_ctx_switch");
  wrap(m, "rt_ctx_init_wasm");
  llvm::LLVMContext &ctx = m.getContext();
  llvm::Type *i32 = llvm::Type::getInt32Ty(ctx);
  llvm::PointerType *ptr = llvm::PointerType::get(ctx, 0);
  llvm::Type *ip = m.getDataLayout().getIntPtrType(ctx);
  llvm::GlobalVariable *top = m.getGlobalVariable("__marmot_ftop");
  if (!top)
    // A wasm global (address space 1), which wasm-frames.o defines.
    top = new llvm::GlobalVariable(m, ip, false, llvm::GlobalValue::ExternalLinkage, nullptr, "__marmot_ftop",
                                   nullptr, llvm::GlobalValue::NotThreadLocal, 1);
  llvm::AttributeList growAttrs =
      llvm::AttributeList().addFnAttribute(ctx, llvm::Attribute::NoUnwind).addFnAttribute(ctx, llvm::Attribute::Cold);
  llvm::FunctionCallee grow = m.getOrInsertFunction("__marmot_frames_grow", growAttrs, ip, ip);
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
    // Entry: T, the next segment at a boundary, the push.
    llvm::BasicBlock *old = &f.getEntryBlock();
    llvm::BasicBlock *entry = llvm::BasicBlock::Create(ctx, "frames.entry", &f, old);
    llvm::BasicBlock *growBB = llvm::BasicBlock::Create(ctx, "frames.grow", &f, old);
    llvm::BasicBlock *push = llvm::BasicBlock::Create(ctx, "frames.push", &f, old);
    // Static allocas stay in the entry block.
    llvm::SmallVector<llvm::AllocaInst *, 16> statics;
    for (llvm::Instruction &inst : *old)
      if (auto *a = llvm::dyn_cast<llvm::AllocaInst>(&inst); a && a->isStaticAlloca())
        statics.push_back(a);
    for (llvm::AllocaInst *a : statics)
      a->moveBefore(*entry, entry->end());
    llvm::IRBuilder<> b(entry);
    b.SetCurrentDebugLocation(loc);
    llvm::Value *t0 = b.CreateLoad(ip, top, "frames.top");
    llvm::Value *atBoundary = b.CreateICmpEQ(b.CreateAnd(t0, kSeg - 1), llvm::ConstantInt::get(ip, 0));
    llvm::MDBuilder md(ctx);
    b.CreateCondBr(atBoundary, growBB, push, md.createUnlikelyBranchWeights());
    b.SetInsertPoint(growBB);
    llvm::Value *t1 = b.CreateCall(grow, {t0});
    b.CreateBr(push);
    b.SetInsertPoint(push);
    llvm::PHINode *t = b.CreatePHI(ip, 2, "frames.slot");
    t->addIncoming(t0, entry);
    t->addIncoming(t1, growBB);
    llvm::Value *next = b.CreateAdd(t, llvm::ConstantInt::get(ip, 4));
    b.CreateStore(next, top);
    llvm::Value *slot = b.CreateIntToPtr(t, ptr);
    if (mode == Mode::Fn)
      b.CreateStore(site(0), slot);
    b.CreateBr(old);
    // Each call: its site; after setjmp, the push again.
    for (unsigned i = 0; i < calls.size(); i++) {
      llvm::CallBase *cb = calls[i];
      if (mode == Mode::Sites) {
        llvm::IRBuilder<> cbld(cb);
        cbld.CreateStore(site(i), slot);
      }
      if (cb->hasFnAttr(llvm::Attribute::ReturnsTwice))
        if (auto *ci = llvm::dyn_cast<llvm::CallInst>(cb)) {
          llvm::IRBuilder<> after(ci->getNextNode());
          after.CreateStore(next, top);
        }
    }
    // Each return, and each tail call (its frame goes first): pop.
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
      rb.CreateStore(t0, top);
    }
  }
  return true;
}
