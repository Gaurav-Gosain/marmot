// WasmStackCheck.cpp: stack limit checks on wasm.
//
// A goroutine's shadow stack (the part of the stack in linear memory, below
// the __stack_pointer global) has a fixed size on wasm, and WASI has no
// guard pages: a frame below the bottom of the stack overwrote the memory
// there (the heap) with no error. Every function whose frame may pass the
// limit now compares the stack pointer after its prologue with the wasm
// global __marmot_stack_limit, which the runtime sets to the bottom of the
// running context's stack plus a margin (arch_wasm32.c), and calls
// rt_stack_overflow below it: gc's "goroutine stack exceeds" report.
//
// A function with no frame needs no check: its callees check their own.
// A leaf with a frame of at most kLeafFrame bytes needs none either: the
// margin below the limit holds it, as gc's nosplit leaves use the stack
// guard. The margin also holds the C runtime's frames in dev builds, whose
// runtime objects come from clang without these checks (release builds
// link the runtime bitcode, which gets them here).
//
// The check reads the stack pointer after the prologue (llvm.stacksave,
// the prologue's own value), so it costs a global.get, a compare and a
// branch. Static allocas move into a new entry block that holds the check,
// so they stay static. A dynamic alloca gets a check of its own.
//
// MARMOT_WASM_STACKCHECK=0 leaves the checks out (size and speed
// comparisons).

#include "llvm/IR/BasicBlock.h"
#include "llvm/IR/DebugInfoMetadata.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/MDBuilder.h"
#include "llvm/IR/Module.h"
#include "llvm/TargetParser/Triple.h"

#include <cstdlib>
#include <cstring>

namespace {

// The largest frame of a leaf function that runs without a check. The
// runtime's margin (RT_WASM_STACK_MARGIN, arch_wasm32.c) is larger.
constexpr uint64_t kLeafFrame = 512;

struct Frame {
  uint64_t size = 0;    // static allocas, aligned
  bool calls = false;   // calls a function (not an intrinsic)
  bool dynamic = false; // has an alloca that is not static
};

Frame frameOf(llvm::Function &f) {
  Frame fr;
  const llvm::DataLayout &dl = f.getDataLayout();
  for (llvm::BasicBlock &bb : f)
    for (llvm::Instruction &inst : bb) {
      if (auto *a = llvm::dyn_cast<llvm::AllocaInst>(&inst)) {
        if (!a->isStaticAlloca()) {
          fr.dynamic = true;
          continue;
        }
        std::optional<llvm::TypeSize> sz = a->getAllocationSize(dl);
        uint64_t n = sz ? sz->getFixedValue() : 0;
        uint64_t al = a->getAlign().value();
        fr.size = (fr.size + n + al - 1) / al * al;
        continue;
      }
      auto *cb = llvm::dyn_cast<llvm::CallBase>(&inst);
      if (!cb || cb->isInlineAsm() || llvm::isa<llvm::IntrinsicInst>(cb))
        continue;
      fr.calls = true;
      // Arguments passed by value and variadic calls get stack memory in
      // the caller's frame at code generation.
      for (unsigned i = 0; i < cb->arg_size(); i++)
        if (llvm::Type *t = cb->getParamByValType(i))
          fr.size += dl.getTypeAllocSize(t);
      if (cb->getFunctionType()->isVarArg())
        fr.size += 8 * cb->arg_size();
    }
  return fr;
}

// The branch to the overflow call: cold.
void checkAt(llvm::IRBuilder<> &b, llvm::Value *sp, llvm::GlobalVariable *limit, llvm::BasicBlock *cont,
             llvm::BasicBlock *over) {
  llvm::Type *ip = limit->getValueType();
  llvm::Value *spi = b.CreatePtrToInt(sp, ip);
  llvm::Value *lim = b.CreateLoad(ip, limit);
  llvm::Value *below = b.CreateICmpULT(spi, lim);
  llvm::MDBuilder md(b.getContext());
  b.CreateCondBr(below, over, cont, md.createUnlikelyBranchWeights());
}

} // namespace

