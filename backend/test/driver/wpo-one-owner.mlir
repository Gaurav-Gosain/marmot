// Both groups take the address of shared. Only the first emits its body.
// Reversing link order with a warm cache must change both object keys.
// RUN: rm -rf %t.cache
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-one-owner-b.mlir %t.b.o\n' > %t.jobs
// RUN: printf '%S/Inputs/wpo-one-owner-b.mlir %t.b.o\n%s %t.a.o\n' > %t.reverse
// A direct call to a noinline function also needs one definition.
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.jobs
// RUN: %llvm-nm --defined-only %t.a.o %t.b.o | grep -c 'only_call$' | %FileCheck %s --check-prefix=ONCE
// RUN: %clang %t.a.o %t.b.o -o %t.exe && %t.exe
// The default follows the target. An explicit setting with the same
// effective value reuses both objects.
// RUN: env -u MARMOT_ONE_OWNER %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DECL
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// Fragments and both kinds of stack maps veto the election. A warm cache
// must not return the earlier object that only declared shared.
// RUN: env -u MARMOT_ONE_OWNER %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -pcln-frags -time 2>&1 | %FileCheck %s --check-prefix=FRAGS
// RUN: %FileCheck %s --check-prefix=ROW < %t.b.o.pcln
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: env MARMOT_ONE_OWNER=0 %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -pcln-frags -time 2>&1 | %FileCheck %s --check-prefix=HIT --implicit-check-not="one owner is off"
// RUN: env MARMOT_ONE_OWNER=1 MARMOT_STACKMAPS=1 %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MAPS
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: env MARMOT_ONE_OWNER=1 MARMOT_STACKMAPS_LLVM=1 %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MAPS
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: env -u MARMOT_ONE_OWNER %backend -O2 -target=linux/amd64 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DECL
// RUN: env -u MARMOT_ONE_OWNER %backend -O2 -target=darwin/arm64 -wpo -batch %t.jobs -cache-dir %t.cache
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: env MARMOT_ONE_OWNER=0 %backend -O2 -target=darwin/arm64 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: env MARMOT_ONE_OWNER=0 %backend -O2 -wpo -batch %t.jobs -cache-dir %t.cache
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=DEF
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: env MARMOT_ONE_OWNER=0 %backend -O2 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MISS
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=DEF
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DECL
// RUN: %clang %t.a.o %t.b.o -o %t.exe && %t.exe
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.jobs -cache-dir %t.cache -j 1 -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.reverse -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MISS
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=DECL
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// RUN: %clang %t.b.o %t.a.o -o %t.exe && %t.exe
// A different contract vetoes the election even for the unchanged group.
// RUN: sed 's/@shared() -> i32 {/@shared() -> i32 attributes {passthrough = ["noinline"]} {/' %S/Inputs/wpo-one-owner-b.mlir > %t.other.mlir
// RUN: printf '%s %t.a.o\n%t.other.mlir %t.b.o\n' > %t.other
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.other -cache-dir %t.cache
// RUN: %llvm-nm %t.a.o | %FileCheck %s --check-prefix=DEF
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=DEF
// Split groups must also elect one owner. Lose the objects and rebuild
// from the cached inputs, then lose the inputs and recover the objects.
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -split-large=1 -batch %t.jobs -cache-dir %t.cache
// RUN: find %t.cache -name '*.o' -delete
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -split-large=1 -batch %t.jobs -cache-dir %t.cache -j 1
// RUN: %llvm-nm --defined-only $(cat %t.a.o.parts %t.b.o.parts) | grep -c 'shared$' | %FileCheck %s --check-prefix=ONCE
// RUN: %clang $(cat %t.a.o.parts %t.b.o.parts) -o %t.exe && %t.exe
// RUN: find %t.cache -name '*.prepared' -delete
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -split-large=1 -batch %t.jobs -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// ONCE: {{^1$}}
// FRAGS: batch: one owner is off because the build requests PC table fragments.
// ROW: F {{[0-9]+}} shared{{$}}
// ROW-NEXT: R 0 8 {{[0-9]+}}
// MAPS: batch: one owner is off because stack maps are on.
// DEF: {{[WT]}} {{_?}}shared
// DECL: U {{_?}}shared
// HIT: compiled 0 of 2 objects
// MISS: compiled 2 of 2 objects
module {
  llvm.func weak_odr @only_call() attributes {passthrough = ["noinline"]} {
    llvm.return
  }
  llvm.func linkonce_odr @shared() -> i32 {
    %v = llvm.mlir.constant(7 : i32) : i32
    llvm.return %v : i32
  }
  llvm.func @other() -> !llvm.ptr
  llvm.func @main() -> i32 {
    llvm.call @only_call() : () -> ()
    %a = llvm.mlir.addressof @shared : !llvm.ptr
    %b = llvm.call @other() : () -> !llvm.ptr
    %ne = llvm.icmp "ne" %a, %b : !llvm.ptr
    %r = llvm.zext %ne : i1 to i32
    llvm.return %r : i32
  }
}
