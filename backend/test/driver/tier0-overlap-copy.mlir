// tier0 copies of an aggregate load into a store (MIR Op::Copy8) whose
// ranges may overlap, as *(*[3]byte)(b[1:4]) = *(*[3]byte)(b[0:3]), on both
// targets from any host: the copy goes backward when the destination is
// above the source. With one base register the direction is fixed in the
// code (up3 backward, down3 forward); with two (mv24) the code compares the
// addresses. The x86-64 emitter had this since 95e2c54a, and arm64 still
// copied forward (run/core/overlap_copy failed on the Mac only).
// RUN: rm -rf %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir && cp %s %t.d/b.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs.a && printf '%t.d/b.mlir %t.b.o\n' > %t.jobs.b
// RUN: %backend -target arm64-apple-macosx14.0 -tier0 -batch %t.jobs.a -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.a.o | %FileCheck %s --check-prefix=A64
// RUN: %backend -target x86_64-unknown-linux-gnu -tier0 -batch %t.jobs.b -time 2>&1 | %FileCheck %s --check-prefix=STATS
// RUN: %llvm-objdump -d --no-show-raw-insn %t.b.o | %FileCheck %s --check-prefix=X64
// STATS: tier0: 3 functions, 0 fallbacks
//
// A64-LABEL: <_up3>:
// A64: ldrb {{w[0-9]+}}, [{{x[0-9]+}}, #0x2]
// A64-NEXT: strb {{w[0-9]+}}, [{{x[0-9]+}}, #0x3]
// A64-NEXT: ldrh {{w[0-9]+}}, [{{x[0-9]+}}]
// A64-NEXT: sturh {{w[0-9]+}}, [{{x[0-9]+}}, #0x1]
// A64-LABEL: <_down3>:
// A64: ldurh {{w[0-9]+}}, [{{x[0-9]+}}, #0x1]
// A64-NEXT: strh {{w[0-9]+}}, [{{x[0-9]+}}]
// A64-NEXT: ldrb {{w[0-9]+}}, [{{x[0-9]+}}, #0x3]
// A64-NEXT: strb {{w[0-9]+}}, [{{x[0-9]+}}, #0x2]
// A64-LABEL: <_mv24>:
// A64: cmp {{x[0-9]+}}, {{x[0-9]+}}
// A64-NEXT: b.hi
//
// X64-LABEL: <up3>:
// X64: 0x2(%r{{[a-z0-9]+}})
// X64-NEXT: 0x3(%r{{[a-z0-9]+}})
// X64-NEXT: (%r{{[a-z0-9]+}})
// X64-NEXT: 0x1(%r{{[a-z0-9]+}})
// X64-LABEL: <down3>:
// X64: 0x1(%r{{[a-z0-9]+}})
// X64-NEXT: (%r{{[a-z0-9]+}})
// X64-NEXT: 0x3(%r{{[a-z0-9]+}})
// X64-NEXT: 0x2(%r{{[a-z0-9]+}})
// X64-LABEL: <mv24>:
// X64: cmp
// X64-NEXT: jg
module {
  llvm.func @up3(%p: !llvm.ptr) {
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i8
    %v = llvm.load %p {alignment = 1 : i64} : !llvm.ptr -> !llvm.array<3 x i8>
    llvm.store %v, %q {alignment = 1 : i64} : !llvm.array<3 x i8>, !llvm.ptr
    llvm.return
  }
  llvm.func @down3(%p: !llvm.ptr) {
    %q = llvm.getelementptr %p[1] : (!llvm.ptr) -> !llvm.ptr, i8
    %v = llvm.load %q {alignment = 1 : i64} : !llvm.ptr -> !llvm.array<3 x i8>
    llvm.store %v, %p {alignment = 1 : i64} : !llvm.array<3 x i8>, !llvm.ptr
    llvm.return
  }
  llvm.func @mv24(%d: !llvm.ptr, %s: !llvm.ptr) {
    %v = llvm.load %s {alignment = 1 : i64} : !llvm.ptr -> !llvm.array<24 x i8>
    llvm.store %v, %d {alignment = 1 : i64} : !llvm.array<24 x i8>, !llvm.ptr
    llvm.return
  }
}
