// wpo-import-tlinks.mlir: b.Get calls a.Get, which -wpo imports. get_a and
// get_b have C names, so they are roots of the whole program.
module {
  llvm.func @"a.Get"() -> !llvm.ptr
  llvm.func @"b.Get"() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.call @"a.Get"() : () -> !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @get_a() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.call @"a.Get"() : () -> !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @get_b() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.call @"b.Get"() : () -> !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
}
