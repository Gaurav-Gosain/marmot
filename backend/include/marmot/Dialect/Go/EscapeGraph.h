#ifndef MARMOT_DIALECT_GO_ESCAPEGRAPH_H
#define MARMOT_DIALECT_GO_ESCAPEGRAPH_H

#include "llvm/ADT/StringMap.h"
#include <string>
#include <vector>

namespace mlir {
class ModuleOp;
}

namespace marmot::go {

/// Owns the parameter dependencies of a module after its IR is released.
/// An escaping parameter makes each caller that supplies it escape too.
class EscapeGraph {
public:
  explicit EscapeGraph(mlir::ModuleOp module);
  std::string summarize(const llvm::StringMap<std::vector<bool>> &table) const;

private:
  struct Parameter {
    size_t output = std::string::npos;
    std::vector<unsigned> callers;
  };
  struct ExternalCall {
    std::string name;
    unsigned arity, argument, caller;
  };
  std::string initial;
  std::vector<Parameter> parameters;
  std::vector<unsigned> escapes;
  std::vector<ExternalCall> external;
};

} // namespace marmot::go

#endif
