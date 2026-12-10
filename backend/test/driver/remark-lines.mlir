// Every loop and GPU remark of the backend is written in one piece. The
// backend optimizes modules on a thread pool, and llvm::errs() writes each <<
// on its own, so two threads' remark lines interleave and the driver drops
// them (backend/test/loops/gpu-rtsign.mlir lost its main.mmul remark).
// Inputs/remark_lines.py lists remarks written to errs() piece by piece.
// RUN: python3 %S/Inputs/remark_lines.py %S/../../lib %S/../../tools %S/../../tier0 | %FileCheck %s
// RUN: python3 %S/Inputs/remark_lines.py %S/Inputs/remarklines | %FileCheck %s --check-prefix=CASES
// CHECK-NOT: piece by piece
// CHECK: remark-lines: 0 statements
// CASES: cases.cpp:4: remark written to errs() piece by piece
// CASES-NEXT: cases.cpp:6: remark written to errs() piece by piece
// CASES-NEXT: remark-lines: 2 statements
module {
}
