// u of wpo-objkey.mlir: one indirect call of type i64 (i64).
module {
  llvm.func @"u.Apply"(%f: !llvm.ptr, %x: i64) -> i64 attributes {passthrough = ["noinline"]} {
    %r = llvm.call %f(%x) : !llvm.ptr, (i64) -> i64
    llvm.return %r : i64
  }
}
