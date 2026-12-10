// WasmFrames.cpp: a frame stack in the module, for stacks on any wasm host.
//
// wasm has no instruction that reads the call stack, and a plain WASI host
// (wasmtime, wasmer, node's WASI) offers no import that does. So
// runtime.Callers, tracebacks and the block and mutex profiles had no frames
// there. With MARMOT_WASM_FRAMES=1 every function that makes calls pushes a
// slot of two words on a frame stack, an array per goroutine whose top is the
// wasm global __marmot_ftop, and keeps the index of its current call in the
// wasm global __marmot_fsite:
//
//   entry:          T = __marmot_frames_push(&block): a slot {block, the
//                   caller's __marmot_fsite}; __marmot_ftop = T + 8
//   before call i:  __marmot_fsite = i (the index of the call's line)
//   after setjmp, in a landing pad:  __marmot_ftop = T + 8 (a longjmp or an
//                   exception left a deeper top)
//   at a return:    __marmot_ftop = T
//
// So a call costs one global.set of a small constant. The site of the
// innermost frame is __marmot_fsite; the site of each other frame is the
// value its callee's slot saved. The push is a call (wasm-frames.o): it
// moves to a new segment of the stack when one is full. A function needs no
// shadow stack frame for this, so the stack limit checks stay where they
// were. Before a tail call the frame goes too.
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
// MARMOT_WASM_FRAMES=fn has one site per function (its first line) and stores
// nothing before calls: names in profiles and tracebacks, no lines, less code.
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

// The runtime's switch code runs with the shadow stack moved or unwinding,
// and the frame stack's own code runs below it: no push there.
bool skipFunction(llvm::Function &f) {
  if (f.isDeclaration() || f.hasFnAttribute(llvm::Attribute::Naked))
    return true;
  llvm::StringRef n = f.getName();
  return n == "ctx_run" || n == "rt_ctx_switch" || n == "rt_spill_regs" || n == "unwind_to" ||
         n == "rt_ctx_init_wasm" || n.starts_with("jspi_") || n.starts_with("__marmot_frames") ||
         n.starts_with("__wrap_") || n.starts_with("__real_") || n == "rt_wasm_host_callers" ||
         n == "rt_wasm_host_pcln" || n == "frames_start";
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
  // Wasm globals (address space 1), which wasm-frames.o defines.
  auto wasmGlobal = [&](const char *name) {
    if (llvm::GlobalVariable *g = m.getGlobalVariable(name))
      return g;
    return new llvm::GlobalVariable(m, ip, false, llvm::GlobalValue::ExternalLinkage, nullptr, name, nullptr,
                                    llvm::GlobalValue::NotThreadLocal, 1);
  };
  llvm::GlobalVariable *top = wasmGlobal("__marmot_ftop");
  llvm::GlobalVariable *site = wasmGlobal("__marmot_fsite");
  llvm::AttributeList pushAttrs = llvm::AttributeList().addFnAttribute(ctx, llvm::Attribute::NoUnwind);
  llvm::FunctionCallee pushFn = m.getOrInsertFunction("__marmot_frames_push", pushAttrs, ip, ptr);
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
    llvm::DebugLoc loc;
    if (sp)
      loc = llvm::DILocation::get(ctx, 0, 0, sp);
    // Entry: the push, after the static allocas.
    llvm::BasicBlock &entry = f.getEntryBlock();
    llvm::BasicBlock::iterator at = entry.getFirstInsertionPt();
    while (at != entry.end() && llvm::isa<llvm::AllocaInst>(*at) &&
           llvm::cast<llvm::AllocaInst>(*at).isStaticAlloca())
      ++at;
    llvm::IRBuilder<> b(&entry, at);
    b.SetCurrentDebugLocation(loc);
    llvm::Value *t = b.CreateCall(pushFn, {block}, "frames.slot");
    llvm::Value *next = nullptr;
    auto repush = [&](llvm::IRBuilder<> &bld) {
      if (!next) {
        llvm::IRBuilder<> nb(llvm::cast<llvm::Instruction>(t)->getNextNode());
        next = nb.CreateAdd(t, llvm::ConstantInt::get(ip, 8), "frames.next");
      }
      bld.CreateStore(next, top);
    };
    // Each call: its index in the site global; after setjmp, the push again.
    for (unsigned i = 0; i < calls.size(); i++) {
      llvm::CallBase *cb = calls[i];
      if (mode == Mode::Sites) {
        llvm::IRBuilder<> cbld(cb);
        cbld.CreateStore(llvm::ConstantInt::get(ip, i), site);
      }
      if (cb->hasFnAttr(llvm::Attribute::ReturnsTwice))
        if (auto *ci = llvm::dyn_cast<llvm::CallInst>(cb)) {
          llvm::IRBuilder<> after(ci->getNextNode());
          repush(after);
        }
    }
    // An exception that unwound callees skipped their pops: each landing
    // pad sets the top again.
    for (llvm::BasicBlock &bb : f) {
      if (!bb.isEHPad() || llvm::isa<llvm::CatchSwitchInst>(*bb.getFirstNonPHIIt()))
        continue;
      llvm::IRBuilder<> pb(&bb, std::next(bb.getFirstNonPHIIt()));
      pb.SetCurrentDebugLocation(loc);
      repush(pb);
    }
    // Each return, and each tail call (its frame goes first): pop.
    for (llvm::BasicBlock &bb : f) {
      llvm::Instruction *term = bb.getTerminator();
      if (!term || !llvm::isa<llvm::ReturnInst>(term))
        continue;
      llvm::Instruction *popAt = term;
      if (llvm::CallInst *tc = bb.getTerminatingMustTailCall())
        popAt = tc;
      else if (auto *prev = llvm::dyn_cast_or_null<llvm::CallInst>(term->getPrevNode()); prev && prev->isTailCall())
        prev->setTailCallKind(llvm::CallInst::TCK_None);
      llvm::IRBuilder<> rb(popAt);
      rb.SetCurrentDebugLocation(loc);
      rb.CreateStore(t, top);
    }
  }
  return true;
}
