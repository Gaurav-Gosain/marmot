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
}
