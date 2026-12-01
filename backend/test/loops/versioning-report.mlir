// -loops-version-report=FILE: one JSON object per versioned loop, for
// verify/check -loops-version-report (RuleV.lean). The report only writes
// a file: the IR is the same with and without it. Each object parses,
// every expr id it names exists, and the panic exits the fast copy dropped
// are the reported checks (growth branches are not exits).
// RUN: rm -f %t.json
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -emit=llvm -o %t.off.ll %S/versioning-stride.mlir
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-version-report=%t.json -emit=llvm -o %t.on.ll %S/versioning-stride.mlir
// RUN: cmp %t.off.ll %t.on.ll
// RUN: env MARMOT_LOOPS_VERSION=1 %backend -O2 -loops-version-report=%t.json -emit=llvm -o %t.cache.ll %S/versioning-cache.mlir
// RUN: python3 %S/Inputs/version_report_check.py %t.json | %FileCheck %s
// CHECK: report ok: {{[1-9][0-9]*}} loops
// CHECK-SAME: stride
module {
}
