// LLVM stack maps on ELF (x86-64 and aarch64), after the link: the input is llvm-stackmaps.mlir.
// .debug_marmot_smap2 is not loaded and survives the link. marmot-pcln reads
// the maps from the linked binary, and strip removes the section. The link
// uses ld.lld, so on a host without it (macOS with Apple ld only) the test
// is skipped.
// RUN: rm -rf %t && mkdir -p %t/on
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=x86_64-unknown-linux-gnu -o %t/on/l.o %S/llvm-stackmaps.mlir
// RUN: %clang --ld-path=%ld.lld --target=x86_64-unknown-linux-gnu -nostdlib -static -no-pie -Wl,--unresolved-symbols=ignore-all -Wl,-e,f %t/on/l.o -o %t/on/l.exe
// RUN: %pcln -table-version=3 -o %t/on/l.pcln %t/on/l.exe
// RUN: python3 %S/Inputs/smaps_table.py %t/on/l.pcln | %FileCheck %s --check-prefix=LINKED
// RUN: %llvm-objcopy --strip-all %t/on/l.exe %t/on/l.strip
// RUN: %llvm-readobj --sections %t/on/l.strip | %FileCheck %s --check-prefix=OFFSEC
// RUN: %llvm-objcopy --strip-debug %t/on/l.exe %t/on/l.strip2
// RUN: %llvm-readobj --sections %t/on/l.strip2 | %FileCheck %s --check-prefix=OFFSEC
// RUN: mkdir -p %t/a64
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=aarch64-unknown-linux-gnu -o %t/a64/l.o %S/llvm-stackmaps.mlir
// RUN: %clang --ld-path=%ld.lld --target=aarch64-unknown-linux-gnu -nostdlib -static -Wl,--unresolved-symbols=ignore-all -Wl,-e,f %t/a64/l.o -o %t/a64/l.exe
// RUN: %pcln -table-version=3 -o %t/a64/l.pcln %t/a64/l.exe
// RUN: python3 %S/Inputs/smaps_table.py %t/a64/l.pcln | %FileCheck %s --check-prefix=LINKED
// LINKED: table version 6
// LINKED: f maps {{[1-9][0-9]*}} sites {{[1-9][0-9]*}} cand 0
// LINKED: h maps {{[1-9][0-9]*}} sites {{[1-9][0-9]*}} cand 1
// LINKED-NOT: {{^}}n maps
// OFFSEC-NOT: marmot_smap
