// LLVM stack maps (MARMOT_STACKMAPS_LLVM=1) on arm64 at -O2, for the input
// of llvm-stackmaps.mlir. AArch64 addresses most frame objects from sp; the
// pass places them below the frame pointer by the slot fp is saved in. On
// Linux the frame record is at the bottom of the callee-saved area, so the
// four spill slots of @f are words 0-3. On Apple platforms it is at the top:
// x19-x28 fill words 0-9 below fp, which the maps keep, and the spill slots
// are words 10-13. The last call of @h lists @h's buffer as a candidate.
// Each site must be the return address of a call.
// RUN: rm -rf %t && mkdir -p %t/l %t/d
// RUN: printf '%S/llvm-stackmaps.mlir %t/l/f.o\n' > %t/l/jobs && printf '%S/llvm-stackmaps.mlir %t/d/f.o\n' > %t/d/jobs
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=aarch64-unknown-linux-gnu -batch %t/l/jobs -pcln-frags -cache-dir %t/l/cache -marmot-smaps-debug=%t/l/dbg
// RUN: %FileCheck %s --check-prefix=LINUX < %t/l/dbg
// RUN: %FileCheck %s --check-prefix=FRAG < %t/l/f.o.pcln
// RUN: %FileCheck %s --check-prefix=LFRAG < %t/l/f.o.pcln
// RUN: %llvm-objdump -d --no-show-raw-insn --show-all-symbols %t/l/f.o > %t/l/dis
// RUN: python3 %S/Inputs/smaps_sites.py %t/l/f.o.pcln %t/l/dis | %FileCheck %s --check-prefix=SITES
// RUN: env MARMOT_STACKMAPS_LLVM=1 %backend -O2 --target=arm64-apple-macosx14.0 -batch %t/d/jobs -pcln-frags -cache-dir %t/d/cache -marmot-smaps-debug=%t/d/dbg
// RUN: %FileCheck %s --check-prefix=APPLE < %t/d/dbg
// RUN: %FileCheck %s --check-prefix=FRAG < %t/d/f.o.pcln
// RUN: %FileCheck %s --check-prefix=AFRAG < %t/d/f.o.pcln
// RUN: %llvm-objdump -d --no-show-raw-insn --show-all-symbols %t/d/f.o > %t/d/dis
// RUN: python3 %S/Inputs/smaps_sites.py %t/d/f.o.pcln %t/d/dis | %FileCheck %s --check-prefix=SITES
// LINUX: SMAPS f site BL dead 0 1 2 3{{ *$}}
// LINUX: SMAPS f site BL dead 1 2 3{{ *$}}
// APPLE: SMAPS f site BL dead 10 11 12 13{{ *$}}
// APPLE: SMAPS f site BL dead 11 12 13{{ *$}}
// LINUX: SMAPS h site BL {{.*}} cand {{[0-9]+}}
// APPLE: SMAPS h site BL {{.*}} cand {{[0-9]+}}
// The map of the first calls of @f: Linux leaves out words 0-3; Apple keeps
// words 0-9 (bits ff 03) and leaves out 10-13.
// LFRAG: M	4	00{{$}}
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
