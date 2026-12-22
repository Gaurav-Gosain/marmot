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
// LLVM also narrows math.Floor(float64(x)) of a float32 x to llvm.floor of
// f32 and vectorizes all of them, and on x86-64 without SSE4.1 it lowers
// each such form (floor, ceil, trunc, roundeven, rint, nearbyint and round
// of f32 and f64, scalar and vector) to a call of the C library, which
// builds do not link: RoundExpandPass expands them all. lround and llround
// have no instruction at any level and are expanded in every function.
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

// fmaAnyOp reports llvm.fma of f32 or f64 (scalars and vectors). Without
// the FMA instruction LLVM lowers both to calls of the C library (fmaf, fma).
static bool fmaAnyOp(IntrinsicInst *ii) {
  Type *s = ii->getType()->getScalarType();
  return ii->getIntrinsicID() == Intrinsic::fma && (s->isDoubleTy() || s->isFloatTy());
}

// roundOp reports the rounding operations of a float (f32 or f64, scalar
// or vector) that x86-64 has as ROUNDSS and ROUNDSD (SSE4.1) and that LLVM
// lowers to a call of the C library (floor, floorf, ...) without SSE4.1.
// rint and nearbyint round in the current rounding mode, which Go never
// changes from round to nearest, ties to even; round rounds ties away from
// zero.
static bool roundOp(Intrinsic::ID id) {
  return id == Intrinsic::floor || id == Intrinsic::ceil || id == Intrinsic::trunc ||
         id == Intrinsic::roundeven || id == Intrinsic::rint || id == Intrinsic::nearbyint ||
         id == Intrinsic::round;
}

// toIntOp reports the rounding conversions to an integer that LLVM lowers
// to a call of the C library (lround, llround, ...) on x86-64 at every
// level: no instruction rounds ties away from zero.
static bool toIntOp(Intrinsic::ID id) { return id == Intrinsic::lround || id == Intrinsic::llround; }

