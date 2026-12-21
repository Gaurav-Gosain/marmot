// LLVM stack maps (MARMOT_STACKMAPS_LLVM=1) on arm64 at -O2, for the input
// of llvm-stackmaps.mlir. AArch64 addresses most frame objects from sp; the
// pass places them below the frame pointer by the slot fp is saved in. On
// Apple platforms the frame record is at the top of the callee-saved area:
// x19-x28 fill words 0-9 below fp, which the maps keep, and the spill slots
// of @f are words 10-13. Each site must be the return address of a call.
// Linux arm64 gets no maps until a conform run with poison covers it (there
// the frame record is at the bottom, and the spill slots are words 0-3).
// RUN: rm -rf %t && mkdir -p %t/l %t/d
// RUN: printf '%S/llvm-stackmaps.mlir %t/l/f.o\n' > %t/l/jobs && printf '%S/llvm-stackmaps.mlir %t/d/f.o\n' > %t/d/jobs
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=aarch64-unknown-linux-gnu -batch %t/l/jobs -pcln-frags -cache-dir %t/l/cache
// RUN: %FileCheck %s --check-prefix=LINUX < %t/l/f.o.pcln
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=arm64-apple-macosx14.0 -batch %t/d/jobs -pcln-frags -cache-dir %t/d/cache -marmot-smaps-debug=%t/d/dbg
// RUN: %FileCheck %s --check-prefix=APPLE < %t/d/dbg
// RUN: %FileCheck %s --check-prefix=FRAG < %t/d/f.o.pcln
// RUN: %FileCheck %s --check-prefix=AFRAG < %t/d/f.o.pcln
// RUN: %llvm-objdump -d --no-show-raw-insn --show-all-symbols %t/d/f.o > %t/d/dis
// RUN: python3 %S/Inputs/smaps_sites.py %t/d/f.o.pcln %t/d/dis | %FileCheck %s --check-prefix=SITES
// LINUX-NOT: {{^}}M	
// LINUX: F	{{[0-9]+}}	n
// LINUX-NOT: {{^}}M	
// APPLE: SMAPS f site BL dead 10 11 12 13{{ *$}}
// APPLE: SMAPS f site BL dead 11 12 13{{ *$}}
// The map of the first calls of @f keeps words 0-9 (bits ff 03) and leaves
// out 10-13.
// AFRAG: M	14	ff03{{$}}
// FRAG: F	{{[0-9]+}}	f
// FRAG: M	{{[0-9]+}}	{{[0-9a-f]+}}
// FRAG: S	{{[0-9]+}}	0
// FRAG: F	{{[0-9]+}}	h
// FRAG: M	{{[0-9]+}}	{{[0-9a-f]+}}
// FRAG: S	{{[0-9]+}}	0
// FRAG: F	{{[0-9]+}}	n
// FRAG-NOT: {{^}}S	
// SITES: f sites {{[0-9]+}} ok
// SITES-NEXT: h sites {{[0-9]+}} ok
// SITES-NOT: not after a call
