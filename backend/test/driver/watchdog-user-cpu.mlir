// The watchdog counts a job's user CPU only. System CPU is what the kernel
// spends for the job, and under a cgroup memory.high most of it is memory
// reclaim that other processes cause: a cold tuios build at the 8 GB cap
// failed on its largest module after a freeze. With MARMOT_MAX_SECONDS=2,
// a job that uses 3 s of system CPU in page faults (MARMOT_DEBUG_WATCHDOG_SYS,
// Linux only: elsewhere the hook does nothing) passes, and a job that spins
// 3 s of user CPU still dies.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n%t.d/b.mlir %t.b.o\n' > %t.jobs
// RUN: env MARMOT_DEBUG_WATCHDOG_REPORT=1 MARMOT_MAX_SECONDS=2 MARMOT_DEBUG_WATCHDOG_SYS=b.mlir:3000 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c1
// RUN: %not env MARMOT_MAX_SECONDS=2 MARMOT_DEBUG_WATCHDOG_SPIN=b.mlir:3000 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c2 2>&1 | %FileCheck %s
// CHECK: marmot-backend: time limit exceeded: {{[0-9.]+}} s of user CPU > 2 s while compiling {{.*}}/b.mlir
module {
  llvm.func @f() -> i64 {
    %0 = llvm.mlir.constant(1 : i64) : i64
    llvm.return %0 : i64
  }
}
