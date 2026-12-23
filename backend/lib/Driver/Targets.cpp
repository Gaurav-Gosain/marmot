// Targets.cpp: lazy LLVM target initialization.
//
// ARCH FILE: this is the one place that names concrete architectures. Add a
// new architecture by adding a case below and its libraries to the static
// link list in CMakeLists.txt.
#include "marmot/Driver/Targets.h"

#include "llvm/TargetParser/Host.h"
#include <cstdlib>
#include <mutex>
#if defined(__APPLE__)
#include <sys/sysctl.h>
#endif

extern "C" {
#if MARMOT_HAVE_AARCH64
void LLVMInitializeAArch64TargetInfo();
void LLVMInitializeAArch64Target();
void LLVMInitializeAArch64TargetMC();
void LLVMInitializeAArch64AsmPrinter();
void LLVMInitializeAArch64AsmParser();
#endif
#if MARMOT_HAVE_X86
void LLVMInitializeX86TargetInfo();
void LLVMInitializeX86Target();
void LLVMInitializeX86TargetMC();
void LLVMInitializeX86AsmPrinter();
void LLVMInitializeX86AsmParser();
#endif
#if MARMOT_HAVE_WASM
void LLVMInitializeWebAssemblyTargetInfo();
void LLVMInitializeWebAssemblyTarget();
void LLVMInitializeWebAssemblyTargetMC();
void LLVMInitializeWebAssemblyAsmPrinter();
void LLVMInitializeWebAssemblyAsmParser();
#endif
}

namespace marmot {

bool initTargetFor(const llvm::Triple &triple, std::string &err) {
  static std::once_flag aarch64Once, x86Once, wasmOnce;
  switch (triple.getArch()) {
  case llvm::Triple::aarch64:
#if MARMOT_HAVE_AARCH64
    std::call_once(aarch64Once, [] {
      LLVMInitializeAArch64TargetInfo();
      LLVMInitializeAArch64Target();
      LLVMInitializeAArch64TargetMC();
      LLVMInitializeAArch64AsmPrinter();
      LLVMInitializeAArch64AsmParser();
    });
    return true;
#else
    (void)aarch64Once;
    err = "this marmot-backend was built with an LLVM without the AArch64 target: arm64 targets need one (LLVM_TARGETS_TO_BUILD with AArch64)";
    return false;
#endif
  case llvm::Triple::x86_64:
#if MARMOT_HAVE_X86
    std::call_once(x86Once, [] {
      LLVMInitializeX86TargetInfo();
      LLVMInitializeX86Target();
      LLVMInitializeX86TargetMC();
      LLVMInitializeX86AsmPrinter();
      LLVMInitializeX86AsmParser();
    });
    return true;
#else
    (void)x86Once;
    err = "this marmot-backend was built with an LLVM without the X86 target: amd64 targets need one (LLVM_TARGETS_TO_BUILD with X86)";
    return false;
#endif
  case llvm::Triple::wasm32:
#if MARMOT_HAVE_WASM
    std::call_once(wasmOnce, [] {
      LLVMInitializeWebAssemblyTargetInfo();
      LLVMInitializeWebAssemblyTarget();
      LLVMInitializeWebAssemblyTargetMC();
      LLVMInitializeWebAssemblyAsmPrinter();
      LLVMInitializeWebAssemblyAsmParser();
    });
    return true;
#else
    (void)wasmOnce;
    err = "this marmot-backend was built with an LLVM without the WebAssembly target: -target wasip1/wasm needs one (LLVM_TARGETS_TO_BUILD with WebAssembly)";
    return false;
#endif
  default:
    err = "unsupported target architecture: " + triple.getArchName().str();
    return false;
  }
}

// On macOS the default triple carries the Darwin kernel version, which maps
// to a macOS version that does not always match the real one. Use
// MACOSX_DEPLOYMENT_TARGET if set, else the running macOS product version,
// the same way clang does.
llvm::Triple hostTriple() {
  llvm::Triple t(llvm::Triple::normalize(llvm::sys::getDefaultTargetTriple()));
#if defined(__APPLE__)
  std::string ver;
  if (const char *env = std::getenv("MACOSX_DEPLOYMENT_TARGET"))
    ver = env;
  if (ver.empty()) {
    char buf[64];
    size_t len = sizeof(buf);
    if (sysctlbyname("kern.osproductversion", buf, &len, nullptr, 0) == 0)
      ver.assign(buf, strnlen(buf, len));
  }
  if (!ver.empty())
    t = llvm::Triple(t.getArchName().str() + "-apple-macosx" + ver);
#endif
  return t;
}

llvm::Triple targetTriple(const std::string &target) {
  if (target.empty())
    return hostTriple();
  if (target.find('/') != std::string::npos) {
    std::string os = target.substr(0, target.find('/'));
    std::string arch = target.substr(target.find('/') + 1);
    std::string llarch = arch == "amd64" ? "x86_64" : arch == "arm64" ? "aarch64" : arch;
    if (os == "darwin") {
      llvm::Triple h = hostTriple();
      std::string ver = h.isMacOSX() ? h.getOSName().str() : "macosx11.0";
      return llvm::Triple((arch == "arm64" ? "arm64" : llarch) + "-apple-" + ver);
    }
    if (os == "linux")
      return llvm::Triple(llarch + "-unknown-linux-gnu");
    if (os == "wasip1" && arch == "wasm") // 32-bit memory, as WASI preview 1
      return llvm::Triple("wasm32-unknown-wasip1");
    return llvm::Triple(llarch + "-unknown-" + os);
  }
  return llvm::Triple(llvm::Triple::normalize(target));
}

std::string defaultCPU(const llvm::Triple &triple) {
  // Binaries are portable: every target gets a fixed baseline CPU, also
  // when it is the host, as gc's defaults GOAMD64=v1 and GOARM64=v8.0. A
  // build on a newer machine then runs on an older one (an arm64 build on
  // a Neoverse host runs on a Raspberry Pi). The driver passes -mcpu for
  // GOAMD64=vN and -mattr for GOARM64; hot x86-64 loops get v3 clones
  // chosen at run time (loops); -mcpu=native tunes for the host.
  switch (triple.getArch()) {
  case llvm::Triple::x86_64:
    return "x86-64";
  case llvm::Triple::aarch64:
    // Every Apple silicon Mac has at least the M1's features.
    return triple.isOSDarwin() ? "apple-m1" : "generic";
  case llvm::Triple::wasm32:
    return "generic";
  default:
    return "";
  }
}

} // namespace marmot
