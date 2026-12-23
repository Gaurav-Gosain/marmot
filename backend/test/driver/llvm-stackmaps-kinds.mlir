// How the LLVM stack map pass classifies each kind of frame access, over
// hand-written MIR (Inputs/smaps_kinds_x86.mir): the kinds code generation
// produced in tests/run/gc at -O s, -O z and -release, and two it did not
// (inline asm with a store-only memory operand on a slot, and an instruction
// with no memory operand). An access the pass
// cannot classify for sure is a use, never a def only: the slot stays live
// across the call before it, so that call's "dead" list is empty. A folded
// read-modify-write (ADD64mi32 on a spill slot) carries one store-only
// memory operand; taken as a def, it left the slot out of the maps.
// RUN: %marmot-smaps-mir -marmot-smaps-debug=- %S/Inputs/smaps_kinds_x86.mir 2>&1 | %FileCheck %s
// CHECK: SMAPS def_dead def S0 MOV64mr
// CHECK-NEXT: SMAPS def_dead use-load S0 MOV64rm
// CHECK-NEXT: SMAPS def_dead site CALL64pcrel32 dead {{[0-9]+$}}
// CHECK-NEXT: SMAPS def_dead site CALL64pcrel32 dead{{$}}
// CHECK-NEXT: SMAPS def_dead site CALL64pcrel32 dead {{[0-9]+$}}
// CHECK: SMAPS rmw def S0 MOV64mi32
// CHECK-NEXT: SMAPS rmw use-rmw S0 ADD64mi32
// CHECK-NEXT: SMAPS rmw use-load S0 MOV64rm
// CHECK-NEXT: SMAPS rmw site CALL64pcrel32 dead{{$}}
// CHECK-NEXT: SMAPS rmw site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS partial def S0 MOV64mr
// CHECK-NEXT: SMAPS partial use-partial S0 MOV32mr
// CHECK-NEXT: SMAPS partial use-load S0 MOV64rm
// CHECK-NEXT: SMAPS partial site CALL64pcrel32 dead{{$}}
// CHECK-NEXT: SMAPS partial site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS opaque def S0 MOV64mr
// CHECK-NEXT: SMAPS opaque use-opaque S0 INLINEASM
// CHECK-NEXT: SMAPS opaque site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS asm def S0 MOV64mr
// CHECK-NEXT: SMAPS asm use-asm all INLINEASM
// CHECK-NEXT: SMAPS asm site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS nommo def S0 MOV64mr
// CHECK-NEXT: SMAPS nommo use-nommo all MOV64mr
// CHECK-NEXT: SMAPS nommo site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS unplaced def S0 MOV64mr
// CHECK-NEXT: SMAPS unplaced use-unplaced all MOV64mr
// CHECK-NEXT: SMAPS unplaced site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS unknown def S0 MOV64mr
// CHECK-NEXT: SMAPS unknown use-unknown all MOV64mr
// CHECK-NEXT: SMAPS unknown site CALL64pcrel32 dead{{$}}
// Objects: dead at a call until something touches them.
// CHECK: SMAPS objects touch O0 MOV64mr
// CHECK-NEXT: SMAPS objects site CALL64pcrel32 dead {{[0-9]+ [0-9]+$}}
// CHECK-NEXT: SMAPS objects site CALL64pcrel32 dead{{$}}
// CHECK: SMAPS objaddr touch-addr all LEA64r
// CHECK-NEXT: SMAPS objaddr site CALL64pcrel32 dead {{[0-9]+ [0-9]+$}}
// CHECK-NEXT: SMAPS objaddr site CALL64pcrel32 dead{{$}}
// Pad words: a frame word no object covers is dead at every site, except in
// the outgoing argument area or in a function with inline asm.
// CHECK: SMAPS pad site CALL64pcrel32 dead{{$}}
// CHECK-NEXT: SMAPS pad pad 3{{$}}
// CHECK: SMAPS padargs site CALL64pcrel32 dead{{$}}
// CHECK-NOT: SMAPS padargs pad
// CHECK: SMAPS padasm site CALL64pcrel32 dead{{$}}
// CHECK-NOT: SMAPS padasm pad
// A function with no slot and no object still gets a map at each call, so
// its frame is described: its pad word is dead, its save slot stays live.
// CHECK: SMAPS noslots site CALL64pcrel32 dead{{$}}
// CHECK-NEXT: SMAPS noslots pad 1{{$}}
