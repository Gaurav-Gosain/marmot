// Loops.h: the marmot loop optimizer.
//
// The backend links MarmotLoops and calls registerLLVMPasses on the PassBuilder
// it uses for the default -O2/-O3 pipeline.
#ifndef MARMOT_LOOPS_LOOPS_H
#define MARMOT_LOOPS_LOOPS_H

#include <string>

namespace llvm {
class PassBuilder;
} // namespace llvm
namespace mlir {
class OpPassManager;
} // namespace mlir

namespace marmot {
namespace loops {

struct Options {
  bool enable = true;   // master switch (-no-loops turns it off)
  bool parallel = true; // loop-parallelize: outline loops onto rt_parallel_for (-no-par)
  // Without parallel: loop-parallelize only the go for loops of .mgo
  // programs, whose source asserts that their iterations are independent.
  // Set by registerLLVMPasses; other loops and functions are not visited.
  bool goForOnly = false;
  bool versioning = true; // bounds check versioning (-no-bcv)
  bool versionOnly = false; // rule V without -par (MARMOT_LOOPS_VERSION=1); opt in
  bool typeAlias = false; // go-type-alias: alias metadata from Go type classes (-type-alias); off until validated
  bool gpu = false;       // offer parallel loops to the GPU (backend's -gpu)
  bool fastFP = false;  // -ffast-fp: allow reordering floating point reductions
  bool remarks = false; // -loops-remarks: print why each loop was or was not transformed
};

// Adds the loop passes to the default pipelines built from pb afterwards.
// Only -O2 and -O3 get them.
void registerLLVMPasses(llvm::PassBuilder &pb, const Options &opts);

// The values of the hidden -loops-* options (rule switches, -loops-force-par,
// -loops-mv, masked jam lanes, tiling) as text. Every cache of compiled code
// must include it in its key: Options does not hold these options.
std::string cacheKey();

// Adds the MLIR passes that run on the llvm dialect right after go-to-llvm
// (go-type-alias). Only in builds with MLIR (not the opt plugin).
void addMLIRPasses(mlir::OpPassManager &pm, const Options &opts);

} // namespace loops
} // namespace marmot

#endif
