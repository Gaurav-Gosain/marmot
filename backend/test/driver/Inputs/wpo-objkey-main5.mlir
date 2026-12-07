// main of wpo-objkey.mlir with m.dbl linkonce_odr: the candidate set of
// u's call type is the same, but its one candidate is copyable, so u may
// not call it directly (another module may drop its copy).
module {
  llvm.func @"u.Apply"(!llvm.ptr, i64) -> i64
  llvm.func linkonce_odr @"m.dbl"(%x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %r = llvm.add %x, %x : i64
    llvm.return %r : i64
  }
  llvm.func @main() -> i32 {
    %f = llvm.mlir.addressof @"m.dbl" : !llvm.ptr
    %c21 = llvm.mlir.constant(21 : i64) : i64
    %a = llvm.call @"u.Apply"(%f, %c21) : (!llvm.ptr, i64) -> i64
    %r = llvm.trunc %a : i64 to i32
    llvm.return %r : i32
  }
}
