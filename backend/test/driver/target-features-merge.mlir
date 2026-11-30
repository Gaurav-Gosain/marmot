// A runtime function compiled with its own target feature keeps it on a
// target whose CPU lacks it: generic arm64 and target("sha2"). The
// dispatcher inlines into the Go function, the +sha2 function stays a call,
// and instruction selection selects its intrinsic. Before, every function got
// the machine's features only, so the sha2 function lost +sha2 and the
// backend stopped with "Cannot select: intrinsic %llvm.aarch64.crypto.sha256h".
// RUN: %clang --target=aarch64-linux-gnu -O2 -c -emit-llvm %S/Inputs/rt-sha2.ll -o %t.rt.bc
// RUN: %backend -target linux/arm64 -rt-bitcode %t.rt.bc -emit=asm -o - %s | %FileCheck %s
// RUN: %backend -target linux/arm64 -rt-bitcode %t.rt.bc -emit=llvm -o - %s | %FileCheck %s --check-prefix=IR
// CHECK: sha256h
// The marker of RuntimeBitcode.cpp never reaches the output, and the Go
// function and the inlined runtime code keep the machine's features only
// (generic arm64: none), so +sha2 code stays in the sha2 function.
// RUN: %backend -target linux/arm64 -rt-bitcode %t.rt.bc -emit=llvm -o - %s | %FileCheck %s --check-prefix=NOMARK
// NOMARK-NOT: marmot-own-features
// IR: define {{.*}}@use({{.*}} #[[U:[0-9]+]]
// IR-NOT: call {{.*}}@rt_sha(
// IR-NOT: call {{.*}}@rt_add(
// IR: call {{.*}}@sha_arm
// IR: define internal {{.*}}@sha_arm({{.*}} #[[A:[0-9]+]]
// IR-DAG: attributes #[[U]] = {{{.*}}"target-cpu"="generic" }
// IR-DAG: attributes #[[A]] = {{{.*}}"target-features"="{{.*}}+sha2
module {
  llvm.func @rt_sha(vector<4xi32>, i1) -> vector<4xi32>
  llvm.func @rt_add(i64, i64) -> i64
  llvm.func @use(%a: vector<4xi32>, %has: i1, %n: !llvm.ptr) -> vector<4xi32> {
    %0 = llvm.call @rt_sha(%a, %has) : (vector<4xi32>, i1) -> vector<4xi32>
    %1 = llvm.load %n : !llvm.ptr -> i64
    %2 = llvm.call @rt_add(%1, %1) : (i64, i64) -> i64
    llvm.store %2, %n : i64, !llvm.ptr
    llvm.return %0 : vector<4xi32>
  }
}
