// CpuOps.cpp: CPU-feature copies of functions that use POPCNT or ROUNDSD
// operations, and the exact baseline lowering of the rounding operations
// (see CpuOps.h).
//
// gc compiles bits.OnesCount64 to POPCNT behind a check of x86HasPOPCNT,
// and math.Floor to ROUNDSD behind x86HasSSE41, on GOAMD64=v1. LLVM lowers
// llvm.ctpop at x86-64 v1 to an 11-instruction bit trick, and
// llvm.floor to a call of the C library. Rule X's dispatch
// (TargetCopiesPass) gives such functions a v2 copy: LLVM's own lowering
// for x86-64-v2 then emits POPCNT and ROUNDSD, and nothing blocks
// scheduling or vectorization. All these operations are exact, so the
// copies give the same results.
//
// math.FMA is llvm.fma. gc emits VFMADD231SD behind x86HasFMA and calls
// its software FMA otherwise. Here a function that uses llvm.fma gets an
// x86-64 v3 copy, and in every function without the FMA instruction
// (baseline, v2, and all of -O0) llvm.fma becomes a call of rt_fma, the
// runtime's port of Go's software FMA: LLVM would call the C library's
// fma. Both give x*y+z with one rounding.

#include "marmot/Driver/CpuOps.h"

#include "llvm/IR/IRBuilder.h"
#include "llvm/IR/Instructions.h"
#include "llvm/IR/InstIterator.h"
#include "llvm/IR/IntrinsicInst.h"
#include "llvm/IR/Module.h"
#include "llvm/TargetParser/Triple.h"

using namespace llvm;

