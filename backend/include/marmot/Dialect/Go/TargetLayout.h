// TargetLayout.h: the target data layout for the sizes the Go passes compute.
#pragma once

#include "mlir/IR/BuiltinOps.h"
#include "mlir/Interfaces/DataLayoutInterfaces.h"

#include <optional>

namespace marmot::go {

// The data layout of the target, from the module's DLTI spec (dlti.dl_spec).
// DataLayout::closest answers without a spec too, from MLIR's default
// layout, whose pointers are 8 bytes: on wasm32 that sized a [32]*int as 256
// bytes and zeroed it with a memset over the next stack slot. A pass asks
// here instead, and a module without a spec is an error on op. The backend
// driver attaches the spec of its target machine before the passes;
// marmot-opt runs go-target-layout first. Passes must not call
// DataLayout::closest themselves (test driver/target-layout-lint.mlir).
inline std::optional<mlir::DataLayout> targetLayout(mlir::Operation *op) {
  mlir::ModuleOp m = mlir::dyn_cast<mlir::ModuleOp>(op);
  if (!m)
    m = op->getParentOfType<mlir::ModuleOp>();
  for (mlir::ModuleOp p = m; p; p = p->getParentOfType<mlir::ModuleOp>())
    if (p->hasAttr("dlti.dl_spec"))
      return mlir::DataLayout::closest(op);
  op->emitError("no target data layout (dlti.dl_spec) on the module; sizes "
                "would come from MLIR's default layout (run go-target-layout "
                "first)");
  return std::nullopt;
}

} // namespace marmot::go
