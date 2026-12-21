// -wpo import of a body that uses a type descriptor named by a type link
// entry (marmot_tlinks): the importing module gets an entry for its copy,
// as every module that defines a copy has one in dev builds. Without it,
// when the linker kept the imported copy, the entry (SHF_LINK_ORDER on its
// own module's copy) went with the discarded one under --gc-sections, and
// reflect built a second descriptor of the type (protobuf-go -release on
// Linux, "types from different scopes"). b.o comes first on the link line,
// so its copy is the one kept.
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-import-tlinks-b.mlir %t.b.o\n' > %t.jobs
// RUN: %backend -O2 -target linux/amd64 -batch %t.jobs -wpo -time 2> %t.time
// RUN: %FileCheck %s --check-prefix=STATS < %t.time
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=B
// The link and run need a linux/amd64 host: the objects are ELF x86-64 and
// the flags are GNU ld's (on macOS: "ld: unknown options: --gc-sections -z").
// RUN: [ "$(uname -sm)" != "Linux x86_64" ] || %clang %t.b.o %t.a.o %S/Inputs/wpo_import_tlinks_main.c -Wl,--gc-sections -Wl,-z,start-stop-gc -o %t.exe
// RUN: [ "$(uname -sm)" != "Linux x86_64" ] || { %t.exe; test $? -eq 42; }
// STATS: {{[1-9][0-9]*}} imported
// B: marmot.tlink.import
module {
  llvm.mlir.global linkonce_odr constant @"type:*T"(7 : i64) : i64
  llvm.mlir.global internal constant @marmot.tlink.0() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
  llvm.mlir.global appending @llvm.compiler.used() {addr_space = 0 : i32, section = "llvm.metadata"} : !llvm.array<1 x ptr> {
    %0 = llvm.mlir.addressof @marmot.tlink.0 : !llvm.ptr
    %1 = llvm.mlir.undef : !llvm.array<1 x ptr>
    %2 = llvm.insertvalue %0, %1[0] : !llvm.array<1 x ptr>
    llvm.return %2 : !llvm.array<1 x ptr>
  }
  llvm.func @"a.Get"() -> !llvm.ptr {
    %0 = llvm.mlir.addressof @"type:*T" : !llvm.ptr
    llvm.return %0 : !llvm.ptr
  }
}
