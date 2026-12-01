// methods: 2ee0caf1b7333ba9
module {
  llvm.func @runtime.deferreturn(!llvm.ptr) attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.getg() -> !llvm.ptr attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.newobject(!llvm.ptr) -> !llvm.ptr attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.panicnil() attributes {passthrough = ["noreturn", ["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.printint(i64) attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.printlock() attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.printnl() attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.func @runtime.printunlock() attributes {passthrough = [["frame-pointer", "non-leaf"]]}
  llvm.mlir.global external @main.init$guard() {addr_space = 0 : i32} : i8 {
    %0 = llvm.mlir.zero : i8
    llvm.return %0 : i8
  }
  llvm.mlir.global external @main.sink() {addr_space = 0 : i32} : i64 {
    %0 = llvm.mlir.zero : i64
    llvm.return %0 : i64
  }
  llvm.func @main.a() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.mlir.addressof @main.sink : !llvm.ptr
    %v2 = llvm.load %v1 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v3 = llvm.mlir.constant(1 : i64) : i64
    %v4 = llvm.add %v2, %v3 : i64
    %v5 = llvm.mlir.addressof @main.sink : !llvm.ptr
    llvm.store %v4, %v5 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    llvm.return
  }
  llvm.func @main.b(%a0: i64) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.mlir.addressof @main.sink : !llvm.ptr
    %v2 = llvm.load %v1 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v3 = llvm.add %v2, %a0 : i64
    %v4 = llvm.mlir.addressof @main.sink : !llvm.ptr
    llvm.store %v3, %v4 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    llvm.return
  }
  llvm.func @main.c(%a0: !llvm.struct<(ptr, i64)>) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.extractvalue %a0[1] : !llvm.struct<(ptr, i64)>
    %v2 = llvm.mlir.addressof @main.sink : !llvm.ptr
    %v3 = llvm.load %v2 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v4 = llvm.add %v3, %v1 : i64
    %v5 = llvm.mlir.addressof @main.sink : !llvm.ptr
    llvm.store %v4, %v5 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    llvm.return
  }
  llvm.func internal @main.chain$opendefer1(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(8 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-9 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.mlir.constant(0 : i8) : i8
    %v13 = llvm.icmp "ne" %v11, %v12 : i8
    llvm.cond_br %v13, ^x3, ^x4
  ^x3:
    %v14 = llvm.mlir.zero : !llvm.ptr
    %v15 = llvm.mlir.constant(0 : i8) : i8
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v18 = llvm.insertvalue %v14, %v17[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v19 = llvm.insertvalue %ctx, %v18[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v20 = llvm.insertvalue %v2, %v19[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v21 = llvm.insertvalue %v15, %v20[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v22 = llvm.insertvalue %v16, %v21[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v23 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v24 = llvm.getelementptr inbounds %v23[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v25 = llvm.load %v24 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v26 = llvm.insertvalue %v25, %v22[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v26, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v27 = llvm.getelementptr inbounds %v2[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    %v28 = llvm.load %v27 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
    %v29 = llvm.mlir.addressof @main.c : !llvm.ptr
    llvm.call @main.c(%v28) : (!llvm.struct<(ptr, i64)>) -> ()
    llvm.return
  ^x2:
    %v30 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v31 = llvm.mlir.constant(4 : i8) : i8
    %v32 = llvm.and %v30, %v31 : i8
    %v33 = llvm.mlir.constant(0 : i8) : i8
    %v34 = llvm.icmp "ne" %v32, %v33 : i8
    llvm.cond_br %v34, ^x5, ^x6
  ^x5:
    %v35 = llvm.mlir.constant(-5 : i8) : i8
    %v36 = llvm.and %v30, %v35 : i8
    llvm.store %v36, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v37 = llvm.mlir.constant(0 : i8) : i8
    %v38 = llvm.icmp "ne" %v36, %v37 : i8
    llvm.cond_br %v38, ^x7, ^x8
  ^x7:
    %v39 = llvm.mlir.zero : !llvm.ptr
    %v40 = llvm.mlir.constant(0 : i8) : i8
    %v41 = llvm.mlir.constant(0 : i8) : i8
    %v42 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v43 = llvm.insertvalue %v39, %v42[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v44 = llvm.insertvalue %ctx, %v43[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v45 = llvm.insertvalue %v2, %v44[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v46 = llvm.insertvalue %v40, %v45[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v47 = llvm.insertvalue %v41, %v46[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v48 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v49 = llvm.getelementptr inbounds %v48[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v50 = llvm.load %v49 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v51 = llvm.insertvalue %v50, %v47[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v51, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v49 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x8
  ^x8:
    %v52 = llvm.getelementptr inbounds %v2[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    %v53 = llvm.load %v52 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v54 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v53) : (i64) -> ()
    llvm.return
  ^x6:
    %v55 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v56 = llvm.mlir.constant(2 : i8) : i8
    %v57 = llvm.and %v55, %v56 : i8
    %v58 = llvm.mlir.constant(0 : i8) : i8
    %v59 = llvm.icmp "ne" %v57, %v58 : i8
    llvm.cond_br %v59, ^x9, ^x10
  ^x9:
    %v60 = llvm.mlir.constant(-3 : i8) : i8
    %v61 = llvm.and %v55, %v60 : i8
    llvm.store %v61, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v62 = llvm.mlir.constant(0 : i8) : i8
    %v63 = llvm.icmp "ne" %v61, %v62 : i8
    llvm.cond_br %v63, ^x11, ^x12
  ^x11:
    %v64 = llvm.mlir.zero : !llvm.ptr
    %v65 = llvm.mlir.constant(0 : i8) : i8
    %v66 = llvm.mlir.constant(0 : i8) : i8
    %v67 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v68 = llvm.insertvalue %v64, %v67[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v69 = llvm.insertvalue %ctx, %v68[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v70 = llvm.insertvalue %v2, %v69[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v71 = llvm.insertvalue %v65, %v70[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v72 = llvm.insertvalue %v66, %v71[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v73 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v74 = llvm.getelementptr inbounds %v73[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v75 = llvm.load %v74 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v76 = llvm.insertvalue %v75, %v72[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v76, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v74 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x12
  ^x12:
    %v77 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    %v78 = llvm.load %v77 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v79 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v78) : (i64) -> ()
    llvm.return
  ^x10:
    %v80 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v81 = llvm.mlir.constant(1 : i8) : i8
    %v82 = llvm.and %v80, %v81 : i8
    %v83 = llvm.mlir.constant(0 : i8) : i8
    %v84 = llvm.icmp "ne" %v82, %v83 : i8
    llvm.cond_br %v84, ^x13, ^x14
  ^x13:
    %v85 = llvm.mlir.constant(-2 : i8) : i8
    %v86 = llvm.and %v80, %v85 : i8
    llvm.store %v86, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v87 = llvm.mlir.addressof @main.a : !llvm.ptr
    llvm.call @main.a() : () -> ()
    llvm.return
  ^x14:
    llvm.return
  }
  llvm.mlir.global private unnamed_addr constant @".str.0"("z") {addr_space = 0 : i32}
  llvm.func @main.chain(%a0: i1, %a1: i1) -> i64 attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v14 = llvm.mlir.constant(1 : i64) : i64
    %v13 = llvm.alloca %v14 x i64 {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.chain$opendefer1 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v15 = llvm.mlir.zero : i64
    llvm.store %v15, %v13 {alignment = 8 : i64} : i64, !llvm.ptr
    %v16 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v17 = llvm.mlir.constant(1 : i8) : i8
    %v18 = llvm.or %v16, %v17 : i8
    llvm.store %v18, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v19 = llvm.mlir.constant(0 : i8) : i8
    %v20 = llvm.icmp "eq" %v16, %v19 : i8
    llvm.cond_br %v20, ^x1, ^x2
  ^x1:
    %v21 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v21, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v22 = llvm.getelementptr inbounds %v21[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v23 = llvm.load %v22 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v24 = llvm.mlir.constant(0 : i8) : i8
    %v25 = llvm.mlir.constant(0 : i8) : i8
    %v26 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v27 = llvm.insertvalue %v23, %v26[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v28 = llvm.insertvalue %v5, %v27[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v29 = llvm.insertvalue %v1, %v28[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v30 = llvm.insertvalue %v24, %v29[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v31 = llvm.insertvalue %v25, %v30[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v31, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v22 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    llvm.cond_br %a0, ^bb2, ^bb3
  ^bb2:
    %v32 = llvm.mlir.constant(1 : i64) : i64
    %v33 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    llvm.store %v32, %v33 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v34 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v35 = llvm.mlir.constant(2 : i8) : i8
    %v36 = llvm.or %v34, %v35 : i8
    llvm.store %v36, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v37 = llvm.mlir.constant(0 : i8) : i8
    %v38 = llvm.icmp "eq" %v34, %v37 : i8
    llvm.cond_br %v38, ^x3, ^x4
  ^x3:
    %v39 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v39, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v40 = llvm.getelementptr inbounds %v39[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v41 = llvm.load %v40 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v42 = llvm.mlir.constant(0 : i8) : i8
    %v43 = llvm.mlir.constant(0 : i8) : i8
    %v44 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v45 = llvm.insertvalue %v41, %v44[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v46 = llvm.insertvalue %v5, %v45[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v47 = llvm.insertvalue %v1, %v46[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v48 = llvm.insertvalue %v42, %v47[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v49 = llvm.insertvalue %v43, %v48[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v49, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v40 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    llvm.cond_br %a1, ^bb4, ^bb3
  ^bb4:
    %v50 = llvm.mlir.constant(2 : i64) : i64
    %v51 = llvm.getelementptr inbounds %v1[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    llvm.store %v50, %v51 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v52 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v53 = llvm.mlir.constant(4 : i8) : i8
    %v54 = llvm.or %v52, %v53 : i8
    llvm.store %v54, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v55 = llvm.mlir.constant(0 : i8) : i8
    %v56 = llvm.icmp "eq" %v52, %v55 : i8
    llvm.cond_br %v56, ^x5, ^x6
  ^x5:
    %v57 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v57, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v58 = llvm.getelementptr inbounds %v57[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v59 = llvm.load %v58 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v60 = llvm.mlir.constant(0 : i8) : i8
    %v61 = llvm.mlir.constant(0 : i8) : i8
    %v62 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v63 = llvm.insertvalue %v59, %v62[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v64 = llvm.insertvalue %v5, %v63[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v65 = llvm.insertvalue %v1, %v64[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v66 = llvm.insertvalue %v60, %v65[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v67 = llvm.insertvalue %v61, %v66[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v67, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v58 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x6
  ^x6:
    llvm.br ^bb3
  ^bb3:
    %v68 = llvm.mlir.addressof @".str.0" : !llvm.ptr
    %v69 = llvm.mlir.constant(1 : i64) : i64
    %v70 = llvm.mlir.undef : !llvm.struct<(ptr, i64)>
    %v71 = llvm.insertvalue %v68, %v70[0] : !llvm.struct<(ptr, i64)>
    %v72 = llvm.insertvalue %v69, %v71[1] : !llvm.struct<(ptr, i64)>
    %v73 = llvm.getelementptr inbounds %v1[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    llvm.store %v72, %v73 {alignment = 8 : i64, go.unsafe} : !llvm.struct<(ptr, i64)>, !llvm.ptr
    %v74 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v75 = llvm.mlir.constant(8 : i8) : i8
    %v76 = llvm.or %v74, %v75 : i8
    llvm.store %v76, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v77 = llvm.mlir.constant(0 : i8) : i8
    %v78 = llvm.icmp "eq" %v74, %v77 : i8
    llvm.cond_br %v78, ^x7, ^x8
  ^x7:
    %v79 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v79, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v80 = llvm.getelementptr inbounds %v79[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v81 = llvm.load %v80 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v82 = llvm.mlir.constant(0 : i8) : i8
    %v83 = llvm.mlir.constant(0 : i8) : i8
    %v84 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v85 = llvm.insertvalue %v81, %v84[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v86 = llvm.insertvalue %v5, %v85[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v87 = llvm.insertvalue %v1, %v86[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v88 = llvm.insertvalue %v82, %v87[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v89 = llvm.insertvalue %v83, %v88[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v89, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v80 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x8
  ^x8:
    %v90 = llvm.mlir.constant(1 : i64) : i64
    llvm.store %v90, %v13 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v91 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v92 = llvm.mlir.constant(0 : i8) : i8
    %v93 = llvm.icmp "ne" %v91, %v92 : i8
    llvm.cond_br %v93, ^x9, ^x10
  ^x9:
    %v94 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v95 = llvm.mlir.constant(8 : i8) : i8
    %v96 = llvm.mlir.constant(-9 : i8) : i8
    %v97 = llvm.and %v94, %v96 : i8
    llvm.store %v97, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v98 = llvm.mlir.addressof @".str.0" : !llvm.ptr
    %v99 = llvm.mlir.constant(1 : i64) : i64
    %v100 = llvm.mlir.undef : !llvm.struct<(ptr, i64)>
    %v101 = llvm.insertvalue %v98, %v100[0] : !llvm.struct<(ptr, i64)>
    %v102 = llvm.insertvalue %v99, %v101[1] : !llvm.struct<(ptr, i64)>
    llvm.call @main.c(%v102) : (!llvm.struct<(ptr, i64)>) -> ()
    %v103 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v104 = llvm.mlir.constant(4 : i8) : i8
    %v105 = llvm.mlir.constant(-5 : i8) : i8
    %v106 = llvm.and %v103, %v105 : i8
    %v107 = llvm.and %v103, %v104 : i8
    %v108 = llvm.mlir.constant(0 : i8) : i8
    %v109 = llvm.icmp "ne" %v107, %v108 : i8
    llvm.cond_br %v109, ^x11, ^x12
  ^x11:
    llvm.store %v106, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v110 = llvm.getelementptr inbounds %v1[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    %v111 = llvm.load %v110 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.call @main.b(%v111) : (i64) -> ()
    llvm.br ^x12
  ^x12:
    %v112 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v113 = llvm.mlir.constant(2 : i8) : i8
    %v114 = llvm.mlir.constant(-3 : i8) : i8
    %v115 = llvm.and %v112, %v114 : i8
    %v116 = llvm.and %v112, %v113 : i8
    %v117 = llvm.mlir.constant(0 : i8) : i8
    %v118 = llvm.icmp "ne" %v116, %v117 : i8
    llvm.cond_br %v118, ^x13, ^x14
  ^x13:
    llvm.store %v115, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v119 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64, i64, !llvm.struct<(ptr, i64)>)>
    %v120 = llvm.load %v119 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.call @main.b(%v120) : (i64) -> ()
    llvm.br ^x14
  ^x14:
    %v121 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v122 = llvm.mlir.constant(1 : i8) : i8
    %v123 = llvm.mlir.constant(-2 : i8) : i8
    %v124 = llvm.and %v121, %v123 : i8
    llvm.store %v124, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v125 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v126 = llvm.getelementptr inbounds %v125[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v127 = llvm.load %v126 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v128 = llvm.icmp "eq" %v127, %v3 : !llvm.ptr
    llvm.cond_br %v128 weights([2000, 1]), ^x15, ^x16
  ^x15:
    %v129 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v129, %v126 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x17
  ^x16:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x17
  ^x17:
    llvm.br ^x10
  ^x10:
    %v130 = llvm.load %v13 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.return %v130 : i64
  ^bb1:
    %v131 = llvm.load %v13 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.return %v131 : i64
  }
  llvm.func internal @main.closure$opendefer2(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(2 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-3 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.mlir.constant(0 : i8) : i8
    %v13 = llvm.icmp "ne" %v11, %v12 : i8
    llvm.cond_br %v13, ^x3, ^x4
  ^x3:
    %v14 = llvm.mlir.zero : !llvm.ptr
    %v15 = llvm.mlir.constant(0 : i8) : i8
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v18 = llvm.insertvalue %v14, %v17[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v19 = llvm.insertvalue %ctx, %v18[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v20 = llvm.insertvalue %v2, %v19[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v21 = llvm.insertvalue %v15, %v20[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v22 = llvm.insertvalue %v16, %v21[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v23 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v24 = llvm.getelementptr inbounds %v23[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v25 = llvm.load %v24 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v26 = llvm.insertvalue %v25, %v22[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v26, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v27 = llvm.mlir.addressof @main.a : !llvm.ptr
    llvm.call @main.a() : () -> ()
    llvm.return
  ^x2:
    %v28 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v29 = llvm.mlir.constant(1 : i8) : i8
    %v30 = llvm.and %v28, %v29 : i8
    %v31 = llvm.mlir.constant(0 : i8) : i8
    %v32 = llvm.icmp "ne" %v30, %v31 : i8
    llvm.cond_br %v32, ^x5, ^x6
  ^x5:
    %v33 = llvm.mlir.constant(-2 : i8) : i8
    %v34 = llvm.and %v28, %v33 : i8
    llvm.store %v34, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v35 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, ptr)>
    %v36 = llvm.load %v35 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> !llvm.ptr
    %v37 = llvm.mlir.zero : !llvm.ptr
    %v38 = llvm.icmp "eq" %v36, %v37 : !llvm.ptr
    llvm.cond_br %v38 weights([1, 2000]), ^x7, ^x8
  ^x8:
    %v39 = llvm.load %v36 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.call %v39(%v36) : !llvm.ptr, (!llvm.ptr) -> ()
    llvm.return
  ^x6:
    llvm.return
  ^x7:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  }
  llvm.mlir.global linkonce_odr constant @"type:*int.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.98a2a7450732e38715bc9b5e"("*int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:*int"() {addr_space = 0 : i32, go.init = "((i8;i8;a16:type:*int.gcdata(a31:go:str.98a2a7450732e38715bc9b5ei4;)zi22;i8;i8;i14;)a8:type:int)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:int.uncommon"() {addr_space = 0 : i32, go.init = "(zzi0;i0;a9:type:*intzz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.6da88c34ba124c41f977db66"("int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:int"() {addr_space = 0 : i32, go.init = "(i8;i0;z(a31:go:str.6da88c34ba124c41f977db66i3;)a17:type:int.uncommoni2;i8;i8;i7;)"} : !llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>
  llvm.func @main.closure(%a0: i64) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v16 = llvm.mlir.constant(1 : i64) : i64
    %v15 = llvm.alloca %v16 x !llvm.struct<(ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.closure$opendefer2 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v13 = llvm.mlir.addressof @"type:int" : !llvm.ptr
    %v14 = llvm.call @runtime.newobject(%v13) : (!llvm.ptr) -> !llvm.ptr
    llvm.store %a0, %v14 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v17 = llvm.mlir.addressof @main.closure$1 : !llvm.ptr
    llvm.store %v17, %v15 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v18 = llvm.getelementptr inbounds %v15[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr)>
    llvm.store %v14, %v18 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v19 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, ptr)>
    llvm.store %v15, %v19 {alignment = 8 : i64, go.unsafe} : !llvm.ptr, !llvm.ptr
    %v20 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v21 = llvm.mlir.constant(1 : i8) : i8
    %v22 = llvm.or %v20, %v21 : i8
    llvm.store %v22, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v23 = llvm.mlir.constant(0 : i8) : i8
    %v24 = llvm.icmp "eq" %v20, %v23 : i8
    llvm.cond_br %v24, ^x1, ^x2
  ^x1:
    %v25 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v25, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v26 = llvm.getelementptr inbounds %v25[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v27 = llvm.load %v26 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v28 = llvm.mlir.constant(0 : i8) : i8
    %v29 = llvm.mlir.constant(0 : i8) : i8
    %v30 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v31 = llvm.insertvalue %v27, %v30[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v32 = llvm.insertvalue %v5, %v31[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v33 = llvm.insertvalue %v1, %v32[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v34 = llvm.insertvalue %v28, %v33[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v35 = llvm.insertvalue %v29, %v34[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v35, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v26 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    %v36 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v37 = llvm.mlir.constant(2 : i8) : i8
    %v38 = llvm.or %v36, %v37 : i8
    llvm.store %v38, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v39 = llvm.mlir.constant(0 : i8) : i8
    %v40 = llvm.icmp "eq" %v36, %v39 : i8
    llvm.cond_br %v40, ^x3, ^x4
  ^x3:
    %v41 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v41, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v42 = llvm.getelementptr inbounds %v41[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v43 = llvm.load %v42 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v44 = llvm.mlir.constant(0 : i8) : i8
    %v45 = llvm.mlir.constant(0 : i8) : i8
    %v46 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v47 = llvm.insertvalue %v43, %v46[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v48 = llvm.insertvalue %v5, %v47[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v49 = llvm.insertvalue %v1, %v48[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v50 = llvm.insertvalue %v44, %v49[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v51 = llvm.insertvalue %v45, %v50[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v51, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v42 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v52 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v53 = llvm.mlir.constant(0 : i8) : i8
    %v54 = llvm.icmp "ne" %v52, %v53 : i8
    llvm.cond_br %v54, ^x5, ^x6
  ^x5:
    %v55 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v56 = llvm.mlir.constant(2 : i8) : i8
    %v57 = llvm.mlir.constant(-3 : i8) : i8
    %v58 = llvm.and %v55, %v57 : i8
    llvm.store %v58, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v59 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v60 = llvm.mlir.constant(1 : i8) : i8
    %v61 = llvm.mlir.constant(-2 : i8) : i8
    %v62 = llvm.and %v59, %v61 : i8
    llvm.store %v62, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v63 = llvm.mlir.zero : !llvm.ptr
    %v64 = llvm.icmp "eq" %v15, %v63 : !llvm.ptr
    llvm.cond_br %v64 weights([1, 2000]), ^x7, ^x8
  ^x8:
    %v65 = llvm.load %v15 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.call %v65(%v15) : !llvm.ptr, (!llvm.ptr) -> ()
    %v66 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v67 = llvm.getelementptr inbounds %v66[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v68 = llvm.load %v67 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v69 = llvm.icmp "eq" %v68, %v3 : !llvm.ptr
    llvm.cond_br %v69 weights([2000, 1]), ^x9, ^x10
  ^x9:
    %v70 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v70, %v67 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x11
  ^x10:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x11
  ^x11:
    llvm.br ^x6
  ^x6:
    llvm.return
  ^bb1:
    llvm.return
  ^x7:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  }
  llvm.func @main.closure$1(%a0: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %a0[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, ptr)>
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.load %v2 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v4 = llvm.mlir.addressof @main.sink : !llvm.ptr
    %v5 = llvm.load %v4 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v6 = llvm.add %v5, %v3 : i64
    %v7 = llvm.mlir.addressof @main.sink : !llvm.ptr
    llvm.store %v6, %v7 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    llvm.return
  }
  llvm.func internal @main.diamond$opendefer3(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(8 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-9 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.mlir.constant(0 : i8) : i8
    %v13 = llvm.icmp "ne" %v11, %v12 : i8
    llvm.cond_br %v13, ^x3, ^x4
  ^x3:
    %v14 = llvm.mlir.zero : !llvm.ptr
    %v15 = llvm.mlir.constant(0 : i8) : i8
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v18 = llvm.insertvalue %v14, %v17[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v19 = llvm.insertvalue %ctx, %v18[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v20 = llvm.insertvalue %v2, %v19[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v21 = llvm.insertvalue %v15, %v20[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v22 = llvm.insertvalue %v16, %v21[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v23 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v24 = llvm.getelementptr inbounds %v23[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v25 = llvm.load %v24 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v26 = llvm.insertvalue %v25, %v22[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v26, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v27 = llvm.getelementptr inbounds %v2[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    %v28 = llvm.load %v27 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v29 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v28) : (i64) -> ()
    llvm.return
  ^x2:
    %v30 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v31 = llvm.mlir.constant(4 : i8) : i8
    %v32 = llvm.and %v30, %v31 : i8
    %v33 = llvm.mlir.constant(0 : i8) : i8
    %v34 = llvm.icmp "ne" %v32, %v33 : i8
    llvm.cond_br %v34, ^x5, ^x6
  ^x5:
    %v35 = llvm.mlir.constant(-5 : i8) : i8
    %v36 = llvm.and %v30, %v35 : i8
    llvm.store %v36, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v37 = llvm.mlir.constant(0 : i8) : i8
    %v38 = llvm.icmp "ne" %v36, %v37 : i8
    llvm.cond_br %v38, ^x7, ^x8
  ^x7:
    %v39 = llvm.mlir.zero : !llvm.ptr
    %v40 = llvm.mlir.constant(0 : i8) : i8
    %v41 = llvm.mlir.constant(0 : i8) : i8
    %v42 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v43 = llvm.insertvalue %v39, %v42[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v44 = llvm.insertvalue %ctx, %v43[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v45 = llvm.insertvalue %v2, %v44[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v46 = llvm.insertvalue %v40, %v45[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v47 = llvm.insertvalue %v41, %v46[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v48 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v49 = llvm.getelementptr inbounds %v48[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v50 = llvm.load %v49 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v51 = llvm.insertvalue %v50, %v47[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v51, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v49 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x8
  ^x8:
    %v52 = llvm.getelementptr inbounds %v2[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    %v53 = llvm.load %v52 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v54 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v53) : (i64) -> ()
    llvm.return
  ^x6:
    %v55 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v56 = llvm.mlir.constant(2 : i8) : i8
    %v57 = llvm.and %v55, %v56 : i8
    %v58 = llvm.mlir.constant(0 : i8) : i8
    %v59 = llvm.icmp "ne" %v57, %v58 : i8
    llvm.cond_br %v59, ^x9, ^x10
  ^x9:
    %v60 = llvm.mlir.constant(-3 : i8) : i8
    %v61 = llvm.and %v55, %v60 : i8
    llvm.store %v61, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v62 = llvm.mlir.constant(0 : i8) : i8
    %v63 = llvm.icmp "ne" %v61, %v62 : i8
    llvm.cond_br %v63, ^x11, ^x12
  ^x11:
    %v64 = llvm.mlir.zero : !llvm.ptr
    %v65 = llvm.mlir.constant(0 : i8) : i8
    %v66 = llvm.mlir.constant(0 : i8) : i8
    %v67 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v68 = llvm.insertvalue %v64, %v67[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v69 = llvm.insertvalue %ctx, %v68[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v70 = llvm.insertvalue %v2, %v69[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v71 = llvm.insertvalue %v65, %v70[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v72 = llvm.insertvalue %v66, %v71[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v73 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v74 = llvm.getelementptr inbounds %v73[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v75 = llvm.load %v74 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v76 = llvm.insertvalue %v75, %v72[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v76, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v74 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x12
  ^x12:
    %v77 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    %v78 = llvm.load %v77 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
    %v79 = llvm.mlir.addressof @main.c : !llvm.ptr
    llvm.call @main.c(%v78) : (!llvm.struct<(ptr, i64)>) -> ()
    llvm.return
  ^x10:
    %v80 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v81 = llvm.mlir.constant(1 : i8) : i8
    %v82 = llvm.and %v80, %v81 : i8
    %v83 = llvm.mlir.constant(0 : i8) : i8
    %v84 = llvm.icmp "ne" %v82, %v83 : i8
    llvm.cond_br %v84, ^x13, ^x14
  ^x13:
    %v85 = llvm.mlir.constant(-2 : i8) : i8
    %v86 = llvm.and %v80, %v85 : i8
    llvm.store %v86, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v87 = llvm.mlir.addressof @main.a : !llvm.ptr
    llvm.call @main.a() : () -> ()
    llvm.return
  ^x14:
    llvm.return
  }
  llvm.mlir.global private unnamed_addr constant @".str.1"("x") {addr_space = 0 : i32}
  llvm.func @main.diamond(%a0: i1) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.diamond$opendefer3 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v13 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v14 = llvm.mlir.constant(1 : i8) : i8
    %v15 = llvm.or %v13, %v14 : i8
    llvm.store %v15, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.icmp "eq" %v13, %v16 : i8
    llvm.cond_br %v17, ^x1, ^x2
  ^x1:
    %v18 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v18, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v19 = llvm.getelementptr inbounds %v18[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v20 = llvm.load %v19 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v21 = llvm.mlir.constant(0 : i8) : i8
    %v22 = llvm.mlir.constant(0 : i8) : i8
    %v23 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v24 = llvm.insertvalue %v20, %v23[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v25 = llvm.insertvalue %v5, %v24[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v26 = llvm.insertvalue %v1, %v25[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v27 = llvm.insertvalue %v21, %v26[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v28 = llvm.insertvalue %v22, %v27[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v28, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v19 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    llvm.cond_br %a0, ^bb2, ^bb4
  ^bb2:
    %v29 = llvm.mlir.constant(2 : i64) : i64
    %v30 = llvm.getelementptr inbounds %v1[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    llvm.store %v29, %v30 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v31 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v32 = llvm.mlir.constant(4 : i8) : i8
    %v33 = llvm.or %v31, %v32 : i8
    llvm.store %v33, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v34 = llvm.mlir.constant(0 : i8) : i8
    %v35 = llvm.icmp "eq" %v31, %v34 : i8
    llvm.cond_br %v35, ^x3, ^x4
  ^x3:
    %v36 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v36, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v37 = llvm.getelementptr inbounds %v36[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v38 = llvm.load %v37 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v39 = llvm.mlir.constant(0 : i8) : i8
    %v40 = llvm.mlir.constant(0 : i8) : i8
    %v41 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v42 = llvm.insertvalue %v38, %v41[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v43 = llvm.insertvalue %v5, %v42[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v44 = llvm.insertvalue %v1, %v43[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v45 = llvm.insertvalue %v39, %v44[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v46 = llvm.insertvalue %v40, %v45[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v46, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v37 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    llvm.br ^bb3
  ^bb3:
    %v47 = llvm.mlir.constant(3 : i64) : i64
    %v48 = llvm.getelementptr inbounds %v1[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    llvm.store %v47, %v48 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v49 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v50 = llvm.mlir.constant(8 : i8) : i8
    %v51 = llvm.or %v49, %v50 : i8
    llvm.store %v51, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v52 = llvm.mlir.constant(0 : i8) : i8
    %v53 = llvm.icmp "eq" %v49, %v52 : i8
    llvm.cond_br %v53, ^x5, ^x6
  ^x5:
    %v54 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v54, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v55 = llvm.getelementptr inbounds %v54[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v56 = llvm.load %v55 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v57 = llvm.mlir.constant(0 : i8) : i8
    %v58 = llvm.mlir.constant(0 : i8) : i8
    %v59 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v60 = llvm.insertvalue %v56, %v59[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v61 = llvm.insertvalue %v5, %v60[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v62 = llvm.insertvalue %v1, %v61[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v63 = llvm.insertvalue %v57, %v62[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v64 = llvm.insertvalue %v58, %v63[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v64, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v55 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x6
  ^x6:
    %v65 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v66 = llvm.mlir.constant(0 : i8) : i8
    %v67 = llvm.icmp "ne" %v65, %v66 : i8
    llvm.cond_br %v67, ^x7, ^x8
  ^x7:
    %v68 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v69 = llvm.mlir.constant(8 : i8) : i8
    %v70 = llvm.mlir.constant(-9 : i8) : i8
    %v71 = llvm.and %v68, %v70 : i8
    llvm.store %v71, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v72 = llvm.mlir.constant(3 : i64) : i64
    llvm.call @main.b(%v72) : (i64) -> ()
    %v73 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v74 = llvm.mlir.constant(4 : i8) : i8
    %v75 = llvm.mlir.constant(-5 : i8) : i8
    %v76 = llvm.and %v73, %v75 : i8
    %v77 = llvm.and %v73, %v74 : i8
    %v78 = llvm.mlir.constant(0 : i8) : i8
    %v79 = llvm.icmp "ne" %v77, %v78 : i8
    llvm.cond_br %v79, ^x9, ^x10
  ^x9:
    llvm.store %v76, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v80 = llvm.getelementptr inbounds %v1[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    %v81 = llvm.load %v80 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.call @main.b(%v81) : (i64) -> ()
    llvm.br ^x10
  ^x10:
    %v82 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v83 = llvm.mlir.constant(2 : i8) : i8
    %v84 = llvm.mlir.constant(-3 : i8) : i8
    %v85 = llvm.and %v82, %v84 : i8
    %v86 = llvm.and %v82, %v83 : i8
    %v87 = llvm.mlir.constant(0 : i8) : i8
    %v88 = llvm.icmp "ne" %v86, %v87 : i8
    llvm.cond_br %v88, ^x11, ^x12
  ^x11:
    llvm.store %v85, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v89 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    %v90 = llvm.load %v89 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> !llvm.struct<(ptr, i64)>
    llvm.call @main.c(%v90) : (!llvm.struct<(ptr, i64)>) -> ()
    llvm.br ^x12
  ^x12:
    %v91 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v92 = llvm.mlir.constant(1 : i8) : i8
    %v93 = llvm.mlir.constant(-2 : i8) : i8
    %v94 = llvm.and %v91, %v93 : i8
    llvm.store %v94, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v95 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v96 = llvm.getelementptr inbounds %v95[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v97 = llvm.load %v96 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v98 = llvm.icmp "eq" %v97, %v3 : !llvm.ptr
    llvm.cond_br %v98 weights([2000, 1]), ^x13, ^x14
  ^x13:
    %v99 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v99, %v96 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x15
  ^x14:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x15
  ^x15:
    llvm.br ^x8
  ^x8:
    llvm.return
  ^bb4:
    %v100 = llvm.mlir.addressof @".str.1" : !llvm.ptr
    %v101 = llvm.mlir.constant(1 : i64) : i64
    %v102 = llvm.mlir.undef : !llvm.struct<(ptr, i64)>
    %v103 = llvm.insertvalue %v100, %v102[0] : !llvm.struct<(ptr, i64)>
    %v104 = llvm.insertvalue %v101, %v103[1] : !llvm.struct<(ptr, i64)>
    %v105 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, !llvm.struct<(ptr, i64)>, i64, i64)>
    llvm.store %v104, %v105 {alignment = 8 : i64, go.unsafe} : !llvm.struct<(ptr, i64)>, !llvm.ptr
    %v106 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v107 = llvm.mlir.constant(2 : i8) : i8
    %v108 = llvm.or %v106, %v107 : i8
    llvm.store %v108, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v109 = llvm.mlir.constant(0 : i8) : i8
    %v110 = llvm.icmp "eq" %v106, %v109 : i8
    llvm.cond_br %v110, ^x16, ^x17
  ^x16:
    %v111 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v111, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v112 = llvm.getelementptr inbounds %v111[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v113 = llvm.load %v112 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v114 = llvm.mlir.constant(0 : i8) : i8
    %v115 = llvm.mlir.constant(0 : i8) : i8
    %v116 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v117 = llvm.insertvalue %v113, %v116[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v118 = llvm.insertvalue %v5, %v117[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v119 = llvm.insertvalue %v1, %v118[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v120 = llvm.insertvalue %v114, %v119[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v121 = llvm.insertvalue %v115, %v120[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v121, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v112 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x17
  ^x17:
    llvm.br ^bb3
  ^bb1:
    llvm.return
  }
  llvm.func internal @main.early$opendefer4(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(2 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-3 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.mlir.constant(0 : i8) : i8
    %v13 = llvm.icmp "ne" %v11, %v12 : i8
    llvm.cond_br %v13, ^x3, ^x4
  ^x3:
    %v14 = llvm.mlir.zero : !llvm.ptr
    %v15 = llvm.mlir.constant(0 : i8) : i8
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v18 = llvm.insertvalue %v14, %v17[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v19 = llvm.insertvalue %ctx, %v18[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v20 = llvm.insertvalue %v2, %v19[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v21 = llvm.insertvalue %v15, %v20[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v22 = llvm.insertvalue %v16, %v21[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v23 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v24 = llvm.getelementptr inbounds %v23[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v25 = llvm.load %v24 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v26 = llvm.insertvalue %v25, %v22[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v26, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v27 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64)>
    %v28 = llvm.load %v27 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v29 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v28) : (i64) -> ()
    llvm.return
  ^x2:
    %v30 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v31 = llvm.mlir.constant(1 : i8) : i8
    %v32 = llvm.and %v30, %v31 : i8
    %v33 = llvm.mlir.constant(0 : i8) : i8
    %v34 = llvm.icmp "ne" %v32, %v33 : i8
    llvm.cond_br %v34, ^x5, ^x6
  ^x5:
    %v35 = llvm.mlir.constant(-2 : i8) : i8
    %v36 = llvm.and %v30, %v35 : i8
    llvm.store %v36, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v37 = llvm.mlir.addressof @main.a : !llvm.ptr
    llvm.call @main.a() : () -> ()
    llvm.return
  ^x6:
    llvm.return
  }
  llvm.func @main.early(%a0: i1) -> i64 attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, i64)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v14 = llvm.mlir.constant(1 : i64) : i64
    %v13 = llvm.alloca %v14 x i64 {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.early$opendefer4 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v15 = llvm.mlir.zero : i64
    llvm.store %v15, %v13 {alignment = 8 : i64} : i64, !llvm.ptr
    %v16 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v17 = llvm.mlir.constant(1 : i8) : i8
    %v18 = llvm.or %v16, %v17 : i8
    llvm.store %v18, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v19 = llvm.mlir.constant(0 : i8) : i8
    %v20 = llvm.icmp "eq" %v16, %v19 : i8
    llvm.cond_br %v20, ^x1, ^x2
  ^x1:
    %v21 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v21, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v22 = llvm.getelementptr inbounds %v21[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v23 = llvm.load %v22 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v24 = llvm.mlir.constant(0 : i8) : i8
    %v25 = llvm.mlir.constant(0 : i8) : i8
    %v26 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v27 = llvm.insertvalue %v23, %v26[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v28 = llvm.insertvalue %v5, %v27[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v29 = llvm.insertvalue %v1, %v28[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v30 = llvm.insertvalue %v24, %v29[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v31 = llvm.insertvalue %v25, %v30[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v31, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v22 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    llvm.cond_br %a0, ^bb2, ^bb3
  ^bb2:
    %v32 = llvm.mlir.constant(0 : i64) : i64
    llvm.store %v32, %v13 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v33 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v34 = llvm.mlir.constant(0 : i8) : i8
    %v35 = llvm.icmp "ne" %v33, %v34 : i8
    llvm.cond_br %v35, ^x3, ^x4
  ^x3:
    %v36 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v37 = llvm.mlir.constant(2 : i8) : i8
    %v38 = llvm.mlir.constant(-3 : i8) : i8
    %v39 = llvm.and %v36, %v38 : i8
    %v40 = llvm.and %v36, %v37 : i8
    %v41 = llvm.mlir.constant(0 : i8) : i8
    %v42 = llvm.icmp "ne" %v40, %v41 : i8
    llvm.cond_br %v42, ^x5, ^x6
  ^x5:
    llvm.store %v39, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v43 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64)>
    %v44 = llvm.load %v43 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.call @main.b(%v44) : (i64) -> ()
    llvm.br ^x6
  ^x6:
    %v45 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v46 = llvm.mlir.constant(1 : i8) : i8
    %v47 = llvm.mlir.constant(-2 : i8) : i8
    %v48 = llvm.and %v45, %v47 : i8
    llvm.store %v48, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v49 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v50 = llvm.getelementptr inbounds %v49[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v51 = llvm.load %v50 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v52 = llvm.icmp "eq" %v51, %v3 : !llvm.ptr
    llvm.cond_br %v52 weights([2000, 1]), ^x7, ^x8
  ^x7:
    %v53 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v53, %v50 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x9
  ^x8:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x9
  ^x9:
    llvm.br ^x4
  ^x4:
    %v54 = llvm.load %v13 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.return %v54 : i64
  ^bb3:
    %v55 = llvm.mlir.constant(4 : i64) : i64
    %v56 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64)>
    llvm.store %v55, %v56 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v57 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v58 = llvm.mlir.constant(2 : i8) : i8
    %v59 = llvm.or %v57, %v58 : i8
    llvm.store %v59, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v60 = llvm.mlir.constant(0 : i8) : i8
    %v61 = llvm.icmp "eq" %v57, %v60 : i8
    llvm.cond_br %v61, ^x10, ^x11
  ^x10:
    %v62 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v62, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v63 = llvm.getelementptr inbounds %v62[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v64 = llvm.load %v63 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v65 = llvm.mlir.constant(0 : i8) : i8
    %v66 = llvm.mlir.constant(0 : i8) : i8
    %v67 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v68 = llvm.insertvalue %v64, %v67[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v69 = llvm.insertvalue %v5, %v68[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v70 = llvm.insertvalue %v1, %v69[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v71 = llvm.insertvalue %v65, %v70[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v72 = llvm.insertvalue %v66, %v71[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v72, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v63 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x11
  ^x11:
    %v73 = llvm.mlir.constant(1 : i64) : i64
    llvm.store %v73, %v13 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v74 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v75 = llvm.mlir.constant(0 : i8) : i8
    %v76 = llvm.icmp "ne" %v74, %v75 : i8
    llvm.cond_br %v76, ^x12, ^x13
  ^x12:
    %v77 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v78 = llvm.mlir.constant(2 : i8) : i8
    %v79 = llvm.mlir.constant(-3 : i8) : i8
    %v80 = llvm.and %v77, %v79 : i8
    llvm.store %v80, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v81 = llvm.mlir.constant(4 : i64) : i64
    llvm.call @main.b(%v81) : (i64) -> ()
    %v82 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v83 = llvm.mlir.constant(1 : i8) : i8
    %v84 = llvm.mlir.constant(-2 : i8) : i8
    %v85 = llvm.and %v82, %v84 : i8
    llvm.store %v85, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v86 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v87 = llvm.getelementptr inbounds %v86[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v88 = llvm.load %v87 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v89 = llvm.icmp "eq" %v88, %v3 : !llvm.ptr
    llvm.cond_br %v89 weights([2000, 1]), ^x14, ^x15
  ^x14:
    %v90 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v90, %v87 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x16
  ^x15:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x16
  ^x16:
    llvm.br ^x13
  ^x13:
    %v91 = llvm.load %v13 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.return %v91 : i64
  ^bb1:
    %v92 = llvm.load %v13 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.return %v92 : i64
  }
  llvm.func @odtoy.init() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.mlir.addressof @main.init$guard : !llvm.ptr
    %v2 = llvm.load %v1 {alignment = 1 : i64, go.unsafe} : !llvm.ptr -> i8
    %v3 = llvm.trunc %v2 : i8 to i1
    llvm.cond_br %v3, ^bb2, ^bb1
  ^bb2:
    llvm.return
  ^bb1:
    %v4 = llvm.mlir.addressof @main.init$guard : !llvm.ptr
    %v5 = llvm.mlir.constant(true) : i1
    %v6 = llvm.zext %v5 : i1 to i8
    llvm.store %v6, %v4 {alignment = 1 : i64, go.unsafe} : i8, !llvm.ptr
    llvm.br ^bb2
  }
  llvm.func @main.main() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    llvm.call @main.two() : () -> ()
    %v1 = llvm.mlir.constant(true) : i1
    llvm.call @main.diamond(%v1) : (i1) -> ()
    %v2 = llvm.mlir.constant(false) : i1
    llvm.call @main.diamond(%v2) : (i1) -> ()
    %v3 = llvm.mlir.constant(true) : i1
    %v4 = llvm.mlir.constant(true) : i1
    %v5 = llvm.call @main.chain(%v3, %v4) : (i1, i1) -> i64
    %v6 = llvm.mlir.constant(false) : i1
    %v7 = llvm.call @main.early(%v6) : (i1) -> i64
    %v8 = llvm.mlir.constant(3 : i64) : i64
    llvm.call @main.closure(%v8) : (i64) -> ()
    %v9 = llvm.mlir.addressof @main.sink : !llvm.ptr
    %v10 = llvm.load %v9 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.call @runtime.printlock() : () -> ()
    llvm.call @runtime.printint(%v10) : (i64) -> ()
    llvm.call @runtime.printnl() : () -> ()
    llvm.call @runtime.printunlock() : () -> ()
    llvm.return
  }
  llvm.func internal @main.two$opendefer5(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(2 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-3 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.mlir.constant(0 : i8) : i8
    %v13 = llvm.icmp "ne" %v11, %v12 : i8
    llvm.cond_br %v13, ^x3, ^x4
  ^x3:
    %v14 = llvm.mlir.zero : !llvm.ptr
    %v15 = llvm.mlir.constant(0 : i8) : i8
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v18 = llvm.insertvalue %v14, %v17[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v19 = llvm.insertvalue %ctx, %v18[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v20 = llvm.insertvalue %v2, %v19[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v21 = llvm.insertvalue %v15, %v20[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v22 = llvm.insertvalue %v16, %v21[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v23 = llvm.call @runtime.getg() : () -> !llvm.ptr
    %v24 = llvm.getelementptr inbounds %v23[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v25 = llvm.load %v24 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v26 = llvm.insertvalue %v25, %v22[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v26, %v4 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v4, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v27 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64)>
    %v28 = llvm.load %v27 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v29 = llvm.mlir.addressof @main.b : !llvm.ptr
    llvm.call @main.b(%v28) : (i64) -> ()
    llvm.return
  ^x2:
    %v30 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v31 = llvm.mlir.constant(1 : i8) : i8
    %v32 = llvm.and %v30, %v31 : i8
    %v33 = llvm.mlir.constant(0 : i8) : i8
    %v34 = llvm.icmp "ne" %v32, %v33 : i8
    llvm.cond_br %v34, ^x5, ^x6
  ^x5:
    %v35 = llvm.mlir.constant(-2 : i8) : i8
    %v36 = llvm.and %v30, %v35 : i8
    llvm.store %v36, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v37 = llvm.mlir.addressof @main.a : !llvm.ptr
    llvm.call @main.a() : () -> ()
    llvm.return
  ^x6:
    llvm.return
  }
  llvm.func @main.two() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, i64)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.two$opendefer5 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v13 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v14 = llvm.mlir.constant(1 : i8) : i8
    %v15 = llvm.or %v13, %v14 : i8
    llvm.store %v15, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v16 = llvm.mlir.constant(0 : i8) : i8
    %v17 = llvm.icmp "eq" %v13, %v16 : i8
    llvm.cond_br %v17, ^x1, ^x2
  ^x1:
    %v18 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v18, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v19 = llvm.getelementptr inbounds %v18[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v20 = llvm.load %v19 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v21 = llvm.mlir.constant(0 : i8) : i8
    %v22 = llvm.mlir.constant(0 : i8) : i8
    %v23 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v24 = llvm.insertvalue %v20, %v23[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v25 = llvm.insertvalue %v5, %v24[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v26 = llvm.insertvalue %v1, %v25[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v27 = llvm.insertvalue %v21, %v26[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v28 = llvm.insertvalue %v22, %v27[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v28, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v19 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    %v29 = llvm.mlir.constant(1 : i64) : i64
    %v30 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, i64)>
    llvm.store %v29, %v30 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v31 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v32 = llvm.mlir.constant(2 : i8) : i8
    %v33 = llvm.or %v31, %v32 : i8
    llvm.store %v33, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v34 = llvm.mlir.constant(0 : i8) : i8
    %v35 = llvm.icmp "eq" %v31, %v34 : i8
    llvm.cond_br %v35, ^x3, ^x4
  ^x3:
    %v36 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v36, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v37 = llvm.getelementptr inbounds %v36[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v38 = llvm.load %v37 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v39 = llvm.mlir.constant(0 : i8) : i8
    %v40 = llvm.mlir.constant(0 : i8) : i8
    %v41 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v42 = llvm.insertvalue %v38, %v41[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v43 = llvm.insertvalue %v5, %v42[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v44 = llvm.insertvalue %v1, %v43[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v45 = llvm.insertvalue %v39, %v44[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v46 = llvm.insertvalue %v40, %v45[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v46, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v37 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v47 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v48 = llvm.mlir.constant(0 : i8) : i8
    %v49 = llvm.icmp "ne" %v47, %v48 : i8
    llvm.cond_br %v49, ^x5, ^x6
  ^x5:
    %v50 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v51 = llvm.mlir.constant(2 : i8) : i8
    %v52 = llvm.mlir.constant(-3 : i8) : i8
    %v53 = llvm.and %v50, %v52 : i8
    llvm.store %v53, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v54 = llvm.mlir.constant(1 : i64) : i64
    llvm.call @main.b(%v54) : (i64) -> ()
    %v55 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v56 = llvm.mlir.constant(1 : i8) : i8
    %v57 = llvm.mlir.constant(-2 : i8) : i8
    %v58 = llvm.and %v55, %v57 : i8
    llvm.store %v58, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @main.a() : () -> ()
    %v59 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v60 = llvm.getelementptr inbounds %v59[32] : (!llvm.ptr) -> !llvm.ptr, i8
    %v61 = llvm.load %v60 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v62 = llvm.icmp "eq" %v61, %v3 : !llvm.ptr
    llvm.cond_br %v62 weights([2000, 1]), ^x7, ^x8
  ^x7:
    %v63 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v63, %v60 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x9
  ^x8:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x9
  ^x9:
    llvm.br ^x6
  ^x6:
    llvm.return
  ^bb1:
    llvm.return
  }
}
