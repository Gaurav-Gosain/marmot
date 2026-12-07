// main of wpo-objkey.mlir plus a second address-taken function of type
// i64 (i64), the type u calls indirectly: u's key and object must change
// (one candidate before, two now).
module {
  llvm.func @"u.Apply"(!llvm.ptr, i64) -> i64
  llvm.func @"m.dbl"(%x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %r = llvm.add %x, %x : i64
    llvm.return %r : i64
  }
  llvm.func @"m.tri"(%x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %t = llvm.add %x, %x : i64
    %r = llvm.add %t, %x : i64
    llvm.return %r : i64
  }
  llvm.mlir.global external @"m.tab"() : !llvm.ptr {
    %f = llvm.mlir.addressof @"m.tri" : !llvm.ptr
    llvm.return %f : !llvm.ptr
  }
  llvm.func @main() -> i32 {
    %f = llvm.mlir.addressof @"m.dbl" : !llvm.ptr
    %c21 = llvm.mlir.constant(21 : i64) : i64
    %a = llvm.call @"u.Apply"(%f, %c21) : (!llvm.ptr, i64) -> i64
    %tp = llvm.mlir.addressof @"m.tab" : !llvm.ptr
    %g = llvm.load %tp : !llvm.ptr -> !llvm.ptr
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %z = llvm.call @"u.Apply"(%g, %c0) : (!llvm.ptr, i64) -> i64
    %b = llvm.add %a, %z : i64
    %r = llvm.trunc %b : i64 to i32
    llvm.return %r : i32
  }
}
