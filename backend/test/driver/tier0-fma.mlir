// tier0 fma of f64 (math.FMA) on both targets from any host: x86-64
// tier 0 code has no FMA instruction and calls the runtime's rt_fma, not
// the C library's fma (builds do not link libm). arm64 uses FMADD.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs.a && printf '%t.d/b.mlir %t.b.o\n' > %t.jobs.b
// RUN: %backend -target arm64-apple-macosx14.0 -tier0 -batch %t.jobs.a -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.a.o | %FileCheck %s --check-prefix=A64
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs.b -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -dr --no-show-raw-insn %t.b.o | %FileCheck %s --check-prefix=X64
// STATS: tier0: 1 functions, 0 fallbacks
//
// A64: fmadd
// A64-NOT: {{[[:space:]]bl[[:space:]]}}
// X64: R_X86_64_PLT32 rt_fma
// X64-NOT: {{[[:space:]]}}fma{{$}}
module {
  llvm.func @fm(%a: f64, %b: f64, %c: f64) -> f64 {
    %r = llvm.intr.fma(%a, %b, %c) : (f64, f64, f64) -> f64
    llvm.return %r : f64
  }
}
