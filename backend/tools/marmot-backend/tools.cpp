// tools.cpp (MARMOT_LINK_TOOLS): marmot-backend also runs, in process, the parts of clang
// and lld that marmot's link steps use, so that an install without the clang and lld
// programs can link.
//
//   marmot-backend clang CLANG ARGS...  clang's driver as the program at CLANG runs it: -###
//                                       prints the jobs, -print-file-name and
//                                       -print-prog-name answer, a link runs its linker job,
//                                       and an assembly source (.s) runs clang's integrated
//                                       assembler (llvm/cc1as_main.cpp). A C compile needs the
//                                       clang program and stops with an error.
//   marmot-backend ld.lld ARGS...       lld's ELF linker
//   marmot-backend wasm-ld ARGS...      lld's wasm linker
//
// Run through a symbolic link named clang, ld.lld or wasm-ld (llvm/bin of a release
// install), the name selects the mode, and for clang CLANG is the link itself. The driver is
// the clang driver library of the same LLVM release as the clang program, so for the same
// CLANG path and arguments it prints the same jobs, byte for byte.
#include "marmot/Driver/Targets.h"

#include "clang/Basic/Diagnostic.h"
#include "clang/Basic/DiagnosticOptions.h"
#include "clang/Driver/Compilation.h"
#include "clang/Driver/Driver.h"
#include "clang/Driver/ToolChain.h"
#include "clang/Frontend/TextDiagnosticPrinter.h"
#include "lld/Common/Driver.h"
#include "llvm/Plugins/PassPlugin.h"
#include "llvm/ADT/SmallString.h"
#include "llvm/ADT/SmallVector.h"
#include "llvm/ADT/StringRef.h"
#include "llvm/Config/llvm-config.h"
#include "llvm/Support/CommandLine.h"
#include "llvm/Support/FileSystem.h"
#include "llvm/Support/InitLLVM.h"
#include "llvm/Support/Path.h"
#include "llvm/Support/StringSaver.h"
#include "llvm/Support/VirtualFileSystem.h"
#include "llvm/Support/raw_ostream.h"
#include "llvm/TargetParser/Host.h"
#include "llvm/TargetParser/Triple.h"

#include <memory>
#include <string>
#include <vector>

LLD_HAS_DRIVER(elf)
LLD_HAS_DRIVER(wasm)

using namespace llvm;

int marmot_backend_main(int argc, char **argv);

// LLVM's LTO, which lld links in, registers the pass plugins the release builds in (Polly).
// marmot gives lld no bitcode, so here each plugin is empty, and its code, with the build
// paths of LLVM's own CI in its assertion strings, stays out of the binary.
#define HANDLE_EXTENSION(Ext)                                                                    \
  llvm::PassPluginLibraryInfo get##Ext##PluginInfo() {                                           \
    return {LLVM_PLUGIN_API_VERSION, #Ext, LLVM_VERSION_STRING, [](llvm::PassBuilder &) {}};      \
  }
#include "llvm/Support/Extension.def"
#undef HANDLE_EXTENSION
int cc1as_main(ArrayRef<const char *> Argv, const char *Argv0, void *MainAddr);

// marmotInitAsmTargets initializes the targets marmot-backend links, for cc1as_main.
void marmotInitAsmTargets() {
  std::string err;
  for (const char *t : {"x86_64-unknown-linux-gnu", "aarch64-unknown-linux-gnu", "wasm32-unknown-wasip1"})
    (void)marmot::initTargetFor(Triple(t), err); // a target this LLVM lacks stays out
}