// floatArg reports an f32 or f64 operand (scalar or vector).
static bool floatArg(Value *x) {
  Type *s = x->getType()->getScalarType();
  return s->isFloatTy() || s->isDoubleTy();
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
        else if (fmaAnyOp(ii))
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

// expand gives the operation id (a roundOp) of x, an f32 or f64 or a
// vector of them, without a rounding instruction. Floats of magnitude 2^p
// or more (p = 52 for f64, 23 for f32) are integers (and NaN and the
// infinities stay as they are); below that, the conversion through an
// integer of the same width truncates exactly. copysign keeps the sign of a
// zero result (Floor(-0) and Ceil(-0.5) are -0). For RoundToEven (and rint
// and nearbyint), adding and then subtracting 2^p rounds to the nearest
// integer, ties to even, in the default rounding mode, which Go does not
// change. For round, x minus its truncation is exact, and a remainder of
// at least one half moves the result one away from zero.
static Value *expand(IRBuilder<> &b, Intrinsic::ID id, Value *x) {
  Type *t = x->getType();
  bool f32 = t->getScalarType()->isFloatTy();
  Type *it = t->getWithNewType(f32 ? b.getInt32Ty() : b.getInt64Ty());
  Value *ax = b.CreateUnaryIntrinsic(Intrinsic::fabs, x);
  Value *big = ConstantFP::get(t, f32 ? 8388608.0 : 4503599627370496.0); // 2^23, 2^52
  Value *small = b.CreateFCmpOLT(ax, big);                                // false for NaN
  Value *zero = ConstantFP::get(t, 0.0), *one = ConstantFP::get(t, 1.0);
  Value *r;
  if (id == Intrinsic::roundeven || id == Intrinsic::rint || id == Intrinsic::nearbyint) {
    r = b.CreateFSub(b.CreateFAdd(ax, big), big);
  } else {
    r = b.CreateSIToFP(b.CreateFPToSI(x, it), t);
    if (id == Intrinsic::floor)
      r = b.CreateFSub(r, b.CreateSelect(b.CreateFCmpOGT(r, x), one, zero));
    else if (id == Intrinsic::ceil)
      r = b.CreateFAdd(r, b.CreateSelect(b.CreateFCmpOLT(r, x), one, zero));
    else if (id == Intrinsic::round) {
      Value *half = b.CreateFCmpOGE(b.CreateUnaryIntrinsic(Intrinsic::fabs, b.CreateFSub(x, r)),
                                    ConstantFP::get(t, 0.5));
      r = b.CreateFAdd(r, b.CreateSelect(half, b.CreateBinaryIntrinsic(Intrinsic::copysign, one, x), zero));
    }
  }
  r = b.CreateBinaryIntrinsic(Intrinsic::copysign, r, x);
  return b.CreateSelect(small, r, x);
}

// wasmOp reports the float operations that wasm has no instruction for
// and that LLVM lowers to a call of the C library there: round (wasm has
// floor, ceil, trunc and nearest), the conversions lround, llround, lrint
// and llrint, and minnum and maxnum (wasm's min and max are LLVM's minimum
// and maximum; nnan, as //marmot:fastmath gives, turns those into minnum).
static bool wasmOp(Intrinsic::ID id) {
  return id == Intrinsic::round || toIntOp(id) || id == Intrinsic::lrint || id == Intrinsic::llrint ||
         id == Intrinsic::minnum || id == Intrinsic::maxnum;
}

// RoundExpandPass expands the roundOps of baseline x86-64 functions, and
// lround and llround (round, then the conversion) in every x86-64
// function; on wasm, the wasmOps.
PreservedAnalyses RoundExpandPass::run(Function &f, FunctionAnalysisManager &) {
  Triple tt(f.getParent()->getTargetTriple());
  bool x86 = tt.isX86_64(), wasm = tt.isWasm();
  if (f.isDeclaration() || !(x86 || wasm))
    return PreservedAnalyses::all();
  bool base = x86 && baseline(f);
  SmallVector<IntrinsicInst *, 8> ops;
  for (Instruction &i : instructions(f))
    if (auto *ii = dyn_cast<IntrinsicInst>(&i)) {
      Intrinsic::ID id = ii->getIntrinsicID();
      bool hit = x86 ? (base && roundOp(id)) || toIntOp(id) : wasmOp(id);
      if (hit && floatArg(ii->getArgOperand(0)))
        ops.push_back(ii);
    }
  if (ops.empty())
    return PreservedAnalyses::all();
  for (IntrinsicInst *ii : ops) {
    IRBuilder<> b(ii);
    b.setFastMathFlags(FastMathFlags()); // no flag may fold the 2^p steps away
    Intrinsic::ID id = ii->getIntrinsicID();
    Value *x = ii->getArgOperand(0), *r;
    if (toIntOp(id)) {
      r = b.CreateFPToSI(expand(b, Intrinsic::round, x), ii->getType());
    } else if (id == Intrinsic::lrint || id == Intrinsic::llrint) {
      // The default rounding mode: ties to even (wasm's nearest).
      r = b.CreateFPToSI(b.CreateUnaryIntrinsic(Intrinsic::roundeven, x), ii->getType());
    } else if (id == Intrinsic::minnum || id == Intrinsic::maxnum) {
      // The other operand when one is NaN; the order of the zeros is free.
      Value *y = ii->getArgOperand(1);
      Value *c = id == Intrinsic::minnum ? b.CreateFCmpOLT(x, y) : b.CreateFCmpOGT(x, y);
      Value *lt = b.CreateSelect(c, x, y);
      r = b.CreateSelect(b.CreateFCmpUNO(y, y), x, lt);
    } else {
      r = expand(b, id, x);
    }
    ii->replaceAllUsesWith(r);
    ii->eraseFromParent();
  }
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}

PreservedAnalyses FmaCallPass::run(Function &f, FunctionAnalysisManager &) {
  Module *m = f.getParent();
  Triple tt(m->getTargetTriple());
  // wasm has no fused multiply-add at all.
  if (f.isDeclaration() || !((tt.isX86_64() && !hasFMA(f)) || tt.isWasm()))
    return PreservedAnalyses::all();
  SmallVector<IntrinsicInst *, 4> ops;
  for (Instruction &i : instructions(f))
    if (auto *ii = dyn_cast<IntrinsicInst>(&i))
      if (fmaAnyOp(ii))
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
    // An f32 fma calls rt_fma on the operands widened to f64 and narrows
    // the result: Go has no float32 FMA, and float32(math.FMA(float64(x),
    // ...)) is this value.
    bool f32 = ii->getType()->getScalarType()->isFloatTy();
    auto call = [&](Value *a, Value *c, Value *e) -> Value * {
      if (f32) {
        a = b.CreateFPExt(a, d), c = b.CreateFPExt(c, d), e = b.CreateFPExt(e, d);
        return b.CreateFPTrunc(b.CreateCall(fn, {a, c, e}), b.getFloatTy());
      }
      return b.CreateCall(fn, {a, c, e});
    };
    Value *r;
    if (auto *vt = dyn_cast<FixedVectorType>(ii->getType())) {
      // A vectorized loop: one call per lane.
      r = PoisonValue::get(vt);
      for (unsigned l = 0; l < vt->getNumElements(); l++) {
        Value *xl = b.CreateExtractElement(x, l);
        Value *yl = b.CreateExtractElement(y, l);
        Value *zl = b.CreateExtractElement(z, l);
        Value *e = call(xl, yl, zl);
        r = b.CreateInsertElement(r, e, l);
      }
    } else {
      r = call(x, y, z);
    }
    ii->replaceAllUsesWith(r);
    ii->eraseFromParent();
  }
  PreservedAnalyses pa;
  pa.preserveSet<CFGAnalyses>();
  return pa;
}

} // namespace marmot
