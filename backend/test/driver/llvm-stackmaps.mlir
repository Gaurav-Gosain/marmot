// LLVM stack maps (MARMOT_STACKMAPS_LLVM=1), x86-64 at -O2. @f keeps 14
// pointers over the first call to @gc, more than the callee-saved registers
// hold, so some live in spill slots; all are dead at the second call to @gc,
// whose map leaves those slots out. @h has a 512-byte buffer that its first
// call to @gc runs before: nothing has touched it, so that call's map leaves
// it out. Each site must be the return address of a call (smaps_sites.py
// reads the disassembly). @n has no call and gets no site. Without the switch
// the object has no .debug_marmot_smaps section and the fragment no S lines.
// On ELF the section is not loaded and survives the link: marmot-pcln reads
// the maps from the linked binary (the DWARF path), and strip removes them.
// The locations give the functions DWARF subprograms, which the fragment needs.
// RUN: rm -rf %t && mkdir -p %t/on %t/off
// RUN: printf '%s %t/on/f.o\n' > %t/on/jobs && printf '%s %t/off/f.o\n' > %t/off/jobs
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=x86_64-unknown-linux-gnu -batch %t/on/jobs -pcln-frags -cache-dir %t/on/cache
// RUN: %FileCheck %s < %t/on/f.o.pcln
// RUN: %llvm-objdump -d --no-show-raw-insn %t/on/f.o > %t/on/dis
// RUN: python3 %S/Inputs/smaps_sites.py %t/on/f.o.pcln %t/on/dis | %FileCheck %s --check-prefix=SITES
// RUN: %llvm-readobj --sections %t/on/f.o | %FileCheck %s --check-prefix=SEC
// RUN: %backend -O2 --target=x86_64-unknown-linux-gnu -batch %t/off/jobs -pcln-frags -cache-dir %t/off/cache
// RUN: %FileCheck %s --check-prefix=OFF < %t/off/f.o.pcln
// RUN: %llvm-readobj --sections %t/off/f.o | %FileCheck %s --check-prefix=OFFSEC
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=x86_64-unknown-linux-gnu -o %t/on/l.o %s
// RUN: %clang --target=x86_64-unknown-linux-gnu -nostdlib -static -no-pie -Wl,--unresolved-symbols=ignore-all -Wl,-e,f %t/on/l.o -o %t/on/l.exe
// RUN: %pcln -table-version=3 -o %t/on/l.pcln %t/on/l.exe
// RUN: python3 %S/Inputs/smaps_table.py %t/on/l.pcln | %FileCheck %s --check-prefix=LINKED
// RUN: %llvm-objcopy --strip-all %t/on/l.exe %t/on/l.strip
// RUN: %llvm-readobj --sections %t/on/l.strip | %FileCheck %s --check-prefix=OFFSEC
// RUN: %llvm-objcopy --strip-debug %t/on/l.exe %t/on/l.strip2
// RUN: %llvm-readobj --sections %t/on/l.strip2 | %FileCheck %s --check-prefix=OFFSEC
// CHECK: F	{{[0-9]+}}	f
// CHECK: M	{{[0-9]+}}	{{[0-9a-f]+}}
// CHECK: S	{{[0-9]+}}	0
// CHECK: F	{{[0-9]+}}	h
// CHECK: M	{{[0-9]+}}	{{[0-9a-f]+}}
// CHECK: S	{{[0-9]+}}	0
// CHECK: F	{{[0-9]+}}	n
// CHECK-NOT: {{^}}S	
// SITES: f sites {{[0-9]+}} ok
// SITES-NEXT: h sites {{[0-9]+}} ok
// SITES-NOT: not after a call
// SEC: Name: .debug_marmot_smaps
// SEC-NEXT: Type: SHT_PROGBITS
// SEC-NEXT: Flags [ (0x0)
// LINKED: table version 4
// LINKED: f maps {{[1-9][0-9]*}} sites {{[1-9][0-9]*}}
// LINKED: h maps {{[1-9][0-9]*}} sites {{[1-9][0-9]*}}
// LINKED-NOT: {{^}}n maps
// OFF-NOT: {{^}}S	
// OFFSEC-NOT: marmot_smaps
module {
  llvm.func @mk() -> !llvm.ptr
  llvm.func @use(!llvm.ptr)
  llvm.func @gc()
  llvm.func @f() attributes {passthrough = [["frame-pointer", "all"]]} {
    %p0 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":13:2)
    %p1 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":14:2)
    %p2 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":15:2)
    %p3 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":16:2)
    %p4 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":17:2)
    %p5 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":18:2)
    %p6 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":19:2)
    %p7 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":20:2)
    %p8 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":21:2)
    %p9 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":22:2)
    %p10 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":23:2)
    %p11 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":24:2)
    %p12 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":25:2)
    %p13 = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":26:2)
    llvm.call @gc() : () -> () loc("/src/p/main.go":27:2)
    llvm.call @use(%p0) : (!llvm.ptr) -> () loc("/src/p/main.go":28:2)
    llvm.call @use(%p1) : (!llvm.ptr) -> () loc("/src/p/main.go":29:2)
    llvm.call @use(%p2) : (!llvm.ptr) -> () loc("/src/p/main.go":30:2)
    llvm.call @use(%p3) : (!llvm.ptr) -> () loc("/src/p/main.go":31:2)
    llvm.call @use(%p4) : (!llvm.ptr) -> () loc("/src/p/main.go":32:2)
    llvm.call @use(%p5) : (!llvm.ptr) -> () loc("/src/p/main.go":33:2)
    llvm.call @use(%p6) : (!llvm.ptr) -> () loc("/src/p/main.go":34:2)
    llvm.call @use(%p7) : (!llvm.ptr) -> () loc("/src/p/main.go":35:2)
    llvm.call @use(%p8) : (!llvm.ptr) -> () loc("/src/p/main.go":36:2)
    llvm.call @use(%p9) : (!llvm.ptr) -> () loc("/src/p/main.go":37:2)
    llvm.call @use(%p10) : (!llvm.ptr) -> () loc("/src/p/main.go":38:2)
    llvm.call @use(%p11) : (!llvm.ptr) -> () loc("/src/p/main.go":39:2)
    llvm.call @use(%p12) : (!llvm.ptr) -> () loc("/src/p/main.go":40:2)
    llvm.call @use(%p13) : (!llvm.ptr) -> () loc("/src/p/main.go":41:2)
    llvm.call @gc() : () -> () loc("/src/p/main.go":42:2)
    llvm.return
  } loc("/src/p/main.go":10:6)
  llvm.func @h() attributes {passthrough = [["frame-pointer", "all"]]} {
    %one = llvm.mlir.constant(1 : i64) : i64
    %buf = llvm.alloca %one x !llvm.array<64 x i64> : (i64) -> !llvm.ptr
    llvm.call @gc() : () -> () loc("/src/p/main.go":43:2)
    %p = llvm.call @mk() : () -> !llvm.ptr loc("/src/p/main.go":44:2)
    llvm.store %p, %buf : !llvm.ptr, !llvm.ptr loc("/src/p/main.go":47:2)
    llvm.call @use(%buf) : (!llvm.ptr) -> () loc("/src/p/main.go":45:2)
    llvm.call @gc() : () -> () loc("/src/p/main.go":46:2)
    llvm.return
  } loc("/src/p/main.go":11:6)
  llvm.func @n(%a: i64) -> i64 attributes {passthrough = [["frame-pointer", "all"]]} {
    %r = llvm.add %a, %a : i64
    llvm.return %r : i64
  } loc("/src/p/main.go":12:6)
} loc("/src/p/main.go":1:1)
