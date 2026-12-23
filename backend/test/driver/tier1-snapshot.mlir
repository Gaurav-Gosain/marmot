// The spool path can change between checking and parsing. A FIFO lets the
// first open read the original module (returns 42). Replace the path before
// sending EOF, so any second open sees a different valid module (returns 43).
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %S/tier1.mlir %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: set -e; set -- %t.spool/*.mlir; test "$#" = 1; f=$1; rm "$f"; mkfifo "$f"; \
// RUN: sed 's/40 : i64/41 : i64/' %t.d/a.mlir > "$f.new"; \
// RUN: (mv "$f.new" "$f" && cat %t.d/a.mlir) > "$f" & writer=$!; \
// RUN: trap 'kill "$writer" 2>/dev/null || true' EXIT; \
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run; wait "$writer"; trap - EXIT
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | %FileCheck %s
// CHECK: 1 tier 1 objects
// RUN: %clang %t.a.o -o %t.exe
// RUN: %t.exe; test $? -eq 42
