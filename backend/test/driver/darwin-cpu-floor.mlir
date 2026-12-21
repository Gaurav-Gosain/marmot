// A darwin arm64 build never targets less than apple-m1: the darwin arm64
// runtime is compiled for apple-m1, and rt_sha256_block uses the SHA2
// instructions without a target("sha2") of its own. Host detection gives
// "generic" on a macOS virtual machine (CI runners), and the build stopped
// with "Cannot select: intrinsic %llvm.aarch64.crypto.sha256h". Linux arm64
// keeps generic (its runtime marks sha2 on those functions).
// RUN: %backend -target arm64-apple-macosx14.0 -mcpu=generic -emit=asm -o - %s | %FileCheck %s
// RUN: %backend -target arm64-apple-macosx14.0 -mcpu=generic -emit=llvm -o - %s | %FileCheck %s --check-prefix=LL
// Without -mcpu the host CPU is kept when it is above the floor: an Apple
// M3 host gives apple-m3, a Linux host or a VM gives the floor.
// RUN: %backend -target arm64-apple-macosx14.0 -emit=llvm -o - %s | %FileCheck %s --check-prefix=HOST
// RUN: %backend -target aarch64-unknown-linux-gnu -mcpu=generic -emit=llvm -o - %s | %FileCheck %s --check-prefix=LINUX
// CHECK: sha256h
// LL: "target-cpu"="apple-m1"
// LINUX: "target-cpu"="generic"
// HOST: "target-cpu"="apple-m{{[1-9][0-9]*}}"
module {
  llvm.func @block(%a: vector<4xi32>, %b: vector<4xi32>, %k: vector<4xi32>) -> vector<4xi32> {
    %r = llvm.call_intrinsic "llvm.aarch64.crypto.sha256h"(%a, %b, %k) : (vector<4xi32>, vector<4xi32>, vector<4xi32>) -> vector<4xi32>
    llvm.return %r : vector<4xi32>
  }
}
