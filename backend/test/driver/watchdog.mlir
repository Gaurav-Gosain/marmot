// The watchdog ends the process with status 3 and names the input.
// The time limit counts the job's CPU time (watchdog-per-job.mlir has the
// batch cases): a job that spins for 3 s of CPU dies at MARMOT_MAX_SECONDS=1.
// A process that waits on its input uses no CPU and is not stopped by this
// limit; the check for no progress in 10 minutes catches that.
// RUN: not env MARMOT_MAX_SECONDS=1 MARMOT_DEBUG_WATCHDOG_SPIN=watchdog.mlir:3000 %backend -o %t.o %s 2>&1 | %FileCheck %s --check-prefix=TIME
// RUN: sleep 2 | env MARMOT_MAX_MEM_MB=1 %not %backend -o %t.o - 2>&1 | %FileCheck %s --check-prefix=MEM
// RUN: env MARMOT_MAX_MEM_MB=0 MARMOT_MAX_SECONDS=0 %backend -o %t.o %s
// TIME: marmot-backend: time limit exceeded: {{[0-9]+}} s of CPU > 1 s (MARMOT_MAX_SECONDS, scaled by the input size) while compiling {{.*}}watchdog.mlir
// MEM: marmot-backend: memory limit exceeded: {{[0-9]+}} MB > 1 MB (MARMOT_MAX_MEM_MB)
module {
  llvm.func @f() {
    llvm.return
  }
}
