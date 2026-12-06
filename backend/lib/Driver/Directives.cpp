// Directives.cpp: the backend half of the //marmot:fastmath and
// //marmot:target directives (see Directives.h and
// internal/codegen/marmotdirective.go).
#include "marmot/Driver/Directives.h"

#include "llvm/ADT/STLExtras.h"
#include "llvm/ADT/SmallVector.h"
#include "llvm/ADT/StringExtras.h"
#include "llvm/IR/DebugInfoMetadata.h"
#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/InstIterator.h"
#include "llvm/IR/Module.h"
#include "llvm/IR/Operator.h"
#include "llvm/TargetParser/Triple.h"
#include "llvm/Transforms/Utils/Cloning.h"

#include <functional>

using namespace llvm;

namespace marmot {

// cpuLevel is the x86-64 psABI level of a "target-cpu" value, or 0 for a
// named CPU (native, skylake): such a build already has the units it has.
static unsigned cpuLevel(StringRef cpu) {
  if (cpu.empty() || cpu == "x86-64" || cpu == "generic")
    return 1;
  if (cpu.consume_front("x86-64-v")) {
    unsigned n = 0;
    if (!cpu.getAsInteger(10, n) && n >= 1 && n <= 4)
      return n;
  }
  return 0;
}

// returnsInRegs reports whether the x86-64 C calling convention returns a
// value of type t in registers, for code compiled for level: at most three
// integer registers (an i128 takes two) and four vector registers (a float
// or a double takes one, a vector one per 128 bits, or per 256 bits from
// v3). Otherwise LLVM returns it through a hidden pointer, and a musttail
// call cannot forward that ("failed to perform tail call elimination on a
// call site marked musttail"). The limits were measured with llc; unknown
// types count as not fitting.
//
// Vector results and arguments would differ between the copies (xmm0:xmm1
// at the baseline, ymm0 from v3), but Go signatures never carry LLVM vector
// types: Go arrays lower to LLVM arrays, and the vector values of package
// cpu's intrinsics (codegen intrinsics.go) stay inside function bodies. A
// frontend that passes vectors across calls must keep them out of
// //marmot:target functions or give them one ABI.
static bool returnsInRegs(Type *t, unsigned level) {
  unsigned ints = 0, vecs = 0;
  unsigned vbits = level >= 3 ? 256 : 128;
  std::function<bool(Type *)> walk = [&](Type *t) {
    if (auto *st = dyn_cast<StructType>(t))
      return llvm::all_of(st->elements(), walk);
    if (auto *at = dyn_cast<ArrayType>(t)) {
      if (at->getNumElements() > 4)
        return false;
      for (uint64_t i = 0; i < at->getNumElements(); i++)
        if (!walk(at->getElementType()))
          return false;
      return true;
    }
    if (t->isPointerTy() || (t->isIntegerTy() && t->getIntegerBitWidth() <= 64))
      return ++ints <= 3;
    if (t->isIntegerTy(128))
      return (ints += 2) <= 3;
    if (t->isFloatTy() || t->isDoubleTy())
      return ++vecs <= 4;
    if (auto *vt = dyn_cast<FixedVectorType>(t)) {
      unsigned bits = vt->getPrimitiveSizeInBits().getFixedValue();
      return bits > 0 && (vecs += (bits + vbits - 1) / vbits) <= 4;
    }
    return false;
  };
  return t->isVoidTy() || walk(t);
}

PreservedAnalyses TargetCopiesPass::run(Module &m, ModuleAnalysisManager &) {
  SmallVector<Function *, 8> fns;
  for (Function &f : m)
    if (f.hasFnAttribute("marmot-target"))
      fns.push_back(&f);
  if (fns.empty())
    return PreservedAnalyses::all();
  bool x86 = Triple(m.getTargetTriple()).isX86_64();
  LLVMContext &c = m.getContext();
  Type *i32 = Type::getInt32Ty(c);
  FunctionCallee lvlFn;
  for (Function *f : fns) {
    StringRef spec = f->getFnAttribute("marmot-target").getValueAsString();
    f->removeFnAttr("marmot-target");
    if (!x86 || f->isDeclaration())
      continue;
    unsigned cur = cpuLevel(f->getFnAttribute("target-cpu").getValueAsString());
    if (cur == 0)
      continue;
    SmallVector<unsigned, 2> levels;
    SmallVector<StringRef, 2> parts;
    spec.split(parts, ',', -1, false);
    for (StringRef p : parts)
      if (unsigned l = cpuLevel(p.trim()); l > cur)
        levels.push_back(l);
    if (levels.empty())
      continue;
    llvm::sort(levels);
    levels.erase(llvm::unique(levels), levels.end());
    if (!lvlFn) {
      // The level does not change after startup: the call reads no memory
      // the program can write (as in loops' Multiversion.cpp).
      lvlFn = m.getOrInsertFunction("rt_x86_level", FunctionType::get(i32, false));
      if (auto *lf = dyn_cast<Function>(lvlFn.getCallee())) {
        lf->setDoesNotThrow();
        lf->setWillReturn();
        lf->setMemoryEffects(MemoryEffects::none());
      }
    }
    // The copies: the baseline body (F%base) and one per level (F%v3). The
    // pc table takes function names from the symbols, and marmot-pcln's
    // gcName drops the %level suffix, so tracebacks and runtime.Callers name
    // the Go function. Each copy keeps the function's debug info (a distinct
    // subprogram of the same name).
    auto copy = [&](StringRef suffix) {
      ValueToValueMapTy vmap;
      Function *nf = CloneFunction(f, vmap);
      nf->setName(f->getName() + suffix);
      nf->setLinkage(GlobalValue::InternalLinkage);
      nf->setVisibility(GlobalValue::DefaultVisibility);
      nf->setDLLStorageClass(GlobalValue::DefaultStorageClass);
      nf->setComdat(nullptr);
      return nf;
    };
    Function *base = copy("%base");
    SmallVector<std::pair<unsigned, Function *>, 2> copies;
    for (unsigned l : levels) {
      Function *nf = copy("%v" + std::to_string(l));
      nf->addFnAttr("target-cpu", "x86-64-v" + std::to_string(l));
      copies.push_back({l, nf});
    }
    // f becomes the dispatcher. The tail calls keep one frame per Go call.
    // dropAllReferences also clears the metadata: the dispatcher gets its
    // subprogram back, so a sample inside it (it calls rt_x86_level) has a
    // name in the pc table, and each call gets the function's line.
    //
    // A result that does not fit in registers cannot be forwarded by a
    // musttail call: the dispatcher then makes plain calls, and its
    // subprogram moves to the file <autogenerated> at line 1. The runtime
    // elides such frames as gc's wrappers (lib/src/runtime/frames_marmot.go),
    // so tracebacks and runtime.Caller still see one frame per Go call.
    bool tail = returnsInRegs(f->getReturnType(), cur);
    DISubprogram *sp = f->getSubprogram();
    f->dropAllReferences();
    unsigned line = sp ? sp->getLine() : 0;
    if (sp && !tail) {
      auto tmp = sp->clone();
      tmp->replaceOperandWith(0, DIFile::get(c, "<autogenerated>", "")); // the scope's file
      sp = MDNode::replaceWithDistinct(std::move(tmp));
      line = 1;
    }
    if (sp)
      f->setSubprogram(sp);
    // A musttail call cannot live in a function that disables tail calls
    // (codegen sets that for functions calling recover); the copies keep it.
    // Pipeline.cpp does not add it to functions marked marmot-dispatch.
    f->removeFnAttr("disable-tail-calls");
    f->addFnAttr("marmot-dispatch");
    AttributeList attrs = f->getAttributes();
    SmallVector<AttributeSet, 8> params;
    for (unsigned i = 0; i < f->arg_size(); i++)
      params.push_back(attrs.getParamAttrs(i));
    AttributeList callAttrs = AttributeList::get(c, AttributeSet(), attrs.getRetAttrs(), params);
    SmallVector<Value *, 8> args;
    for (Argument &a : f->args())
      args.push_back(&a);
    IRBuilder<> b(BasicBlock::Create(c, "entry", f));
    if (sp)
      b.SetCurrentDebugLocation(DILocation::get(c, line, 0, sp));
    auto tailTo = [&](Function *callee) {
      CallInst *ci = b.CreateCall(callee, args);
      ci->setCallingConv(f->getCallingConv());
      ci->setAttributes(callAttrs);
      ci->setTailCallKind(tail ? CallInst::TCK_MustTail : CallInst::TCK_None);
      if (f->getReturnType()->isVoidTy())
        b.CreateRetVoid();
      else
        b.CreateRet(ci);
    };
    Value *lvl = b.CreateCall(lvlFn, {}, "x86.level");
    for (auto it = copies.rbegin(); it != copies.rend(); ++it) {
      BasicBlock *yes = BasicBlock::Create(c, "v" + std::to_string(it->first), f);
      BasicBlock *no = BasicBlock::Create(c, "below.v" + std::to_string(it->first), f);
      b.CreateCondBr(b.CreateICmpSGE(lvl, ConstantInt::get(i32, it->first)), yes, no);
      b.SetInsertPoint(yes);
      tailTo(it->second);
      b.SetInsertPoint(no);
    }
    tailTo(base);
  }
  return PreservedAnalyses::none();
}

PreservedAnalyses FastMathPass::run(Function &f, FunctionAnalysisManager &) {
  Attribute a = f.getFnAttribute("marmot-fastmath");
  if (!a.isStringAttribute())
    return PreservedAnalyses::all();
  FastMathFlags fmf;
  SmallVector<StringRef, 2> parts;
  a.getValueAsString().split(parts, ',', -1, false);
  for (StringRef p : parts) {
    if (p == "contract")
      fmf.setAllowContract();
    else if (p == "reassoc")
      fmf.setAllowReassoc();
  }
  bool changed = false;
  for (Instruction &i : instructions(f)) {
    switch (i.getOpcode()) {
    case Instruction::FAdd:
    case Instruction::FSub:
    case Instruction::FMul:
    case Instruction::FDiv:
    case Instruction::FNeg:
      break;
    default:
      continue;
    }
    FastMathFlags old = i.getFastMathFlags();
    FastMathFlags now = old;
    now |= fmf;
    if (now != old) {
      i.setFastMathFlags(now);
      changed = true;
    }
  }
  if (!changed)
    return PreservedAnalyses::all();
  // Only flags changed: no block, no instruction appeared or went away.
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}

} // namespace marmot
