// The default CPU is a fixed baseline on every host, as gc's GOAMD64=v1 and
// GOARM64=v8.0: the output does not depend on the build machine, so a
// binary built on a newer CPU runs on an older one. A native linux/arm64
// build used the host CPU and all its features (an arm64 build on a
// Neoverse host stopped with SIGILL on a Raspberry Pi), and a darwin/arm64
// build on an M3 targeted apple-m3. Only -mcpu=native reads the host.
// RUN: %backend -emit=llvm -o - %s | %FileCheck %s
// CHECK: "target-cpu"="{{x86-64|generic|apple-m1}}"
// CHECK-NOT: "target-features"
// RUN: %backend -target linux/arm64 -emit=llvm -o - %s | %FileCheck %s --check-prefix=ARM64
// ARM64: "target-cpu"="generic"
// ARM64-NOT: "target-features"
// RUN: %backend -target darwin/arm64 -emit=llvm -o - %s | %FileCheck %s --check-prefix=DARWIN
// DARWIN: "target-cpu"="apple-m1"
// DARWIN-NOT: "target-features"
// GOARM64=v8.2,crypto reaches the backend as -mattr (internal/driver).
// RUN: %backend -target linux/arm64 -mattr=+v8.2a,+aes,+sha2 -emit=llvm -o - %s | %FileCheck %s --check-prefix=ATTR
// ATTR: "target-cpu"="generic"{{.*}}"target-features"="+v8.2a,+aes,+sha2"
module {
  llvm.func @f(%a: i64) -> i64 {
    llvm.return %a : i64
  }
}
