// A go.init text keeps the private globals it names, also a name that comes
// after a float whose hex digits have an 'a' (it is no name: 'a' LENGTH ':'
// starts one). Tier0 reads the text itself when it drops unused globals.
// RUN: %backend -O0 -o %t.o %s && %clang %t.o -o %t.exe && %t.exe; test $? -eq 42
// RUN: printf '%s %t0.o\n' > %t.jobs
// RUN: %backend -tier0 -batch %t.jobs -time > %t.err 2>&1
// RUN: grep -q "tier0: 1 functions, 0 fallbacks" %t.err && %not grep "gave up" %t.err
// RUN: %clang %t0.o -o %t0.exe && %t0.exe; test $? -eq 42
// With a function for LLVM (an i100), the module LLVM gets has the initializers.
// UNSUPPORTED: aarch64
// RUN: rm -f %t1.o.parts && sed -e 's/i32 to i64/i32 to i100/' -e 's/%w : i64/%w : i100/' %s > %t1.mlir
// RUN: printf '%t1.mlir %t1.o\n' > %t1.jobs
// RUN: %backend -tier0 -batch %t1.jobs -time > %t1.err 2>&1
// RUN: grep -q "1 modules need LLVM" %t1.err && %not grep "gave up" %t1.err
// RUN: %clang $(cat %t1.o.parts) -o %t1.exe && %t1.exe; test $? -eq 42
// A text tier0 cannot read is an error that names the global.
// RUN: sed 's/a1:x/a1x/' %s > %t2.mlir && printf '%t2.mlir %t2.o\n' > %t2.jobs
// RUN: %not %backend -tier0 -batch %t2.jobs 2>&1 | grep -q "global g: bad go.init at offset"
module {
  llvm.mlir.global private constant @x() {addr_space = 0 : i32, go.init = "i2;"} : i64
  llvm.mlir.global private constant @a9() {addr_space = 0 : i32, go.init = "i40;"} : i64
  llvm.mlir.global private constant @g() {addr_space = 0 : i32, go.init = "((f426d1a94a2000000f3fb999999999999aa1:x)(zf412e8480a1100000a2:a9))"} : !llvm.array<2 x struct<(f64, f64, ptr)>>
  llvm.func @main() -> i32 {
    %g = llvm.mlir.addressof @g : !llvm.ptr
    %pp = llvm.getelementptr %g[0, 0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<2 x struct<(f64, f64, ptr)>>
    %p = llvm.load %pp : !llvm.ptr -> !llvm.ptr
    %a = llvm.load %p : !llvm.ptr -> i64
    %qq = llvm.getelementptr %g[0, 1, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<2 x struct<(f64, f64, ptr)>>
    %q = llvm.load %qq : !llvm.ptr -> !llvm.ptr
    %b = llvm.load %q : !llvm.ptr -> i64
    %s = llvm.add %a, %b : i64
    %t = llvm.trunc %s : i64 to i32
    %w = llvm.zext %t : i32 to i64
    %r = llvm.trunc %w : i64 to i32
    llvm.return %r : i32
  }
}
