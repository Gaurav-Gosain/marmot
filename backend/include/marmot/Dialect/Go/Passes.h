// Passes.h: passes on the go dialect.
#ifndef MARMOT_DIALECT_GO_PASSES_H
#define MARMOT_DIALECT_GO_PASSES_H

#include "marmot/Dialect/Go/GoDialect.h"
#include "mlir/IR/BuiltinOps.h"
#include "mlir/Pass/Pass.h"

namespace marmot::go {

#define GEN_PASS_DECL
#include "marmot/Dialect/Go/Passes.h.inc"

#define GEN_PASS_REGISTRATION
#include "marmot/Dialect/Go/Passes.h.inc"

/// Recomputes the go.noescape argument attributes of the functions defined
/// in m (the escape summaries), trusting go.noescape and llvm.nocapture on
/// declarations. The go-escape pass does this as its first step.
void summarizeEscapes(mlir::ModuleOp m);

/// What the aggregate-copies pass does, for the operations in roots only.
/// The size limits are the defaults of the pass.
mlir::LogicalResult copyAggregates(mlir::ModuleOp m, llvm::ArrayRef<mlir::Operation *> roots, uint64_t minSize = 256,
                                   uint64_t maxValueSize = 1048576);

} // namespace marmot::go

#endif
