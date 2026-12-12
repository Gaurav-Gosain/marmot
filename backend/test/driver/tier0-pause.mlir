// tier0 cpu.Pause: llvm.x86.sse2.pause and llvm.aarch64.hint 1, which
// the front end emits for cpu.Pause, are one PAUSE or YIELD instruction on
// both targets from any host, with no fallback to LLVM.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs.a && printf '%t.d/b.mlir %t.b.o\n' > %t.jobs.b
// RUN: %backend -target arm64-apple-macosx14.0 -tier0 -batch %t.jobs.a -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.a.o | %FileCheck %s --check-prefix=A64
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs.b -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.b.o | %FileCheck %s --check-prefix=X64
// STATS: tier0: 2 functions, 0 fallbacks
//
// A64-LABEL: <_spinx>:
// A64-LABEL: <_spina>:
// A64: yield
// A64: ret
//
// X64-LABEL: <spinx>:
// X64: pause
// X64: ret
module {
  llvm.func @spinx() {
    llvm.call_intrinsic "llvm.x86.sse2.pause"() : () -> ()
    llvm.return
  }
  llvm.func @spina() {
    %c1 = llvm.mlir.constant(1 : i32) : i32
    llvm.call_intrinsic "llvm.aarch64.hint"(%c1) : (i32) -> ()
    llvm.return
  }
}
