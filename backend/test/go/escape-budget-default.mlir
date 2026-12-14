// RUN: %marmot-opt --go-target-layout --go-escape %s | %FileCheck %s
// Without budgets on the module line the pass options hold (8192 bytes per
// object, 65536 per frame): every object below moves to the stack.
module {
  llvm.mlir.global external constant @"type:buf"() : !llvm.array<56 x i8>

  // CHECK-LABEL: llvm.func @budget
  // CHECK: go.new @"type:buf", !llvm.array<5000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8> stack
  // CHECK: go.new @"type:buf", !llvm.array<3000 x i8> stack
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
