// MARMOT_ITABCACHE=1: go.type_assert to a non-empty interface checks a
// per-site cache of four itab slots inline (atomic acquire load, type word
// compare, itabBad flag) and calls runtime.assertE2ICache or
// assertE2I2Cache only on a miss. Each site gets its own linkonce_odr slot
// array named after its function. Without the switch the lowering is the
// plain runtime call (iface-lower.mlir).
// RUN: env MARMOT_ITABCACHE=1 %marmot-opt --go-target-layout --go-to-llvm %s | %FileCheck %s
// RUN: %marmot-opt --go-target-layout --go-to-llvm %s | %FileCheck %s --check-prefix=OFF
module {
  llvm.mlir.global external constant @"type:any"() : !llvm.array<56 x i8>
  llvm.mlir.global external constant @"type:main.I"() : !llvm.array<56 x i8>

  // CHECK-LABEL: llvm.func @to_iface
  // CHECK: llvm.ptrtoint
  // CHECK: %[[BASE:.*]] = llvm.mlir.addressof @to_iface$itabc1
  // CHECK: %[[SLOT:.*]] = llvm.getelementptr %[[BASE]][%{{.*}}] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
  // CHECK: llvm.load %[[SLOT]] atomic acquire
  // A hit needs both words of the itab key: the type and the interface.
  // CHECK-COUNT-2: llvm.icmp "eq"
  // CHECK: llvm.and
  // CHECK: llvm.call @runtime.assertE2ICache(%{{.*}}, %{{.*}}, %[[SLOT]])
  // CHECK-NOT: @runtime.assertE2I(
  // OFF-LABEL: llvm.func @to_iface
  // OFF-NOT: itabc
  // OFF: llvm.call @runtime.assertE2I(
  llvm.func @to_iface(%e: !llvm.struct<(ptr, ptr)>) -> !llvm.struct<(ptr, ptr)> {
    %i = go.type_assert %e, @"type:any" -> @"type:main.I" to_iface
    llvm.return %i : !llvm.struct<(ptr, ptr)>
  }

  // Two sites in one function get two slot arrays.
  // CHECK-LABEL: llvm.func @to_iface_ok
  // CHECK: llvm.mlir.addressof @to_iface_ok$itabc1
  // CHECK: llvm.call @runtime.assertE2I2Cache(
  // CHECK: llvm.mlir.addressof @to_iface_ok$itabc2
  // CHECK: llvm.call @runtime.assertE2I2Cache(
  // OFF-LABEL: llvm.func @to_iface_ok
  // OFF: llvm.call @runtime.assertE2I2(
  llvm.func @to_iface_ok(%e: !llvm.struct<(ptr, ptr)>, %f: !llvm.struct<(ptr, ptr)>) -> i1 {
    %i, %ok = go.type_assert %e, @"type:any" -> @"type:main.I" to_iface commaok
    %j, %ok2 = go.type_assert %f, @"type:main.I" -> @"type:main.I" from_iface to_iface commaok
    %r = llvm.and %ok, %ok2 : i1
    llvm.return %r : i1
  }

  // CHECK-DAG: llvm.mlir.global linkonce_odr @to_iface$itabc1() {{.*}} : !llvm.array<4 x ptr>
  // CHECK-DAG: llvm.mlir.global linkonce_odr @to_iface_ok$itabc1() {{.*}} : !llvm.array<4 x ptr>
  // CHECK-DAG: llvm.mlir.global linkonce_odr @to_iface_ok$itabc2() {{.*}} : !llvm.array<4 x ptr>
}