bool marmotWasmStackChecks(llvm::Module &m) {
  llvm::Triple triple(m.getTargetTriple());
  if (!triple.isWasm())
    return true;
  if (const char *e = getenv("MARMOT_WASM_STACKCHECK"); e && !strcmp(e, "0"))
    return true;
  llvm::LLVMContext &ctx = m.getContext();
  llvm::Type *ip = m.getDataLayout().getIntPtrType(ctx);
  llvm::GlobalVariable *limit = nullptr;
  llvm::FunctionCallee overflow;
  for (llvm::Function &f : m) {
    if (f.isDeclaration() || f.getName() == "rt_stack_overflow" || f.hasFnAttribute(llvm::Attribute::Naked))
      continue;
    Frame fr = frameOf(f);
    if (!fr.dynamic && (fr.size == 0 || (!fr.calls && fr.size <= kLeafFrame)))
      continue;
    if (!limit) {
      limit = m.getGlobalVariable("__marmot_stack_limit");
      if (!limit)
        // A wasm global (address space 1), which the runtime defines.
        limit = new llvm::GlobalVariable(m, ip, false, llvm::GlobalValue::ExternalLinkage, nullptr,
                                         "__marmot_stack_limit", nullptr,
                                         llvm::GlobalValue::NotThreadLocal, 1);
      llvm::AttributeList attrs = llvm::AttributeList()
                                      .addFnAttribute(ctx, llvm::Attribute::NoReturn)
                                      .addFnAttribute(ctx, llvm::Attribute::NoUnwind)
                                      .addFnAttribute(ctx, llvm::Attribute::Cold);
      overflow = m.getOrInsertFunction("rt_stack_overflow", attrs, llvm::Type::getVoidTy(ctx));
    }
    llvm::DebugLoc loc;
    if (llvm::DISubprogram *sp = f.getSubprogram())
      loc = llvm::DILocation::get(ctx, 0, 0, sp);
    // The overflow call, shared by the checks of f.
    llvm::BasicBlock *over = llvm::BasicBlock::Create(ctx, "stack.overflow", &f);
    {
      llvm::IRBuilder<> b(over);
      b.SetCurrentDebugLocation(loc);
      llvm::CallInst *c = b.CreateCall(overflow);
      c->setDoesNotReturn();
      b.CreateUnreachable();
    }
    // A new entry block: the static allocas, then the check.
    llvm::BasicBlock *old = &f.getEntryBlock();
    llvm::BasicBlock *entry = llvm::BasicBlock::Create(ctx, "stack.check", &f, old);
    llvm::SmallVector<llvm::AllocaInst *, 16> statics;
    for (llvm::Instruction &inst : *old)
      if (auto *a = llvm::dyn_cast<llvm::AllocaInst>(&inst); a && a->isStaticAlloca())
        statics.push_back(a);
    for (llvm::AllocaInst *a : statics)
      a->moveBefore(*entry, entry->end());
    {
      llvm::IRBuilder<> b(entry);
      b.SetCurrentDebugLocation(loc);
      llvm::Value *sp = b.CreateStackSave();
      checkAt(b, sp, limit, old, over);
    }
    // Each dynamic alloca: the new stack pointer is its address.
    llvm::SmallVector<llvm::AllocaInst *, 4> dyn;
    for (llvm::BasicBlock &bb : f)
      for (llvm::Instruction &inst : bb)
        if (auto *a = llvm::dyn_cast<llvm::AllocaInst>(&inst); a && !a->isStaticAlloca())
          dyn.push_back(a);
    for (llvm::AllocaInst *a : dyn) {
      llvm::BasicBlock *bb = a->getParent();
      llvm::BasicBlock *rest = bb->splitBasicBlock(std::next(a->getIterator()), "stack.dyn");
      bb->getTerminator()->eraseFromParent();
      llvm::IRBuilder<> b(bb);
      b.SetCurrentDebugLocation(loc);
      checkAt(b, a, limit, rest, over);
    }
  }
  return true;
}
