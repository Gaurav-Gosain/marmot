// Directives.h: the backend half of the //marmot:fastmath and
// //marmot:target directives (internal/codegen/marmotdirective.go).
#pragma once

#include "llvm/IR/PassManager.h"

namespace marmot {

// TargetCopiesPass: for each x86-64 function with the attribute
// "marmot-target" (levels such as "x86-64-v3,x86-64-v4") whose target CPU is
// below a level, the body moves to a baseline copy F.base, a copy F.vN with
// "target-cpu"="x86-64-vN" is made per level, and F becomes a dispatcher
// that tail calls the highest copy rt_x86_level allows. Runs at the start of
// the pipeline, so each copy is optimized for its own CPU. On other targets
// it only drops the attribute.
struct TargetCopiesPass : llvm::PassInfoMixin<TargetCopiesPass> {
  llvm::PreservedAnalyses run(llvm::Module &m, llvm::ModuleAnalysisManager &);
};

// FastMathPass: in a function with the attribute "marmot-fastmath"
// ("contract", "reassoc" or both, comma separated), sets those fast-math
// flags on every float add, sub, mul, div and neg: also on the code inlined
// into the function. Codegen already set them on the function's own
// operations. Runs before the vectorizers.
struct FastMathPass : llvm::PassInfoMixin<FastMathPass> {
  llvm::PreservedAnalyses run(llvm::Function &f, llvm::FunctionAnalysisManager &);
};

} // namespace marmot