namespace {

// clangPath is the path that the clang program at p takes as its own (clang's
// GetExecutablePath with canonical prefixes): the real path of the program (clang is a link
// to clang-22). When p is a link to this binary, there is no clang program: the path is
// clang-MAJOR in the real directory of p, where the clang package puts the program.
std::string clangPath(StringRef p) {
  SmallString<256> real;
  if (!sys::fs::real_path(p, real) && sys::path::filename(real).starts_with("clang"))
    return std::string(real);
  SmallString<256> dir(sys::path::parent_path(p));
  if (dir.empty())
    dir = ".";
  SmallString<256> realDir;
  if (sys::fs::real_path(dir, realDir))
    realDir = dir;
  sys::path::append(realDir, "clang-" + std::to_string(LLVM_VERSION_MAJOR));
  return std::string(realDir);
}

// runClang runs clang's driver for argv (argv[0]: the clang program's path), as
// clang_main does for a command without -cc1: the same driver, diagnostics on stderr. The
// integrated tools run in process: -cc1as through cc1as_main, -cc1 is an error.
int runClang(int argc, const char **argv) {
  SmallVector<const char *, 256> args(argv, argv + argc);
  BumpPtrAllocator alloc;
  StringSaver saver(alloc);
  cl::ExpandResponseFiles(saver, cl::TokenizeGNUCommandLine, args);

  std::string path = clangPath(argv[0]);
  clang::DiagnosticOptions diagOpts;
  auto *client = new clang::TextDiagnosticPrinter(errs(), diagOpts);
  client->setPrefix(sys::path::stem(argv[0]).str());
  clang::DiagnosticsEngine diags(clang::DiagnosticIDs::create(), diagOpts, client);

  clang::driver::Driver driver(path, sys::getDefaultTargetTriple(), diags, "clang LLVM compiler",
                               vfs::getRealFileSystem());
  driver.setTargetAndMode(clang::driver::ToolChain::getTargetAndModeFromProgramName(argv[0]));
  driver.CC1Main = [](SmallVectorImpl<const char *> &a) -> int {
    if (a.size() >= 2 && StringRef(a[1]) == "-cc1as")
      return cc1as_main(ArrayRef(a).slice(2), a[0], nullptr);
    errs() << "marmot: compiling C needs the clang program: run marmot toolchain add clang\n";
    return 1;
  };

  std::unique_ptr<clang::driver::Compilation> c(driver.BuildCompilation(args));
  int res = 1;
  if (c && !c->containsError()) {
    SmallVector<std::pair<int, const clang::driver::Command *>, 4> failing;
    res = driver.ExecuteCompilation(*c, failing);
    for (const auto &f : failing)
      if (!res)
        res = f.first;
  }
  diags.getClient()->finish();
  return res;
}

// dropBackendOptions removes marmot-backend's own command line options (its category). They
// include -mcpu and -mattr, which lld registers again for each link (CommonLinkerContext
// registers LLVM's codegen flags); a second registration aborts.
void dropBackendOptions() {
  std::vector<cl::Option *> drop;
  for (auto &e : cl::getRegisteredOptions())
    for (cl::OptionCategory *c : e.second->Categories)
      if (c->getName() == "marmot-backend options") {
        drop.push_back(e.second);
        break;
      }
  for (cl::Option *o : drop)
    o->removeArgument();
}

int runLLD(int argc, const char **argv) {
  dropBackendOptions();
  std::vector<const char *> args(argv, argv + argc);
  lld::Result r = lld::lldMain(args, outs(), errs(), {{lld::Gnu, &lld::elf::link}, {lld::Wasm, &lld::wasm::link}});
  return r.retCode;
}

enum class Mode { Backend, Clang, LLD };

Mode modeOf(StringRef name) {
  if (name == "clang" || name.starts_with("clang-"))
    return Mode::Clang;
  if (name == "ld.lld" || name == "wasm-ld")
    return Mode::LLD;
  return Mode::Backend;
}

} // namespace

int main(int argc, char **argv) {
  StringRef self = sys::path::filename(argv[0]);
  Mode viaName = modeOf(self);
  if (viaName != Mode::Backend) {
    InitLLVM init(argc, argv);
    std::vector<const char *> a(argv, argv + argc);
    return viaName == Mode::Clang ? runClang(argc, a.data()) : runLLD(argc, a.data());
  }
  if (argc > 1) {
    StringRef m = argv[1];
    if (m == "clang" && argc > 2) {
      InitLLVM init(argc, argv);
      std::vector<const char *> a(argv + 2, argv + argc);
      return runClang(int(a.size()), a.data());
    }
    if (m == "ld.lld" || m == "wasm-ld") {
      InitLLVM init(argc, argv);
      std::vector<const char *> a(argv + 1, argv + argc);
      return runLLD(int(a.size()), a.data());
    }
  }
  return marmot_backend_main(argc, argv);
}
