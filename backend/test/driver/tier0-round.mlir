// tier0 floor, ceil, trunc and roundeven (llvm.floor and its kin, which
// the front end emits for math.Floor, Ceil, Trunc and RoundToEven) on both
// targets from any host: no function falls back to LLVM, and the exact
// expansion (MirBuild.cpp) calls no C library function.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs.a && printf '%t.d/b.mlir %t.b.o\n' > %t.jobs.b
// RUN: %backend -target arm64-apple-macosx14.0 -tier0 -batch %t.jobs.a -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.a.o | %FileCheck %s --check-prefix=A64
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs.b -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.b.o | %FileCheck %s --check-prefix=X64
// STATS: tier0: 4 functions, 0 fallbacks
//
// A64-NOT: {{[[:space:]]bl[[:space:]]}}
// X64-NOT: {{[[:space:]]call[[:space:]]}}
module {
  llvm.func @fl(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.floor.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @ce(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.ceil.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @tr(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.trunc.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
  llvm.func @re(%a: f64) -> f64 {
    %r = llvm.call_intrinsic "llvm.roundeven.f64"(%a) : (f64) -> f64
    llvm.return %r : f64
  }
}
