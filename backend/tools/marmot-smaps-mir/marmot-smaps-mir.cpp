// marmot-smaps-mir: runs the LLVM stack map pass (StackMapsLLVM.cpp) over the
// machine functions of a MIR file and prints how it classifies each frame
// access and the dead words at each call (-marmot-smaps-debug=-). The lit
// tests write the MIR by hand, so every kind of access has a test: code
// generation alone does not produce each one on demand. Not installed.
#include "marmot/Driver/Targets.h"

#include "llvm/CodeGen/MIRParser/MIRParser.h"
#include "llvm/CodeGen/MachineFunction.h"
#include "llvm/CodeGen/MachineModuleInfo.h"
#include "llvm/IR/LLVMContext.h"
#include "llvm/IR/Module.h"
#include "llvm/MC/TargetRegistry.h"
#include "llvm/Support/CommandLine.h"
#include "llvm/Support/InitLLVM.h"
#include "llvm/Support/SourceMgr.h"
#include "llvm/Target/TargetMachine.h"
#include "llvm/Target/TargetOptions.h"
#include "llvm/TargetParser/Triple.h"

#include <cstdlib>
#include <memory>
#include <optional>
#include <string>

using namespace llvm;

void marmotStackMapsLLVMRunMIR(MachineFunction &mf);

static cl::opt<std::string> input(cl::Positional, cl::desc("<input.mir>"), cl::Required);

int main(int argc, char **argv) {
  InitLLVM init(argc, argv);
  cl::ParseCommandLineOptions(argc, argv, "marmot LLVM stack map pass over MIR\n");
  LLVMContext ctx;
  SMDiagnostic diag;
  std::unique_ptr<MIRParser> mir = createMIRParserFromFile(input, diag, ctx);
  if (!mir) {
    diag.print(argv[0], errs());
    return 1;
  }
  std::unique_ptr<TargetMachine> tm;
  std::unique_ptr<Module> m = mir->parseIRModule([&](StringRef tt, StringRef) -> std::optional<std::string> {
    Triple triple(tt);
    std::string err;
    const Target *t = marmot::initTargetFor(triple, err) ? TargetRegistry::lookupTarget(triple, err) : nullptr;
    if (!t) {
      errs() << "marmot-smaps-mir: " << err << "\n";
      std::exit(1);
    }
    tm.reset(t->createTargetMachine(triple, "", "", TargetOptions(), Reloc::Static));
    return tm->createDataLayout().getStringRepresentation();
  });
  if (!m) {
    diag.print(argv[0], errs());
    return 1;
  }
  MachineModuleInfo mmi(tm.get());
  if (mir->parseMachineFunctions(*m, mmi))
    return 1;
  for (Function &f : *m)
    if (MachineFunction *mf = mmi.getMachineFunction(f))
      marmotStackMapsLLVMRunMIR(*mf);
  return 0;
}
