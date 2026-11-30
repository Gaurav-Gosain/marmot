// The watchdog limits each job of a batch in CPU time, not the whole
// process in wall time. With MARMOT_MAX_SECONDS=1: three jobs that each
// use 0.7 s of CPU (2.1 s in all) pass, and one that uses 2.5 s dies and
// names its input. A job that sleeps 2.5 s (no CPU, like a job frozen
// during a bench) passes. Before, one 1 s limit covered the whole process,
// and a cold tuios -release ran 5% from the default limit.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir && cp %s %t.d/c.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n%t.d/b.mlir %t.b.o\n%t.d/c.mlir %t.c.o\n' > %t.jobs
// The spin hook spins for CPU time, so a loaded machine does not let the
// 2.5 s job pass with less CPU than the limit.
// RUN: env MARMOT_MAX_SECONDS=1 MARMOT_DEBUG_WATCHDOG_SPIN=.mlir:700 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c1
// RUN: env MARMOT_MAX_SECONDS=1 MARMOT_DEBUG_WATCHDOG_SLEEP=b.mlir:2500 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c2
// RUN: not env MARMOT_MAX_SECONDS=1 MARMOT_DEBUG_WATCHDOG_SPIN=b.mlir:2500 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c3 2>&1 | %FileCheck %s
// RUN: sh %S/Inputs/watchdog-parent.sh %backend %t.jobs %t.c4 %t.pid | %FileCheck %s --check-prefix=PARENT
// PARENT: backend gone
// CHECK: marmot-backend: time limit exceeded: {{[0-9]+}} s of CPU > 1 s (MARMOT_MAX_SECONDS, scaled by the input size) while compiling {{.*}}b.mlir
module {
  llvm.func @f() -> i64 {
    %0 = llvm.mlir.constant(1 : i64) : i64
    llvm.return %0 : i64
  }
}
