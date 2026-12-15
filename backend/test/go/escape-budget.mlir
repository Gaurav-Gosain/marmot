// RUN: %marmot-opt --go-target-layout --go-escape %s | %FileCheck %s
// The module line carries smaller escape budgets (codegen writes them for
// wasm32, whose goroutine stacks are small): an object over
// go.stack_object_max stays on the heap, and objects stop moving to the
// stack once the frame holds go.stack_frame_max bytes of them.
module attributes {go.stack_object_max = 4096 : i64, go.stack_frame_max = 7168 : i64} {
  llvm.mlir.global external constant @"type:buf"() : !llvm.array<56 x i8>

  // CHECK-LABEL: llvm.func @budget
  // CHECK: go.new @"type:buf", !llvm.array<5000 x i8>{{$}}
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8>{{$}}
  llvm.func @budget() -> i8 {
    %a = go.new @"type:buf", !llvm.array<5000 x i8>
    %b = go.new @"type:buf", !llvm.array<3000 x i8>
    %c = go.new @"type:buf", !llvm.array<3000 x i8>
    %d = go.new @"type:buf", !llvm.array<3000 x i8>
    %va = llvm.load %a : !llvm.ptr -> i8
    %vb = llvm.load %b : !llvm.ptr -> i8
    %vc = llvm.load %c : !llvm.ptr -> i8
    %vd = llvm.load %d : !llvm.ptr -> i8
    %s1 = llvm.add %va, %vb : i8
    %s2 = llvm.add %vc, %vd : i8
    %s = llvm.add %s1, %s2 : i8
    llvm.return %s : i8
  }

  // Codegen's own frame slots count against the same budget: with 6000
  // bytes of allocas, a 3000-byte object no longer fits in 7168.
  // CHECK-LABEL: llvm.func @shared
  // CHECK: go.new @"type:buf", !llvm.array<1000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8>{{$}}
  llvm.func @shared() -> i8 {
    %one = llvm.mlir.constant(1 : i64) : i64
    %slot = llvm.alloca %one x !llvm.array<6000 x i8> : (i64) -> !llvm.ptr
    %a = go.new @"type:buf", !llvm.array<1000 x i8>
    %b = go.new @"type:buf", !llvm.array<3000 x i8>
    %v0 = llvm.load %slot : !llvm.ptr -> i8
    %va = llvm.load %a : !llvm.ptr -> i8
    %vb = llvm.load %b : !llvm.ptr -> i8
    %s1 = llvm.add %v0, %va : i8
    %s = llvm.add %s1, %vb : i8
    llvm.return %s : i8
  }

  // So do the return slots of calls that return a struct or an array.
  // CHECK-LABEL: llvm.func @retslot
  // CHECK: go.new @"type:buf", !llvm.array<1000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8>{{$}}
  llvm.func @big6000() -> !llvm.array<6000 x i8>
  llvm.func @retslot() -> i8 {
    %r = llvm.call @big6000() : () -> !llvm.array<6000 x i8>
    %a = go.new @"type:buf", !llvm.array<1000 x i8>
    %b = go.new @"type:buf", !llvm.array<3000 x i8>
    %v0 = llvm.extractvalue %r[0] : !llvm.array<6000 x i8>
    %va = llvm.load %a : !llvm.ptr -> i8
    %vb = llvm.load %b : !llvm.ptr -> i8
    %s1 = llvm.add %v0, %va : i8
    %s = llvm.add %s1, %vb : i8
    llvm.return %s : i8
  }
}
