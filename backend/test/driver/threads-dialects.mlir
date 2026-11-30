// Every MLIR context that threads share has all its dialects loaded
// first. The tier0 reader reads the bodies of a module over 1 MB on
// several threads, and a {go.unsafe} attribute in a body made one thread
// load the Go dialect while others used the context: the backend crashed
// in getOrLoadDialect (run/core/eq_matrix). The checker finds every
// enableMultithreading in the backend sources and wants a
// loadAllAvailableDialects before it. The module is read 100 times on 8
// threads.
// RUN: python3 %S/Inputs/threads_dialects.py %S/../../.. | %FileCheck %s --check-prefix=SRC
// SRC: threads-dialects: {{[0-9]+}} sites, 0 problems
// RUN: python3 %S/Inputs/threads_dialects_gen.py %t.mlir
// RUN: printf '%t.mlir %t.o\n' > %t.jobs
// RUN: sh -c 'i=0; while [ $i -lt 100 ]; do rm -rf %t.c; "$0" -tier0 -j 8 -batch %t.jobs -cache-dir %t.c || exit 1; i=$((i+1)); done; echo ok' %backend | %FileCheck %s
// CHECK: ok
module {
}
