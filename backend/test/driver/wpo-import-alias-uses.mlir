// The first accessor compares a weak alias with its target. The second
// loads from a linkonce alias that the home optimizer can eliminate.
// RUN: for kind in compare load; do \
// RUN:   expect=0; if [ "$kind" = load ]; then expect=42; fi; \
// RUN:   printf "%s %t.a.o\n%S/Inputs/alias-$kind.mlir %t.b.o\n" > %t.ab; \
// RUN:   printf "%S/Inputs/alias-$kind.mlir %t.b.o\n%s %t.a.o\n" > %t.ba; \
// RUN:   for batch in %t.ab %t.ba; do for flag in -no-import ''; do \
// RUN:     %backend -O2 -wpo -verify-each $flag -batch $batch || exit 1; \
// RUN:     %clang %t.a.o %t.b.o -o %t.exe || exit 1; \
// RUN:     %t.exe; test $? -eq $expect || exit 1; \
// RUN:     %clang %t.b.o %t.a.o -o %t.exe || exit 1; \
// RUN:     %t.exe; test $? -eq $expect || exit 1; \
// RUN:   done; done; \
// RUN: done
module {
  llvm.func @accessor() -> i32
  llvm.func @main() -> i32 {
    %r = llvm.call @accessor() : () -> i32
    llvm.return %r : i32
  }
}