namespace marmot {

// baseline reports whether f targets x86-64 v1: no POPCNT, no SSE4.1.
static bool baseline(const Function &f) {
  StringRef cpu = f.getFnAttribute("target-cpu").getValueAsString();
  if (!(cpu.empty() || cpu == "x86-64" || cpu == "generic"))
    return false;
  // An explicit feature list with SSE4.1 (a -mattr build) has ROUNDSD.
  StringRef feat = f.getFnAttribute("target-features").getValueAsString();
  return !feat.contains("+sse4.1");
}

// powerOfTwoTest reports whether every use of the llvm.ctpop ii compares
// it with 0, 1 or 2. LLVM writes (x & (x-1)) == 0 as ctpop(x) == 1 and
// lowers it back to that bit test without POPCNT, so such a function (as
// runtime.growslice) gains nothing from a copy.
static bool powerOfTwoTest(IntrinsicInst *ii) {
  if (ii->use_empty())
    return false;
  for (User *u : ii->users()) {
    auto *c = dyn_cast<ICmpInst>(u);
    auto *k = c ? dyn_cast<ConstantInt>(c->getOperand(1)) : nullptr;
    if (!k || k->getValue().ugt(2))
      return false;
  }
  return true;
}

// cpuLevel is the x86-64 psABI level of a target-cpu name: 1 for the
// baseline names, 0 for a name that is not a level.
static unsigned cpuLevel(StringRef cpu) {
  if (cpu.empty() || cpu == "x86-64" || cpu == "generic")
    return 1;
  unsigned n = 0;
  if (cpu.consume_front("x86-64-v") && !cpu.getAsInteger(10, n) && n >= 1 && n <= 4)
    return n;
  return 0;
}

// hasFMA reports whether f is compiled for a CPU with the FMA instruction.
static bool hasFMA(const Function &f) {
  StringRef cpu = f.getFnAttribute("target-cpu").getValueAsString();
  StringRef feat = f.getFnAttribute("target-features").getValueAsString();
  return cpuLevel(cpu) >= 3 || feat.contains("+fma");
}

static bool fmaOp(IntrinsicInst *ii) {
  return ii->getIntrinsicID() == Intrinsic::fma && ii->getType()->getScalarType()->isDoubleTy();
}

static bool roundOp(Intrinsic::ID id) {
  return id == Intrinsic::floor || id == Intrinsic::ceil || id == Intrinsic::trunc ||
         id == Intrinsic::roundeven;
}

PreservedAnalyses CpuOpsMarkPass::run(Module &m, ModuleAnalysisManager &) {
  if (!Triple(m.getTargetTriple()).isX86_64())
    return PreservedAnalyses::all();
  bool changed = false;
  for (Function &f : m) {
    if (f.isDeclaration() || !baseline(f) || f.hasFnAttribute("marmot-target") ||
        f.hasFnAttribute("marmot-dispatch") || f.hasFnAttribute(Attribute::OptimizeNone) ||
        f.getName().contains('%'))
      continue;
    bool v2 = false, v3 = false;
    for (Instruction &i : instructions(f))
      if (auto *ii = dyn_cast<IntrinsicInst>(&i)) {
        if ((ii->getIntrinsicID() == Intrinsic::ctpop && !powerOfTwoTest(ii)) ||
            roundOp(ii->getIntrinsicID()))
          v2 = true;
        else if (fmaOp(ii))
          v3 = true;
      }
    // A function with both gets a v2 and a v3 copy: the v2 copy calls rt_fma.
    if (v2 || v3) {
      f.addFnAttr("marmot-target", v2 && v3 ? "x86-64-v2,x86-64-v3" : v3 ? "x86-64-v3" : "x86-64-v2");
      changed = true;
    }
  }
  return changed ? PreservedAnalyses::none() : PreservedAnalyses::all();
}

// expand gives the operation id of x, an f64 or a vector of f64, without a
// rounding instruction. Doubles of magnitude 2^52 or more are integers (and
// NaN and the infinities stay as they are); below that, the conversion
// through i64 truncates exactly. copysign keeps the sign of a zero result
// (Floor(-0) and Ceil(-0.5) are -0). For RoundToEven, adding and then
// subtracting 2^52 rounds to the nearest integer, ties to even, in the
// default rounding mode, which Go does not change.
static Value *expand(IRBuilder<> &b, Intrinsic::ID id, Value *x) {
  Type *t = x->getType();
  Type *it = t->getWithNewType(b.getInt64Ty());
  Value *ax = b.CreateUnaryIntrinsic(Intrinsic::fabs, x);
  Value *big = ConstantFP::get(t, 4503599627370496.0); // 2^52
  Value *small = b.CreateFCmpOLT(ax, big);              // false for NaN
  Value *r;
  if (id == Intrinsic::roundeven) {
    r = b.CreateFSub(b.CreateFAdd(ax, big), big);
  } else {
    r = b.CreateSIToFP(b.CreateFPToSI(x, it), t);
    if (id == Intrinsic::floor)
      r = b.CreateFSub(r, b.CreateSelect(b.CreateFCmpOGT(r, x), ConstantFP::get(t, 1.0),
                                         ConstantFP::get(t, 0.0)));
    else if (id == Intrinsic::ceil)
      r = b.CreateFAdd(r, b.CreateSelect(b.CreateFCmpOLT(r, x), ConstantFP::get(t, 1.0),
                                         ConstantFP::get(t, 0.0)));
  }
  r = b.CreateBinaryIntrinsic(Intrinsic::copysign, r, x);
  return b.CreateSelect(small, r, x);
}

PreservedAnalyses RoundExpandPass::run(Function &f, FunctionAnalysisManager &) {
  if (f.isDeclaration() || !Triple(f.getParent()->getTargetTriple()).isX86_64() || !baseline(f))
    return PreservedAnalyses::all();
  SmallVector<IntrinsicInst *, 8> ops;
  for (Instruction &i : instructions(f))
    if (auto *ii = dyn_cast<IntrinsicInst>(&i))
      if (roundOp(ii->getIntrinsicID()) && ii->getType()->getScalarType()->isDoubleTy())
        ops.push_back(ii);
  if (ops.empty())
    return PreservedAnalyses::all();
  for (IntrinsicInst *ii : ops) {
    IRBuilder<> b(ii);
    b.setFastMathFlags(FastMathFlags()); // no flag may fold the 2^52 steps away
    Value *r = expand(b, ii->getIntrinsicID(), ii->getArgOperand(0));
    ii->replaceAllUsesWith(r);
    ii->eraseFromParent();
  }
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}

PreservedAnalyses FmaCallPass::run(Function &f, FunctionAnalysisManager &) {
  Module *m = f.getParent();
  if (f.isDeclaration() || !Triple(m->getTargetTriple()).isX86_64() || hasFMA(f))
    return PreservedAnalyses::all();
  SmallVector<IntrinsicInst *, 4> ops;
  for (Instruction &i : instructions(f))
    if (auto *ii = dyn_cast<IntrinsicInst>(&i))
      if (fmaOp(ii))
        ops.push_back(ii);
  if (ops.empty())
    return PreservedAnalyses::all();
  LLVMContext &c = m->getContext();
  Type *d = Type::getDoubleTy(c);
  FunctionCallee fn = m->getOrInsertFunction("rt_fma", FunctionType::get(d, {d, d, d}, false));
  if (auto *rf = dyn_cast<Function>(fn.getCallee())) {
    rf->setDoesNotThrow();
    rf->setWillReturn();
    rf->setMemoryEffects(MemoryEffects::none());
  }
  for (IntrinsicInst *ii : ops) {
    IRBuilder<> b(ii);
    Value *x = ii->getArgOperand(0), *y = ii->getArgOperand(1), *z = ii->getArgOperand(2);
    Value *r;
    if (auto *vt = dyn_cast<FixedVectorType>(ii->getType())) {
      // A vectorized loop: one call per lane.
      r = PoisonValue::get(vt);
      for (unsigned l = 0; l < vt->getNumElements(); l++) {
        Value *e = b.CreateCall(fn, {b.CreateExtractElement(x, l), b.CreateExtractElement(y, l),
                                     b.CreateExtractElement(z, l)});
        r = b.CreateInsertElement(r, e, l);
      }
    } else {
      r = b.CreateCall(fn, {x, y, z});
    }
    ii->replaceAllUsesWith(r);
    ii->eraseFromParent();
  }
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}

} // namespace marmot
