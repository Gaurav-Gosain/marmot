// Equal resolved rows at offsets 2 and 4 belong to different inline nodes.
// The second call has no call line. Its parent row at 4 supplies b.go:8.
// Sorting the two rows at PC 6 puts b.go:8 before a.go:12. Only transitions
// count toward the file order. Both tables must match the explicit control.
// UNSUPPORTED: arm64
// RUN: printf '.globl _start\n.type _start,@function\n_start:\n.fill 32,1,0x90\n.size _start, .-_start\n' | %clang --target=x86_64-unknown-linux-gnu -nostdlib -static -x assembler - -o %t.exe
// RUN: printf 'P\ta.go\nP\tb.go\nF\t32\t_start\nR\t0\t1\t0\nR\t2\t8\t1\n' > %t.head
// RUN: cp %t.head %t.ref && printf 'R\t6\t12\t0\nN\t0\t0\t1\tfirst\nG\t2\t4\nN\t0\t1\t8\tsecond\nG\t6\t8\n' >> %t.ref
// RUN: cp %t.head %t.rows && printf 'R\t4\t8\t1\nR\t6\t12\t0\nR\t6\t8\t1\nN\t0\t0\t1\tfirst\nG\t2\t4\nN\t0\t1\t0\tsecond\nG\t6\t8\n' >> %t.rows
// RUN: echo %t.ref > %t.a && echo %t.rows > %t.b
// RUN: %pcln -frags %t.a -binary %t.exe -table-version=3 -o %t.3a && %pcln -frags %t.b -binary %t.exe -table-version=3 -o %t.3b
// RUN: python3 %S/Inputs/pcln_decode.py %t.3b --inline 0 | %FileCheck %s
// CHECK: first b.go:8 <- _start a.go:1
// CHECK-NEXT: second a.go:12 <- _start b.go:8
// RUN: cmp %t.3a %t.3b
// RUN: %pcln -frags %t.a -binary %t.exe -table-version=2 -o %t.2a && %pcln -frags %t.b -binary %t.exe -table-version=2 -o %t.2b
// RUN: cmp %t.2a %t.2b
