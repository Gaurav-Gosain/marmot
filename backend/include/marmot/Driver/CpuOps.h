// CpuOps.h: Go intrinsics that gc compiles to an instruction behind a CPU
// check on x86-64 v1 (GOAMD64=v1): math/bits.OnesCount (POPCNT) and
// math.Floor, Ceil, Trunc and RoundToEven (SSE4.1 ROUNDSD).
#pragma once

#include "llvm/IR/PassManager.h"

namespace marmot {

// CpuOpsMarkPass: on x86-64, gives each baseline function (target CPU
// x86-64 v1) that uses llvm.ctpop, llvm.floor, llvm.ceil, llvm.trunc or
// llvm.roundeven the attribute "marmot-target"="x86-64-v2". TargetCopiesPass
// (Directives.h), run right after it, then makes a v2 copy and a dispatcher
// on rt_x86_level, as for //marmot:target. Runs after the inliner, so the
// copies and the dispatch are at the calls that stay calls.
struct CpuOpsMarkPass : llvm::PassInfoMixin<CpuOpsMarkPass> {
  llvm::PreservedAnalyses run(llvm::Module &m, llvm::ModuleAnalysisManager &);
};

// RoundExpandPass: in x86-64 functions without SSE4.1, replaces llvm.floor,
// llvm.ceil, llvm.trunc and llvm.roundeven of f64 (scalars and vectors)
// with exact integer and float operations. Without SSE4.1, LLVM would call
// the C library's floor, and builds do not link libm. Runs last, after the
// vectorizers, and also at -O0.
struct RoundExpandPass : llvm::PassInfoMixin<RoundExpandPass> {
  llvm::PreservedAnalyses run(llvm::Function &f, llvm::FunctionAnalysisManager &);
};

} // namespace marmot
