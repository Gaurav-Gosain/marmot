// main of wpo-objkey.mlir plus an address-taken function of another type
// (i64 ()), called indirectly here only: u's object key must not change.
module {
  llvm.func @"u.Apply"(!llvm.ptr, i64) -> i64
  llvm.func @"m.dbl"(%x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %r = llvm.add %x, %x : i64
    llvm.return %r : i64
  }
  llvm.func @"m.seven"() -> i64 attributes {passthrough = ["noinline"]} {
    %c = llvm.mlir.constant(7 : i64) : i64
    llvm.return %c : i64
  }
  llvm.mlir.global external @"m.tab"() : !llvm.ptr {
    %f = llvm.mlir.addressof @"m.seven" : !llvm.ptr
    llvm.return %f : !llvm.ptr
  }
  llvm.func @main() -> i32 {
    %f = llvm.mlir.addressof @"m.dbl" : !llvm.ptr
    %c21 = llvm.mlir.constant(21 : i64) : i64
    %a = llvm.call @"u.Apply"(%f, %c21) : (!llvm.ptr, i64) -> i64
    %tp = llvm.mlir.addressof @"m.tab" : !llvm.ptr
    %g = llvm.load %tp : !llvm.ptr -> !llvm.ptr
    %s = llvm.call %g() : !llvm.ptr, () -> i64
    %c7 = llvm.mlir.constant(7 : i64) : i64
    %d = llvm.sub %s, %c7 : i64
    %b = llvm.add %a, %d : i64
    %r = llvm.trunc %b : i64 to i32
    llvm.return %r : i32
  }
}
