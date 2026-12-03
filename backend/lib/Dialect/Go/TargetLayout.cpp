// TargetLayout.cpp: see the pass description in Passes.td.
#include "marmot/Dialect/Go/Passes.h"

#include "mlir/Dialect/DLTI/DLTI.h"
#include "mlir/Target/LLVMIR/Import.h"
#include "llvm/IR/DataLayout.h"
#include "llvm/Support/Error.h"

namespace marmot::go {
#define GEN_PASS_DEF_GOTARGETLAYOUT
#include "marmot/Dialect/Go/Passes.h.inc"
} // namespace marmot::go

using namespace mlir;

namespace {

struct GoTargetLayoutPass : marmot::go::impl::GoTargetLayoutBase<GoTargetLayoutPass> {
  using GoTargetLayoutBase::GoTargetLayoutBase;

  void runOnOperation() override {
    ModuleOp m = getOperation();
    if (m->hasAttr(DLTIDialect::kDataLayoutAttrName))
      return;
    llvm::Expected<llvm::DataLayout> dl = llvm::DataLayout::parse(layout);
    if (!dl) {
      m.emitError("go-target-layout: ") << llvm::toString(dl.takeError());
      return signalPassFailure();
    }
    m->setAttr(DLTIDialect::kDataLayoutAttrName, translateDataLayout(*dl, m.getContext()));
  }
};

} // namespace
