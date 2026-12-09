// go for (.mlir from a .mgo go for statement): codegen marks the function of
// the loop body "marmot-go-for" and the back edge of the go for loop with
// llvm.loop.parallel_accesses, and the parallelizer takes the iterations of
// that loop as independent. A scatter through an index array is parallel
// there, and stays serial in a function without the marks. The claim is on
// the loop: inner loops, loops before it, and a loop of a marked function
// without the annotation (as after the go for loop is unrolled away) get no
// such claim.
//
// Without -par (parallel-for is opt-in) only the claimed go for loops are
// parallelized, and no other loop is looked at. With -par every loop is.
// RUN: %backend -O2 -loops-remarks -emit=llvm -o %t.ll %s 2>&1 | %FileCheck %s --check-prefix=GOFOR
// RUN: %FileCheck %s < %t.ll
// RUN: %backend -O2 -loops-remarks -emit=llvm -o %t1.ll %s 2>&1 | %FileCheck %s --check-prefix=ONLY
// RUN: %backend -O2 -par -loops-remarks -emit=llvm -o %t2.ll %s 2>&1 | %FileCheck %s --check-prefix=REMARK
// RUN: %backend -O2 -par -loops-remarks -emit=llvm -o %t3.ll %s 2>&1 | %FileCheck %s --check-prefix=NOCLAIM
// GOFOR-DAG: loops: scatter_gofor: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// GOFOR-DAG: loops: setup_first: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// GOFOR-DAG: loops: inner_gofor: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// ONLY-NOT: not parallel
// ONLY-NOT: loops: scatter:
// REMARK-DAG: loops: scatter_gofor: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// REMARK-DAG: loops: scatter: {{.*}}(depth 1): not parallel: store address is not affine
// REMARK-DAG: loops: inner_gofor: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// REMARK-DAG: loops: unannotated: {{.*}}(depth 1): not parallel: store address is not affine
// REMARK-DAG: loops: setup_first: {{.*}}(depth 1): not parallel: store address is not affine
// REMARK-DAG: loops: setup_first: {{.*}}(depth 1): parallel (go for), 0 reductions, 0 run time checks
// NOCLAIM-NOT: loops: small_trip: {{.*}}parallel (go for)
// NOCLAIM-NOT: loops: unannotated: {{.*}}: parallel
// NOCLAIM-NOT: loops: inner_gofor: {{.*}}(depth 2): parallel
// CHECK-LABEL: define {{.*}}@scatter_gofor(
// CHECK: call void @rt_parallel_for
// CHECK-LABEL: define {{.*}}@scatter(
// CHECK-NOT: rt_parallel_for
// CHECK: ret void
module {
  llvm.func @scatter_gofor(%a: !llvm.ptr, %idx: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %i, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
  llvm.func @scatter(%a: !llvm.ptr, %idx: !llvm.ptr, %lo: i64, %hi: i64) {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %i, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64)
  ^done:
    llvm.return
  }
  // The claim covers the outermost loop only. Here that loop carries a
  // value from one iteration to the next (%p), which no claim makes
  // parallel, so the parallelizer turns to the inner scatter: that loop is
  // analyzed without the claim and stays serial.
  llvm.func @inner_gofor(%a: !llvm.ptr, %idx: !llvm.ptr, %n: i64, %m: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^oh(%c0, %c0 : i64, i64)
  ^oh(%o: i64, %p: i64):
    %omore = llvm.icmp "slt" %o, %n : i64
    llvm.cond_br %omore, ^ih0, ^done
  ^ih0:
    llvm.br ^ih(%c0 : i64)
  ^ih(%i: i64):
    %more = llvm.icmp "slt" %i, %m : i64
    llvm.cond_br %more, ^body, ^olatch
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %p, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^ih(%i1 : i64)
  ^olatch:
    %o1 = llvm.add %o, %c1 : i64
    %p1 = llvm.mul %p, %o : i64
    llvm.br ^oh(%o1, %p1 : i64, i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
  // A marked function whose loop has no annotation: the state after a
  // transform removed the go for loop. The loop gets no claim.
  llvm.func @unannotated(%a: !llvm.ptr, %idx: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %i, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64)
  ^done:
    llvm.return
  }
  // A loop before the go for loop: only the annotated loop gets the claim.
  llvm.func @setup_first(%a: !llvm.ptr, %b: !llvm.ptr, %idx: !llvm.ptr, %lo: i64, %hi: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c1 = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^s(%lo : i64)
  ^s(%k: i64):
    %smore = llvm.icmp "slt" %k, %hi : i64
    llvm.cond_br %smore, ^sbody, ^start
  ^sbody:
    %kp = llvm.getelementptr inbounds %idx[%k] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %kj = llvm.load %kp : !llvm.ptr -> i64
    %bp = llvm.getelementptr inbounds %b[%kj] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %k, %bp : i64, !llvm.ptr
    %k1 = llvm.add %k, %c1 : i64
    llvm.br ^s(%k1 : i64)
  ^start:
    llvm.br ^h(%lo : i64)
  ^h(%i: i64):
    %more = llvm.icmp "slt" %i, %hi : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %i, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^h(%i1 : i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
  // A go for loop of two iterations around a scatter, with a value carried
  // from one iteration to the next (%p): the claim does not make it
  // parallel. When LLVM unrolls it, the inner scatters become outermost and
  // must stay serial; when it does not, they are inner loops. In neither
  // case does a loop here get the go for claim.
  llvm.func @small_trip(%a: !llvm.ptr, %idx: !llvm.ptr, %m: i64) attributes {passthrough = ["marmot-go-for"]} {
    %c0 = llvm.mlir.constant(0 : i64) : i64
    %c1 = llvm.mlir.constant(1 : i64) : i64
    %c2 = llvm.mlir.constant(2 : i64) : i64
    llvm.br ^oh(%c0, %c1 : i64, i64)
  ^oh(%o: i64, %p: i64):
    %omore = llvm.icmp "slt" %o, %c2 : i64
    llvm.cond_br %omore, ^ih0, ^done
  ^ih0:
    llvm.br ^ih(%c0 : i64)
  ^ih(%i: i64):
    %more = llvm.icmp "slt" %i, %m : i64
    llvm.cond_br %more, ^body, ^olatch
  ^body:
    %ip = llvm.getelementptr inbounds %idx[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %j = llvm.load %ip : !llvm.ptr -> i64
    %ap = llvm.getelementptr inbounds %a[%j] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %p, %ap : i64, !llvm.ptr
    %i1 = llvm.add %i, %c1 : i64
    llvm.br ^ih(%i1 : i64)
  ^olatch:
    %o1 = llvm.add %o, %c1 : i64
    %p1 = llvm.mul %p, %m : i64
    llvm.br ^oh(%o1, %p1 : i64, i64) {loop_annotation = #llvm.loop_annotation<parallelAccesses = #llvm.access_group<id = distinct[0]<>>>}
  ^done:
    llvm.return
  }
}
