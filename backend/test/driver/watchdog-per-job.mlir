// The watchdog limits each job of a batch in CPU time, not the whole
// process in wall time. With MARMOT_MAX_SECONDS=2: three jobs that each
// spin 0.8 s of CPU (2.4 s in all) pass, and one that spins 3 s dies and
// names its input. A job that sleeps 3 s (no CPU, like a job frozen during
// a bench) passes. Each spin is 40% of the limit: a 0.7 s spin under a
// 1 s limit failed once on a loaded host, and 40 runs of a probe with
// a log of every job window did not reproduce it. When a job passes its
// limit, MARMOT_DEBUG_WATCHDOG_REPORT=1 (set here) makes the backend print
// every open and recently closed window with its CPU and the page faults
// of the process, so a failure of this test names its cause. Before, one 1 s limit covered the whole process, and a
// cold tuios -release ran 5% from the default limit.
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir && cp %s %t.d/c.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n%t.d/b.mlir %t.b.o\n%t.d/c.mlir %t.c.o\n' > %t.jobs
// The hooks take an input base name (* for every job), compared whole.
// The spin hook spins for CPU time, so a loaded machine does not let the
// 3 s job pass with less CPU than the limit.
// RUN: env MARMOT_DEBUG_WATCHDOG_REPORT=1 MARMOT_MAX_SECONDS=2 MARMOT_DEBUG_WATCHDOG_SPIN=*:800 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c1
// RUN: env MARMOT_DEBUG_WATCHDOG_REPORT=1 MARMOT_MAX_SECONDS=2 MARMOT_DEBUG_WATCHDOG_SLEEP=b.mlir:3000 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c2
// RUN: %not env MARMOT_DEBUG_WATCHDOG_REPORT=1 MARMOT_MAX_SECONDS=2 MARMOT_DEBUG_WATCHDOG_SPIN=b.mlir:3000 %backend -O2 -j 1 -batch %t.jobs -cache-dir %t.c3 2>&1 | %FileCheck %s
// RUN: sh %S/Inputs/watchdog-parent.sh %backend %t.jobs %t.c4 %t.pid | %FileCheck %s --check-prefix=PARENT
// PARENT: backend gone
// CHECK: marmot-backend: time limit exceeded: {{[0-9.]+}} s of user CPU > 2 s while compiling {{.*}}/b.mlir
// CHECK: marmot-backend: set MARMOT_MAX_SECONDS to raise the limit
// CHECK: marmot-backend: open window {{.*}}/b.mlir: {{[0-9.]+}} s of CPU since its start
// CHECK: marmot-backend: closed window {{.*}}/a.mlir: {{[0-9.]+}} s of CPU
// CHECK: marmot-backend: process page faults:
module {
  llvm.func @f() -> i64 {
    %0 = llvm.mlir.constant(1 : i64) : i64
    llvm.return %0 : i64
  }
}
