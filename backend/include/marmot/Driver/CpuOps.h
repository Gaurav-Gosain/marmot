// CpuOps.h: Go intrinsics that gc compiles to an instruction behind a CPU
// check on x86-64 v1 (GOAMD64=v1): math/bits.OnesCount (POPCNT),
// math.Floor, Ceil, Trunc and RoundToEven (SSE4.1 ROUNDSD), and math.FMA
// (VFMADD, x86-64 v3).
#pragma once

#include "llvm/IR/PassManager.h"

namespace marmot {

// CpuOpsMarkPass: on x86-64, gives each baseline function (target CPU
// x86-64 v1) that uses llvm.ctpop, llvm.floor, llvm.ceil, llvm.trunc or
// llvm.roundeven (or llvm.rint, llvm.nearbyint, llvm.round) the attribute
// "marmot-target"="x86-64-v2", and each one that uses llvm.fma
// "x86-64-v3" (both: "x86-64-v2,x86-64-v3"). TargetCopiesPass
// (Directives.h), run right after it, then makes a v2 copy and a dispatcher
// on rt_x86_level, as for //marmot:target. Runs after the inliner, so the
// copies and the dispatch are at the calls that stay calls.
struct CpuOpsMarkPass : llvm::PassInfoMixin<CpuOpsMarkPass> {
  llvm::PreservedAnalyses run(llvm::Module &m, llvm::ModuleAnalysisManager &);
};

// RoundExpandPass: in x86-64 functions without SSE4.1, replaces llvm.floor,
// llvm.ceil, llvm.trunc, llvm.roundeven, llvm.rint, llvm.nearbyint and
// llvm.round of f32 and f64 (scalars and vectors) with exact integer and
// float operations, and in every x86-64 function llvm.lround and
// llvm.llround. Without them, LLVM would call the C library's floor,
// floorf, lround and so on, and builds do not link libm. Runs last, after
// the vectorizers, and also at -O0.
struct RoundExpandPass : llvm::PassInfoMixin<RoundExpandPass> {
  llvm::PreservedAnalyses run(llvm::Function &f, llvm::FunctionAnalysisManager &);
};

// FmaCallPass: in x86-64 functions without the FMA instruction, replaces
// llvm.fma of f64 and f32 (scalars and vectors, lane by lane; f32 widened
// to f64) with calls of rt_fma (runtime fma.c). LLVM would call the C
// library's fma and fmaf, and builds do not link libm. Runs last, and also at -O0.
struct FmaCallPass : llvm::PassInfoMixin<FmaCallPass> {
  llvm::PreservedAnalyses run(llvm::Function &f, llvm::FunctionAnalysisManager &);
};

} // namespace marmot
