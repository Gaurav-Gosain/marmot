// VecForm.h: small float arrays as vectors across direct calls.
#pragma once

#include "llvm/IR/PassManager.h"

namespace marmot {

// VecFormPass (MARMOT_VECFORM=1): for each function with local linkage
// whose every use is a direct, non-musttail call, a parameter or result of
// type [N x float] or [N x double], N in 2..4, becomes <N x float> or
// <N x double> when the vector fits one vector register of the target.
// The body reads elements with extractelement and builds the result with
// insertelement, so the SLP vectorizer sees vector leaves and a vector root;
// marmot passes a [4 x float] in four registers and a <4 x float> in one.
// Any other use of such a value converts element by element: the memory
// layout of the array never changes, and a <3 x float> never reaches
// memory. Every ABI boundary (func values, methods, asm, cgo, exports)
// keeps its types, since only functions called directly change. Runs at
// OptimizerEarlyEP: after the inliner, before the vectorizers.
struct VecFormPass : llvm::PassInfoMixin<VecFormPass> {
  llvm::PreservedAnalyses run(llvm::Module &m, llvm::ModuleAnalysisManager &mam);
};

// vecFormEnabled reports whether MARMOT_VECFORM is 1.
bool vecFormEnabled();

} // namespace marmot
