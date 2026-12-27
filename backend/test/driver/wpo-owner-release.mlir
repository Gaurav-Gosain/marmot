// All three packages take the address of the same generic instance.
// Method values keep their receivers. A type switch distinguishes the
// instantiations of a generic type across the package boundary.
// RUN: cd %S/Inputs/oneowner && MARMOT_ONE_OWNER=0 %marmot build -release -o %t.off . && %t.off
// RUN: cd %S/Inputs/oneowner && MARMOT_ONE_OWNER=1 %marmot build -release -o %t.on . && %t.on
