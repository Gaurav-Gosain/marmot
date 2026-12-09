// Register.cpp: puts the loop passes into the backend's LLVM pipeline.
#include "marmot/Loops/Loops.h"
#include "Internal.h"

#include "llvm/Passes/PassBuilder.h"

using namespace llvm;

namespace marmot {
namespace loops {

void registerLLVMPasses(PassBuilder &pb, const Options &opts) {
  if (!opts.enable)
    return;
  // After inlining and loop canonicalization, before the function optimizer
  // pipeline (and so before the vectorizer).
  pb.registerOptimizerEarlyEPCallback(
      [opts](ModulePassManager &mpm, OptimizationLevel ol, ThinOrFullLTOPhase) {
        if (ol.getSpeedupLevel() < 2 || ol.getSizeLevel() > 0)
          return;
        if (opts.parallel) {
          addIdioms(mpm, opts);
          addParallelize(mpm, opts);
          return;
        }
        // Parallel-for is opt-in, but a go for loop (.mgo) asks for it in
        // the source: parallelize those loops only. A module without one is
        // left as it is.
        Options goFor = opts;
        goFor.goForOnly = true;
        addParallelize(mpm, goFor);
        if (opts.versionOnly && opts.versioning)
          addVersionOnly(mpm, opts);
      });
  // Jam chunk loops before the vectorizers, so the SLP vectorizer sees the
  // jammed inner loop.
  pb.registerVectorizerStartEPCallback([opts](FunctionPassManager &fpm, OptimizationLevel ol) {
    if (ol.getSpeedupLevel() < 2 || ol.getSizeLevel() > 0 || !opts.parallel)
      return;
    if (ruleOn(Rule::Interchange))
      addInterchange(fpm, opts);
    if (ruleOn(Rule::MaskedJam))
      addMaskedJam(fpm, opts);
    addTile(fpm, opts);
    if (ruleOn(Rule::Jam))
      addJam(fpm, opts);
  });
}

} // namespace loops
} // namespace marmot
