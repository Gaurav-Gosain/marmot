// MARMOT_PANICSITE=1: each check gets a panic block of its own, with the
// location of the check, and the runtime panic functions are nomerge, so
// LLVM keeps one call per check through -O2. Then each panic has a pc of its
// own and the pc table gives it the line of its check. Without the switch the
// checks of a function share one panic block (index-lower.mlir), and the
// shared call has one line for all of them.
// RUN: env MARMOT_PANICSITE=1 %marmot-opt --go-target-layout --go-to-llvm --mlir-print-debuginfo --mlir-print-local-scope %s | %FileCheck %s
// RUN: %marmot-opt --go-target-layout --go-to-llvm %s | %FileCheck %s --check-prefix=OFF
// RUN: env MARMOT_PANICSITE=1 %backend -O2 -target linux/amd64 -emit=asm -o - %s | %FileCheck %s --check-prefix=ASM
// RUN: %backend -O2 -target linux/amd64 -emit=asm -o - %s | %FileCheck %s --check-prefix=ASMOFF
module {
  // OFF-NOT: nomerge
  // CHECK-LABEL: llvm.func @two
  // CHECK: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[P1:bb[0-9]+]]
  // CHECK: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[P2:bb[0-9]+]]
  // CHECK: ^[[P1]]:
  // CHECK-NEXT: llvm.call @runtime.panicnil() : () -> () loc("site.go":12:5)
  // CHECK: ^[[P2]]:
  // CHECK-NEXT: llvm.call @runtime.panicnil() : () -> () loc("site.go":13:5)
  // OFF-LABEL: llvm.func @two
  // OFF: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[P:bb[0-9]+]]
  // OFF: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[P]]
  // OFF: llvm.call @runtime.panicnil()
  // OFF-NOT: llvm.call @runtime.panicnil()
  // ASM-LABEL: two:
  // ASM-COUNT-2: call{{.*}}runtime.panicnil
  // ASM-NOT: call{{.*}}runtime.panicnil
  // ASM: .Lfunc_end
  // ASMOFF-LABEL: two:
  // ASMOFF: call{{.*}}runtime.panicnil
  // ASMOFF-NOT: call{{.*}}runtime.panicnil
  // ASMOFF: .Lfunc_end
  llvm.func @two(%p: !llvm.ptr, %q: !llvm.ptr) -> i64 {
    go.nil_check %p loc("site.go":12:5)
    %a = llvm.load %p : !llvm.ptr -> i64
    go.nil_check %q loc("site.go":13:5)
    %b = llvm.load %q : !llvm.ptr -> i64
    %s = llvm.add %a, %b : i64
    llvm.return %s : i64
  }

  // Bounds checks: one panicBounds call per check, each with its own
  // arguments in place of block arguments.
  // CHECK-LABEL: llvm.func @idx2
  // CHECK: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[B1:bb[0-9]+]]
  // CHECK: llvm.cond_br %{{.*}}, ^{{.*}}, ^[[B2:bb[0-9]+]]
  // CHECK: ^[[B1]]
  // CHECK-NEXT: llvm.call @runtime.panicBounds({{.*}}) loc("site.go":20:7)
  // CHECK: ^[[B2]]
  // CHECK-NEXT: llvm.call @runtime.panicBounds({{.*}}) loc("site.go":21:7)
  // The panic functions are nomerge.
  // CHECK-DAG: llvm.func @runtime.panicnil() attributes {passthrough = [{{.*}}"nomerge"{{.*}}]}
  // CHECK-DAG: llvm.func @runtime.panicBounds({{.*}}) attributes {passthrough = [{{.*}}"nomerge"{{.*}}]}
  // ASM-LABEL: idx2:
  // ASM-COUNT-2: call{{.*}}runtime.panicBounds
  // ASM-NOT: call{{.*}}runtime.panicBounds
  // ASM: .Lfunc_end
  // ASMOFF-LABEL: idx2:
  // ASMOFF: call{{.*}}runtime.panicBounds
  // ASMOFF-NOT: call{{.*}}runtime.panicBounds
  // ASMOFF: .Lfunc_end
  llvm.func @idx2(%p: !llvm.ptr, %i: i64, %j: i64, %n: i64) -> i32 {
    %a = go.index %p[%i] len %n, i32 : i64 loc("site.go":20:7)
    %v = llvm.load %a : !llvm.ptr -> i32
    %b = go.index %p[%j] len %n, i32 : i64 loc("site.go":21:7)
    %w = llvm.load %b : !llvm.ptr -> i32
    %s = llvm.add %v, %w : i32
    llvm.return %s : i32
  }
}
