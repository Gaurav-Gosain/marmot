// The -O2 object that background tier 1 makes defines every variable of the
// module, also one whose initializer is a go.init text: the tier0 reader keeps
// that text for later, and tier 1 reads the module with the same reader.
// UNSUPPORTED: aarch64
// RUN: rm -rf %t.cache %t.spool %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool
// RUN: %backend -tier0 -cache-dir %t.cache -tier1-spool %t.spool -tier1-run
// RUN: %backend -tier0 -batch %t.jobs -cache-dir %t.cache -tier1-spool %t.spool -time 2>&1 | grep -q " 1 tier 1 objects"
// RUN: %clang %t.a.o -o %t.exe && %t.exe; test $? -eq 42
module {
  llvm.mlir.global external @table() {addr_space = 0 : i32, go.init = "(i40;a5:other)"} : !llvm.struct<(i64, ptr)>
  llvm.mlir.global external @other() {addr_space = 0 : i32, go.init = "i2;"} : i64
  llvm.func @main() -> i32 {
    %t = llvm.mlir.addressof @table : !llvm.ptr
    %a = llvm.load %t : !llvm.ptr -> i64
    %pp = llvm.getelementptr %t[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, ptr)>
    %p = llvm.load %pp : !llvm.ptr -> !llvm.ptr
    %b = llvm.load %p : !llvm.ptr -> i64
    %s = llvm.add %a, %b : i64
    %r = llvm.trunc %s : i64 to i32
    llvm.return %r : i32
  }
}
