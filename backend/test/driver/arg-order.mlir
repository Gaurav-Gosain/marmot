// No call in the backend has two or more arguments that build IR: C++
// leaves their order to the compiler, so a GCC-built and a clang-built
// backend emit instructions in another order (backend/test/go/bool-pack.mlir
// failed in the dist build). Inputs/arg_order.py lists such calls.
// RUN: python3 %S/Inputs/arg_order.py %S/../../lib %S/../../tools %S/../../tier0 | %FileCheck %s
// CHECK-NOT: arguments that build IR
// CHECK: arg-order: 0 calls
module {
}
