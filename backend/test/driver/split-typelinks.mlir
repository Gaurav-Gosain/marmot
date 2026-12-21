// A definition that an ELF record names by !associated stays in one group
// of a split module, the record's, as weak_odr; the other groups declare
// it. Linkonce copies in several groups let the linker keep another group's
// copy, and the record, tied to the discarded copy by SHF_LINK_ORDER, went
// with it under --gc-sections: for a type link entry (marmot_tlinks),
// reflect then built a second descriptor of the type (protobuf-go -release
// on Linux, "types from different scopes"). The same rule covers a
// marmot_gcvars scan record of a linkonce variable. The program checks that
// every function sees one descriptor and one variable, and that each
// section lists its definition.
// RUN: rm -rf %t.cache %t.d && mkdir -p %t.d && cp %s %t.d/a.mlir
// RUN: printf '%t.d/a.mlir %t.a.o\n' > %t.jobs
// RUN: %backend -O2 -target linux/amd64 -batch %t.jobs -split-large=1 -cache-dir %t.cache
// RUN: test -f %t.a.o.parts
// RUN: for o in $(cat %t.a.o.parts); do %llvm-nm $o; done > %t.syms
// RUN: grep -c ' [VWRDvwrd] type:\*T$' %t.syms | %FileCheck %s --check-prefix=DEFS
// RUN: grep -c ' [VWBDvwbd] main.lv$' %t.syms | %FileCheck %s --check-prefix=DEFS
// The link and run need a linux/amd64 host: the objects are ELF x86-64 and
// the flags are GNU ld's (on macOS: "ld: unknown options: --gc-sections -z").
// RUN: [ "$(uname -sm)" != "Linux x86_64" ] || %clang $(cat %t.a.o.parts) %S/Inputs/split_typelinks_main.c -Wl,--gc-sections -Wl,-z,start-stop-gc -o %t.exe
// RUN: [ "$(uname -sm)" != "Linux x86_64" ] || { %t.exe; test $? -eq 42; }
// DEFS: {{^1$}}
module {
  llvm.mlir.global linkonce_odr constant @"type:*T"(7 : i64) : i64
  llvm.mlir.global internal constant @marmot.tlink.0() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.mlir.global linkonce_odr @main.lv(0 : i64) : i64
  llvm.mlir.global external constant @bits(1 : i8) : i8
  llvm.mlir.global internal constant @marmot.gcvar.0() {addr_space = 0 : i32, section = "marmot_gcvars"} : !llvm.struct<(ptr, i64, ptr)> {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    %1 = llvm.mlir.constant(1 : i64) : i64
    %2 = llvm.mlir.addressof @bits : !llvm.ptr
    %3 = llvm.mlir.undef : !llvm.struct<(ptr, i64, ptr)>
    %4 = llvm.insertvalue %0, %3[0] : !llvm.struct<(ptr, i64, ptr)>
    %5 = llvm.insertvalue %1, %4[1] : !llvm.struct<(ptr, i64, ptr)>
    %6 = llvm.insertvalue %2, %5[2] : !llvm.struct<(ptr, i64, ptr)>
    llvm.return %6 : !llvm.struct<(ptr, i64, ptr)>
  }
  llvm.mlir.global appending @llvm.compiler.used() {addr_space = 0 : i32, section = "llvm.metadata"} : !llvm.array<2 x ptr> {
    %0 = llvm.mlir.addressof @marmot.tlink.0 : !llvm.ptr
    %1 = llvm.mlir.addressof @marmot.gcvar.0 : !llvm.ptr
    %2 = llvm.mlir.undef : !llvm.array<2 x ptr>
    %3 = llvm.insertvalue %0, %2[0] : !llvm.array<2 x ptr>
    %4 = llvm.insertvalue %1, %3[1] : !llvm.array<2 x ptr>
    llvm.return %4 : !llvm.array<2 x ptr>
  }
  llvm.func @main.f0() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g0() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.f1() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g1() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.f2() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g2() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.f3() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g3() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.f4() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g4() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.f5() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.func @main.g5() -> !llvm.ptr attributes {passthrough = ["noinline"]} {
    %0 = llvm.mlir.addressof @main.lv : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
}
