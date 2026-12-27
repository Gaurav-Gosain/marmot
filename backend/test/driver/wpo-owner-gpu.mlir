// The GPU compiler needs the helper's body in the kernel module even
// when a different module owns it on the host. Cache CPU objects first.
// REQUIRES: nvptx
// RUN: rm -rf %t.cache
// RUN: printf '%s %t.a.o\n%S/Inputs/wpo-owner-gpu.mlir %t.b.o\n' > %t.ab
// RUN: printf '%S/Inputs/wpo-owner-gpu.mlir %t.b.o\n%s %t.a.o\n' > %t.ba
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.ab -cache-dir %t.cache
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=CPU
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -gpu=sm_86 -gpu-strict -batch %t.ab -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=MISS
// RUN: grep -a -q 'entry kernel_kernel' %t.b.o
// RUN: env MARMOT_ONE_OWNER=0 %backend -O2 -wpo -gpu=sm_86 -gpu-strict -batch %t.ab -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -gpu=sm_86 -gpu-strict -batch %t.ba
// RUN: grep -a -q 'entry kernel_kernel' %t.b.o
// RUN: env MARMOT_ONE_OWNER=1 %backend -O2 -wpo -batch %t.ab -cache-dir %t.cache -time 2>&1 | %FileCheck %s --check-prefix=HIT
// RUN: %llvm-nm %t.b.o | %FileCheck %s --check-prefix=CPU
// CPU: U {{_?}}helper
// MISS: compiled 2 of 2 objects
// HIT: compiled 0 of 2 objects
module {
  llvm.func linkonce_odr @helper(%n: i32) -> i32 attributes {passthrough = ["noinline"]} {
    %one = llvm.mlir.constant(1 : i32) : i32
    %v = llvm.add %n, %one : i32
    llvm.return %v : i32
  }
  llvm.func @"kernel$fv"(!llvm.ptr)
  llvm.func @main() -> i32 {
    %one = llvm.mlir.constant(1 : i32) : i32
    %out = llvm.alloca %one x i32 : (i32) -> !llvm.ptr
    llvm.call @"kernel$fv"(%out) : (!llvm.ptr) -> ()
    %n = llvm.load %out : !llvm.ptr -> i32
    %v = llvm.call @helper(%n) : (i32) -> i32
    llvm.return %v : i32
  }
}
