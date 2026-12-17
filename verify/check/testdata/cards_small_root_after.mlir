// methods: b814a6bf97712ae2
module {
  llvm.func @fmt.Println(!llvm.struct<(ptr, i64, i64)>) -> !llvm.struct<(i64, !llvm.struct<(ptr, ptr)>)> attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @fmt.init() attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func preserve_allcc @rt_card_range(!llvm.ptr, i64)
  llvm.mlir.global external hidden @rt_card_table() {addr_space = 0 : i32} : !llvm.ptr
  llvm.func @runtime.convT64(i64) -> !llvm.ptr attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.deferreturn(!llvm.ptr) attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.getg() -> !llvm.ptr attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.init() attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.newobject(!llvm.ptr) -> !llvm.ptr attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.newproc(!llvm.ptr) attributes {no_inline, passthrough = [["disable-tail-calls", "true"], ["frame-pointer", "all"], "nooutline", "marmot-std"]}
  llvm.func @runtime.panicBounds(i64, i64, i1, i64) attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @runtime.panicnil() attributes {passthrough = ["noreturn", ["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @"sync.(*WaitGroup).Add"(!llvm.ptr, i64) attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @"sync.(*WaitGroup).Done"(!llvm.ptr) attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @"sync.(*WaitGroup).Wait"(!llvm.ptr) attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.func @sync.init() attributes {passthrough = [["frame-pointer", "non-leaf"], "marmot-std"]}
  llvm.mlir.global external constant @"type:*sync.WaitGroup"() {addr_space = 0 : i32} : !llvm.ptr
  llvm.mlir.global external constant @"type:sync.WaitGroup"() {addr_space = 0 : i32} : !llvm.ptr
  llvm.mlir.global external @main.init$guard() {addr_space = 0 : i32, section = ".bss.marmot.noptr.main.init$guard"} : i8 {
    %0 = llvm.mlir.zero : i8
    llvm.return %0 : i8
  }
  llvm.mlir.global external @main.slots() {addr_space = 0 : i32} : !llvm.struct<(ptr, i64, i64)> {
    %0 = llvm.mlir.zero : !llvm.struct<(ptr, i64, i64)>
    llvm.return %0 : !llvm.struct<(ptr, i64, i64)>
  }
  llvm.func @"command-line-arguments.init"() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]], section = ".text.startup.command-line-arguments.init"} {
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
    llvm.call @fmt.init() : () -> ()
    llvm.call @sync.init() : () -> ()
    llvm.call @runtime.init() : () -> ()
    llvm.br ^bb2
  }
  llvm.mlir.global linkonce_odr constant @"type:string.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"type:*string.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.3e89801b52bf7f986e27b084"("*string") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:*string"() {addr_space = 0 : i32, go.init = "((i8;i8;a19:type:*string.gcdata(a31:go:str.3e89801b52bf7f986e27b084i7;)zi22;i8;i8;i14;)a11:type:string)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:string.uncommon"() {addr_space = 0 : i32, go.init = "(zzi0;i0;a12:type:*stringzz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.473287f8298dba7163a89790"("string") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:string"() {addr_space = 0 : i32, go.init = "(i16;i8;a18:type:string.gcdata(a31:go:str.473287f8298dba7163a89790i6;)a20:type:string.uncommoni24;i8;i8;i3;)"} : !llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>
  llvm.mlir.global linkonce_odr constant @"go:str.2f05d4b689d270cafb02285f"("bad") {addr_space = 0 : i32}
  llvm.mlir.global private constant @".box.0"() {addr_space = 0 : i32, go.init = "(a31:go:str.2f05d4b689d270cafb02285fi3;)"} : !llvm.struct<(ptr, i64)>
  llvm.mlir.global linkonce_odr constant @"type:*int.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.98a2a7450732e38715bc9b5e"("*int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:*int"() {addr_space = 0 : i32, go.init = "((i8;i8;a16:type:*int.gcdata(a31:go:str.98a2a7450732e38715bc9b5ei4;)zi22;i8;i8;i14;)a8:type:int)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:int.uncommon"() {addr_space = 0 : i32, go.init = "(zzi0;i0;a9:type:*intzz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.6da88c34ba124c41f977db66"("int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:int"() {addr_space = 0 : i32, go.init = "(i8;i0;z(a31:go:str.6da88c34ba124c41f977db66i3;)a17:type:int.uncommoni2;i8;i8;i7;)"} : !llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>
  llvm.mlir.global linkonce_odr constant @"go:str.dd7fa0eae46eb3b4b1955870"("[1048576]*main.node") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:*command-line-arguments.node.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.6fb51957a4d6bc662123867f"("*main.node") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.0d6e4079e36703ebd37c0072"("main") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:command-line-arguments.node.uncommon"() {addr_space = 0 : i32, go.init = "((a31:go:str.0d6e4079e36703ebd37c0072i4;)zi0;i0;a33:type:*command-line-arguments.nodezz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.954c9ead9e3160b661a976f2"("main.node") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.4c94485e0c21ae6c41ce1dfe"("v") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.f563fcd3fb8578799b80b370"("pad") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.a497be34ff8e886ff79b50ab"("[6]int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:[6]int"() {addr_space = 0 : i32, go.init = "((i48;i0;z(a31:go:str.a497be34ff8e886ff79b50abi6;)zi17;i8;i8;i6;)a8:type:inti6;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr, i64)>
  llvm.mlir.global linkonce_odr constant @"type:command-line-arguments.node.fields"() {addr_space = 0 : i32, go.init = "(((a31:go:str.4c94485e0c21ae6c41ce1dfei1;)za8:type:inti0;)((a31:go:str.f563fcd3fb8578799b80b370i3;)za11:type:[6]inti16;))"} : !llvm.array<2 x !llvm.struct<(!llvm.struct<(ptr, i64)>, !llvm.struct<(ptr, i64)>, ptr, i64)>>
  llvm.mlir.global weak_odr constant @"type:command-line-arguments.node"() {addr_space = 0 : i32, go.init = "((i56;i0;z(a31:go:str.954c9ead9e3160b661a976f2i9;)a41:type:command-line-arguments.node.uncommoni25;i8;i8;i7;)(a31:go:str.0d6e4079e36703ebd37c0072i4;)a39:type:command-line-arguments.node.fieldsi2;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, !llvm.struct<(ptr, i64)>, ptr, i64)>
  llvm.mlir.global weak_odr constant @"type:*command-line-arguments.node"() {addr_space = 0 : i32, go.init = "((i8;i8;a40:type:*command-line-arguments.node.gcdata(a31:go:str.6fb51957a4d6bc662123867fi10;)zi22;i8;i8;i14;)a32:type:command-line-arguments.node)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:[1048576]*command-line-arguments.node"() {addr_space = 0 : i32, go.init = "((i8388608;i8388608;z(a31:go:str.dd7fa0eae46eb3b4b1955870i19;)zi17;i8;i8;i6;)a33:type:*command-line-arguments.nodei1048576;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr, i64)>
  llvm.mlir.global linkonce_odr constant @"go:str.456f63681115c2078b9bf816"("[4]int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:[4]int"() {addr_space = 0 : i32, go.init = "((i32;i0;z(a31:go:str.456f63681115c2078b9bf816i6;)zi17;i8;i8;i6;)a8:type:inti4;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr, i64)>
  llvm.func internal @main.main$thunk1(%ctx: !llvm.ptr) attributes {no_unwind, no_inline, passthrough = [["disable-tail-calls", "true"], ["frame-pointer", "all"], "nooutline"]} {
    %v1 = llvm.getelementptr inbounds %ctx[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    %v2 = llvm.load %v1 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v3 = llvm.getelementptr inbounds %ctx[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.getelementptr inbounds %ctx[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    %v6 = llvm.load %v5 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v7 = llvm.mlir.addressof @main.worker : !llvm.ptr
    llvm.call @main.worker(%v2, %v4, %v6) {no_inline} : (i64, !llvm.ptr, !llvm.ptr) -> ()
    llvm.return
  }
  llvm.mlir.global linkonce_odr constant @"type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}.gcdata"() {addr_space = 0 : i32, go.init = "(i13;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.246ceb7beb5e7f3221de0d4c"("struct { F unsafe.Pointer; X0 int; X1 *int; X2 *sync.WaitGroup }") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.f67ab10ad4e4c53121b6a5fe"("F") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:unsafe.Pointer.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"type:*unsafe.Pointer.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.eac253cecfac616bfe7ae38a"("*unsafe.Pointer") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:*unsafe.Pointer"() {addr_space = 0 : i32, go.init = "((i8;i8;a27:type:*unsafe.Pointer.gcdata(a31:go:str.eac253cecfac616bfe7ae38ai15;)zi22;i8;i8;i14;)a19:type:unsafe.Pointer)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:unsafe.Pointer.uncommon"() {addr_space = 0 : i32, go.init = "(zzi0;i0;a20:type:*unsafe.Pointerzz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.b9d5a6050facf629fbca6c3f"("unsafe.Pointer") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:unsafe.Pointer"() {addr_space = 0 : i32, go.init = "(i8;i8;a26:type:unsafe.Pointer.gcdata(a31:go:str.b9d5a6050facf629fbca6c3fi14;)a28:type:unsafe.Pointer.uncommoni26;i8;i8;i15;)"} : !llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>
  llvm.mlir.global linkonce_odr constant @"go:str.1a60e15b3d720d95784ec7a0"("X0") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.ad667b78ba8ed0275868fcc1"("X1") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.9d1dca7a0105ab51bd0c13d3"("X2") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}.fields"() {addr_space = 0 : i32, go.init = "(((a31:go:str.f67ab10ad4e4c53121b6a5fei1;)za19:type:unsafe.Pointeri0;)((a31:go:str.1a60e15b3d720d95784ec7a0i2;)za8:type:inti16;)((a31:go:str.ad667b78ba8ed0275868fcc1i2;)za9:type:*inti32;)((a31:go:str.9d1dca7a0105ab51bd0c13d3i2;)za20:type:*sync.WaitGroupi48;))"} : !llvm.array<4 x !llvm.struct<(!llvm.struct<(ptr, i64)>, !llvm.struct<(ptr, i64)>, ptr, i64)>>
  llvm.mlir.global linkonce_odr constant @"type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}"() {addr_space = 0 : i32, go.init = "((i32;i32;a70:type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}.gcdata(a31:go:str.246ceb7beb5e7f3221de0d4ci64;)zi25;i8;i8;i6;)za70:type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}.fieldsi4;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, !llvm.struct<(ptr, i64)>, ptr, i64)>
  llvm.func @main.main() attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v76 = llvm.mlir.addressof @rt_card_table : !llvm.ptr
    %v75 = llvm.load %v76 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v126 = llvm.mlir.constant(1 : i64) : i64
    %v125 = llvm.alloca %v126 x !llvm.array<2 x !llvm.struct<(ptr, ptr)>> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v3 = llvm.mlir.addressof @"type:[1048576]*command-line-arguments.node" : !llvm.ptr
    %v4 = llvm.call @runtime.newobject(%v3) : (!llvm.ptr) -> !llvm.ptr
    %v5 = llvm.mlir.constant(1048576 : i64) : i64
    %v6 = llvm.mlir.constant(0 : i64) : i64
    %v7 = llvm.mlir.constant(1048576 : i64) : i64
    %v8 = llvm.icmp "ugt" %v7, %v5 : i64
    llvm.cond_br %v8 weights([1, 2000]), ^x1, ^x2
  ^x2:
    %v11 = llvm.sub %v7, %v6 : i64
    %v12 = llvm.sub %v5, %v6 : i64
    %v13 = llvm.getelementptr inbounds %v4[%v6] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
    %v14 = llvm.mlir.constant(0 : i64) : i64
    %v15 = llvm.icmp "eq" %v12, %v14 : i64
    %v16 = llvm.select %v15, %v4, %v13 : i1, !llvm.ptr
    %v17 = llvm.mlir.undef : !llvm.struct<(ptr, i64, i64)>
    %v18 = llvm.insertvalue %v16, %v17[0] : !llvm.struct<(ptr, i64, i64)>
    %v19 = llvm.insertvalue %v11, %v18[1] : !llvm.struct<(ptr, i64, i64)>
    %v20 = llvm.insertvalue %v12, %v19[2] : !llvm.struct<(ptr, i64, i64)>
    %v21 = llvm.mlir.addressof @main.slots : !llvm.ptr
    llvm.store %v20, %v21 {alignment = 8 : i64} : !llvm.struct<(ptr, i64, i64)>, !llvm.ptr
    %v22 = llvm.mlir.addressof @main.slots : !llvm.ptr
    %v23 = llvm.load %v22 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64)>
    %v24 = llvm.extractvalue %v23[1] : !llvm.struct<(ptr, i64, i64)>
    %v25 = llvm.mlir.constant(-1 : i64) : i64
    llvm.br ^bb1(%v25 : i64)
  ^bb1(%v1: i64):
    %v26 = llvm.mlir.constant(1 : i64) : i64
    %v27 = llvm.add %v1, %v26 : i64
    %v28 = llvm.icmp "slt" %v27, %v24 : i64
    llvm.cond_br %v28, ^bb2, ^bb3
  ^bb2:
    %v29 = llvm.mlir.addressof @main.slots : !llvm.ptr
    %v30 = llvm.load %v29 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64)>
    %v31 = llvm.mlir.addressof @"type:command-line-arguments.node" : !llvm.ptr
    %v32 = llvm.call @runtime.newobject(%v31) : (!llvm.ptr) -> !llvm.ptr
    %v33 = llvm.getelementptr inbounds %v32[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    llvm.store %v27, %v33 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v34 = llvm.extractvalue %v30[0] : !llvm.struct<(ptr, i64, i64)>
    %v35 = llvm.extractvalue %v30[1] : !llvm.struct<(ptr, i64, i64)>
    %v36 = llvm.icmp "uge" %v27, %v35 : i64
    llvm.cond_br %v36 weights([1, 2000]), ^x3, ^x4
  ^x4:
    %v39 = llvm.getelementptr inbounds %v34[%v27] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
    llvm.store %v32, %v39 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^bb1(%v27 : i64)
  ^bb3:
    %v40 = llvm.mlir.addressof @"type:sync.WaitGroup" : !llvm.ptr
    %v41 = llvm.call @runtime.newobject(%v40) : (!llvm.ptr) -> !llvm.ptr
    %v42 = llvm.mlir.addressof @"type:[4]int" : !llvm.ptr
    %v43 = llvm.call @runtime.newobject(%v42) : (!llvm.ptr) -> !llvm.ptr
    %v44 = llvm.mlir.constant(4 : i64) : i64
    %v45 = llvm.mlir.constant(0 : i64) : i64
    %v46 = llvm.mlir.constant(4 : i64) : i64
    %v47 = llvm.icmp "ugt" %v46, %v44 : i64
    llvm.cond_br %v47 weights([1, 2000]), ^x5, ^x6
  ^x6:
    %v50 = llvm.sub %v46, %v45 : i64
    %v51 = llvm.sub %v44, %v45 : i64
    %v52 = llvm.getelementptr inbounds %v43[%v45] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v53 = llvm.mlir.constant(0 : i64) : i64
    %v54 = llvm.icmp "eq" %v51, %v53 : i64
    %v55 = llvm.select %v54, %v43, %v52 : i1, !llvm.ptr
    %v56 = llvm.mlir.undef : !llvm.struct<(ptr, i64, i64)>
    %v57 = llvm.insertvalue %v55, %v56[0] : !llvm.struct<(ptr, i64, i64)>
    %v58 = llvm.insertvalue %v50, %v57[1] : !llvm.struct<(ptr, i64, i64)>
    %v59 = llvm.insertvalue %v51, %v58[2] : !llvm.struct<(ptr, i64, i64)>
    %v60 = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^bb4(%v60 : i64)
  ^bb4(%v2: i64):
    %v61 = llvm.mlir.constant(4 : i64) : i64
    %v62 = llvm.icmp "slt" %v2, %v61 : i64
    llvm.cond_br %v62, ^bb5, ^bb6
  ^bb5:
    %v63 = llvm.mlir.constant(1 : i64) : i64
    llvm.call @"sync.(*WaitGroup).Add"(%v41, %v63) : (!llvm.ptr, i64) -> ()
    %v64 = llvm.extractvalue %v59[0] : !llvm.struct<(ptr, i64, i64)>
    %v65 = llvm.extractvalue %v59[1] : !llvm.struct<(ptr, i64, i64)>
    %v66 = llvm.icmp "uge" %v2, %v65 : i64
    llvm.cond_br %v66 weights([1, 2000]), ^x7, ^x8
  ^x8:
    %v69 = llvm.getelementptr inbounds %v64[%v2] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v70 = llvm.mlir.addressof @"type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}" : !llvm.ptr
    %v71 = llvm.call @runtime.newobject(%v70) : (!llvm.ptr) -> !llvm.ptr
    %v72 = llvm.mlir.addressof @main.main$thunk1 : !llvm.ptr
    llvm.store %v72, %v71 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v73 = llvm.getelementptr inbounds %v71[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    llvm.store %v2, %v73 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v74 = llvm.getelementptr inbounds %v71[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    %v77 = llvm.ptrtoint %v74 : !llvm.ptr to i64
    %v78 = llvm.mlir.constant(9 : i64) : i64
    %v79 = llvm.lshr %v77, %v78 : i64
    %v80 = llvm.mlir.constant(134217727 : i64) : i64
    %v81 = llvm.and %v79, %v80 : i64
    %v82 = llvm.getelementptr %v75[%v81] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %v83 = llvm.load %v82 {alignment = 1 : i64} : !llvm.ptr -> i8
    %v84 = llvm.mlir.constant(0 : i8) : i8
    %v85 = llvm.icmp "ne" %v83, %v84 : i8
    llvm.cond_br %v85, ^x9, ^x10
  ^x9:
    %v86 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v86, %v82 {alignment = 1 : i64} : i8, !llvm.ptr
    llvm.br ^x10
  ^x10:
    llvm.store %v69, %v74 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v87 = llvm.getelementptr inbounds %v71[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, i64, ptr, ptr)>
    llvm.store %v41, %v87 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.call @runtime.newproc(%v71) : (!llvm.ptr) -> ()
    %v88 = llvm.mlir.constant(1 : i64) : i64
    %v89 = llvm.add %v2, %v88 : i64
    llvm.br ^bb4(%v89 : i64)
  ^bb6:
    llvm.call @"sync.(*WaitGroup).Wait"(%v41) : (!llvm.ptr) -> ()
    %v90 = llvm.extractvalue %v59[0] : !llvm.struct<(ptr, i64, i64)>
    %v91 = llvm.extractvalue %v59[1] : !llvm.struct<(ptr, i64, i64)>
    %v92 = llvm.mlir.constant(0 : i64) : i64
    %v93 = llvm.icmp "uge" %v92, %v91 : i64
    llvm.cond_br %v93 weights([1, 2000]), ^x11, ^x12
  ^x12:
    %v96 = llvm.getelementptr inbounds %v90[%v92] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v97 = llvm.load %v96 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v98 = llvm.extractvalue %v59[0] : !llvm.struct<(ptr, i64, i64)>
    %v99 = llvm.extractvalue %v59[1] : !llvm.struct<(ptr, i64, i64)>
    %v100 = llvm.mlir.constant(1 : i64) : i64
    %v101 = llvm.icmp "uge" %v100, %v99 : i64
    llvm.cond_br %v101 weights([1, 2000]), ^x13, ^x14
  ^x14:
    %v104 = llvm.getelementptr inbounds %v98[%v100] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v105 = llvm.load %v104 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v106 = llvm.add %v97, %v105 : i64
    %v107 = llvm.extractvalue %v59[0] : !llvm.struct<(ptr, i64, i64)>
    %v108 = llvm.extractvalue %v59[1] : !llvm.struct<(ptr, i64, i64)>
    %v109 = llvm.mlir.constant(2 : i64) : i64
    %v110 = llvm.icmp "uge" %v109, %v108 : i64
    llvm.cond_br %v110 weights([1, 2000]), ^x15, ^x16
  ^x16:
    %v113 = llvm.getelementptr inbounds %v107[%v109] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v114 = llvm.load %v113 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v115 = llvm.add %v106, %v114 : i64
    %v116 = llvm.extractvalue %v59[0] : !llvm.struct<(ptr, i64, i64)>
    %v117 = llvm.extractvalue %v59[1] : !llvm.struct<(ptr, i64, i64)>
    %v118 = llvm.mlir.constant(3 : i64) : i64
    %v119 = llvm.icmp "uge" %v118, %v117 : i64
    llvm.cond_br %v119 weights([1, 2000]), ^x17, ^x18
  ^x18:
    %v122 = llvm.getelementptr inbounds %v116[%v118] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v123 = llvm.load %v122 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v124 = llvm.add %v115, %v123 : i64
    %v127 = llvm.mlir.zero : !llvm.array<2 x !llvm.struct<(ptr, ptr)>>
    llvm.store %v127, %v125 {alignment = 8 : i64} : !llvm.array<2 x !llvm.struct<(ptr, ptr)>>, !llvm.ptr
    %v128 = llvm.mlir.constant(2 : i64) : i64
    %v129 = llvm.mlir.constant(0 : i64) : i64
    %v130 = llvm.getelementptr inbounds %v125[%v129] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, ptr)>
    %v131 = llvm.mlir.addressof @"type:string" : !llvm.ptr
    %v132 = llvm.mlir.addressof @".box.0" : !llvm.ptr
    %v133 = llvm.mlir.undef : !llvm.struct<(ptr, ptr)>
    %v134 = llvm.insertvalue %v131, %v133[0] : !llvm.struct<(ptr, ptr)>
    %v135 = llvm.insertvalue %v132, %v134[1] : !llvm.struct<(ptr, ptr)>
    llvm.store %v135, %v130 {alignment = 8 : i64, go.unsafe} : !llvm.struct<(ptr, ptr)>, !llvm.ptr
    %v136 = llvm.mlir.constant(2 : i64) : i64
    %v137 = llvm.mlir.constant(1 : i64) : i64
    %v138 = llvm.getelementptr inbounds %v125[%v137] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, ptr)>
    %v139 = llvm.mlir.addressof @"type:int" : !llvm.ptr
    %v140 = llvm.call @runtime.convT64(%v124) : (i64) -> !llvm.ptr
    %v141 = llvm.mlir.undef : !llvm.struct<(ptr, ptr)>
    %v142 = llvm.insertvalue %v139, %v141[0] : !llvm.struct<(ptr, ptr)>
    %v143 = llvm.insertvalue %v140, %v142[1] : !llvm.struct<(ptr, ptr)>
    llvm.store %v143, %v138 {alignment = 8 : i64, go.unsafe} : !llvm.struct<(ptr, ptr)>, !llvm.ptr
    %v144 = llvm.mlir.constant(2 : i64) : i64
    %v145 = llvm.mlir.constant(0 : i64) : i64
    %v146 = llvm.sub %v144, %v145 : i64
    %v147 = llvm.sub %v144, %v145 : i64
    %v148 = llvm.getelementptr inbounds %v125[%v145] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, ptr)>
    %v149 = llvm.mlir.constant(0 : i64) : i64
    %v150 = llvm.icmp "eq" %v147, %v149 : i64
    %v151 = llvm.select %v150, %v125, %v148 : i1, !llvm.ptr
    %v152 = llvm.mlir.undef : !llvm.struct<(ptr, i64, i64)>
    %v153 = llvm.insertvalue %v151, %v152[0] : !llvm.struct<(ptr, i64, i64)>
    %v154 = llvm.insertvalue %v146, %v153[1] : !llvm.struct<(ptr, i64, i64)>
    %v155 = llvm.insertvalue %v147, %v154[2] : !llvm.struct<(ptr, i64, i64)>
    %v156 = llvm.call @fmt.Println(%v155) : (!llvm.struct<(ptr, i64, i64)>) -> !llvm.struct<(i64, !llvm.struct<(ptr, ptr)>)>
    llvm.return
  ^x1:
    %v9 = llvm.mlir.constant(1 : i64) : i64
    %v10 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v9, %v7, %v10, %v5) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x3:
    %v37 = llvm.mlir.constant(0 : i64) : i64
    %v38 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v37, %v27, %v38, %v35) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x5:
    %v48 = llvm.mlir.constant(1 : i64) : i64
    %v49 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v48, %v46, %v49, %v44) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x7:
    %v67 = llvm.mlir.constant(0 : i64) : i64
    %v68 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v67, %v2, %v68, %v65) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x11:
    %v94 = llvm.mlir.constant(0 : i64) : i64
    %v95 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v94, %v92, %v95, %v91) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x13:
    %v102 = llvm.mlir.constant(0 : i64) : i64
    %v103 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v102, %v100, %v103, %v99) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x15:
    %v111 = llvm.mlir.constant(0 : i64) : i64
    %v112 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v111, %v109, %v112, %v108) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x17:
    %v120 = llvm.mlir.constant(0 : i64) : i64
    %v121 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v120, %v118, %v121, %v117) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  }
  llvm.func @main.move(%a0: i64, %a1: !llvm.ptr, %a2: !llvm.ptr) attributes {no_unwind, no_inline, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.mlir.addressof @main.slots : !llvm.ptr
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64)>
    %v3 = llvm.extractvalue %v2[0] : !llvm.struct<(ptr, i64, i64)>
    %v4 = llvm.extractvalue %v2[1] : !llvm.struct<(ptr, i64, i64)>
    %v5 = llvm.icmp "uge" %a0, %v4 : i64
    llvm.cond_br %v5 weights([1, 2000]), ^x1, ^x2
  ^x2:
    %v8 = llvm.getelementptr inbounds %v3[%a0] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
    %v9 = llvm.load %v8 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.call @main.set(%a1, %a2, %v9) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> ()
    %v10 = llvm.mlir.addressof @main.slots : !llvm.ptr
    %v11 = llvm.load %v10 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64)>
    %v12 = llvm.mlir.addressof @"type:command-line-arguments.node" : !llvm.ptr
    %v13 = llvm.call @runtime.newobject(%v12) : (!llvm.ptr) -> !llvm.ptr
    %v14 = llvm.getelementptr inbounds %v13[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    %v15 = llvm.mlir.zero : !llvm.ptr
    %v16 = llvm.icmp "eq" %v9, %v15 : !llvm.ptr
    llvm.cond_br %v16 weights([1, 2000]), ^x3, ^x4
  ^x4:
    %v17 = llvm.getelementptr inbounds %v9[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    %v18 = llvm.load %v17 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    llvm.store %v18, %v14 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v19 = llvm.extractvalue %v11[0] : !llvm.struct<(ptr, i64, i64)>
    %v20 = llvm.extractvalue %v11[1] : !llvm.struct<(ptr, i64, i64)>
    %v21 = llvm.icmp "uge" %a0, %v20 : i64
    llvm.cond_br %v21 weights([1, 2000]), ^x5, ^x6
  ^x6:
    %v24 = llvm.getelementptr inbounds %v19[%a0] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
    llvm.store %v13, %v24 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.return
  ^x1:
    %v6 = llvm.mlir.constant(0 : i64) : i64
    %v7 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v6, %a0, %v7, %v4) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x3:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  ^x5:
    %v22 = llvm.mlir.constant(0 : i64) : i64
    %v23 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v22, %a0, %v23, %v20) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  }
  llvm.func @main.set(%a0: !llvm.ptr, %a1: !llvm.ptr, %a2: !llvm.ptr) attributes {no_unwind, no_inline, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v11 = llvm.mlir.addressof @rt_card_table : !llvm.ptr
    %v10 = llvm.load %v11 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.mlir.zero : !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    llvm.store %v3, %v1 {alignment = 8 : i64} : !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>, !llvm.ptr
    %v4 = llvm.getelementptr inbounds %v1[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    llvm.store %a1, %v4 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v5 = llvm.getelementptr inbounds %v1[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    llvm.store %a2, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v6 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v7 = llvm.mlir.zero : !llvm.ptr
    %v8 = llvm.icmp "eq" %a0, %v7 : !llvm.ptr
    llvm.cond_br %v8 weights([1, 2000]), ^x1, ^x2
  ^x2:
    %v9 = llvm.getelementptr inbounds %a0[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v12 = llvm.ptrtoint %v9 : !llvm.ptr to i64
    %v13 = llvm.mlir.constant(9 : i64) : i64
    %v14 = llvm.lshr %v12, %v13 : i64
    %v15 = llvm.mlir.constant(134217727 : i64) : i64
    %v16 = llvm.and %v14, %v15 : i64
    %v17 = llvm.getelementptr %v10[%v16] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %v18 = llvm.load %v17 {alignment = 1 : i64} : !llvm.ptr -> i8
    %v19 = llvm.mlir.constant(0 : i8) : i8
    %v20 = llvm.icmp "ne" %v18, %v19 : i8
    llvm.cond_br %v20, ^x3, ^x4
  ^x3:
    %v21 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v21, %v17 {alignment = 1 : i64} : i8, !llvm.ptr
    llvm.br ^x4
  ^x4:
    %v22 = llvm.getelementptr inbounds %a0[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v23 = llvm.ptrtoint %v22 : !llvm.ptr to i64
    %v24 = llvm.mlir.constant(9 : i64) : i64
    %v25 = llvm.lshr %v23, %v24 : i64
    %v26 = llvm.mlir.constant(134217727 : i64) : i64
    %v27 = llvm.and %v25, %v26 : i64
    %v28 = llvm.getelementptr %v10[%v27] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %v29 = llvm.load %v28 {alignment = 1 : i64} : !llvm.ptr -> i8
    %v30 = llvm.mlir.constant(0 : i8) : i8
    %v31 = llvm.icmp "ne" %v29, %v30 : i8
    llvm.cond_br %v31, ^x5, ^x6
  ^x5:
    %v32 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v32, %v28 {alignment = 1 : i64} : i8, !llvm.ptr
    llvm.br ^x6
  ^x6:
    llvm.store %v6, %a0 {alignment = 8 : i64} : !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>, !llvm.ptr
    llvm.return
  ^x1:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  }
  llvm.func internal @main.worker$opendefer1(%ctx: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v1 = llvm.getelementptr inbounds %ctx[8] : (!llvm.ptr) -> !llvm.ptr, i8
    %v2 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v3 = llvm.getelementptr inbounds %ctx[16] : (!llvm.ptr) -> !llvm.ptr, i8
    %v4 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v5 = llvm.load %v2 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v6 = llvm.mlir.constant(1 : i8) : i8
    %v7 = llvm.and %v5, %v6 : i8
    %v8 = llvm.mlir.constant(0 : i8) : i8
    %v9 = llvm.icmp "ne" %v7, %v8 : i8
    llvm.cond_br %v9, ^x1, ^x2
  ^x1:
    %v10 = llvm.mlir.constant(-2 : i8) : i8
    %v11 = llvm.and %v5, %v10 : i8
    llvm.store %v11, %v2 {alignment = 8 : i64} : i8, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v2[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, ptr)>
    %v13 = llvm.load %v12 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v14 = llvm.mlir.addressof @"sync.(*WaitGroup).Done" : !llvm.ptr
    llvm.call @"sync.(*WaitGroup).Done"(%v13) : (!llvm.ptr) -> ()
    llvm.return
  ^x2:
    llvm.return
  }
  llvm.mlir.global linkonce_odr constant @"go:str.beb81c36dd269dd9623de7b7"("[4096]main.pair") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:command-line-arguments.pair.gcdata"() {addr_space = 0 : i32, go.init = "(i1;i0;i0;i64;)"} : !llvm.array<4 x i8>
  llvm.mlir.global linkonce_odr constant @"type:*command-line-arguments.pair.gcdata"() {addr_space = 0 : i32, go.init = "(i1;)"} : !llvm.array<1 x i8>
  llvm.mlir.global linkonce_odr constant @"go:str.fb248088a18db08a7fe16f7e"("*main.pair") {addr_space = 0 : i32}
  llvm.mlir.global weak_odr constant @"type:*command-line-arguments.pair"() {addr_space = 0 : i32, go.init = "((i8;i8;a40:type:*command-line-arguments.pair.gcdata(a31:go:str.fb248088a18db08a7fe16f7ei10;)zi22;i8;i8;i14;)a32:type:command-line-arguments.pair)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr)>
  llvm.mlir.global linkonce_odr constant @"type:command-line-arguments.pair.uncommon"() {addr_space = 0 : i32, go.init = "((a31:go:str.0d6e4079e36703ebd37c0072i4;)zi0;i0;a33:type:*command-line-arguments.pairzz)"} : !llvm.struct<(!llvm.struct<(ptr, i64)>, ptr, i32, i32, ptr, ptr, ptr)>
  llvm.mlir.global linkonce_odr constant @"go:str.cb01e165d88512b354b066dd"("main.pair") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.ca978112ca1bbdcafac231b3"("a") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"go:str.bd1c7453c517bbbcf5fb2aba"("[29]int") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:[29]int"() {addr_space = 0 : i32, go.init = "((i232;i0;z(a31:go:str.bd1c7453c517bbbcf5fb2abai7;)zi17;i8;i8;i6;)a8:type:inti29;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr, i64)>
  llvm.mlir.global linkonce_odr constant @"go:str.3e23e8160039594a33894f65"("b") {addr_space = 0 : i32}
  llvm.mlir.global linkonce_odr constant @"type:command-line-arguments.pair.fields"() {addr_space = 0 : i32, go.init = "(((a31:go:str.ca978112ca1bbdcafac231b3i1;)za33:type:*command-line-arguments.nodei0;)((a31:go:str.f563fcd3fb8578799b80b370i3;)za12:type:[29]inti16;)((a31:go:str.3e23e8160039594a33894f65i1;)za33:type:*command-line-arguments.nodei480;))"} : !llvm.array<3 x !llvm.struct<(!llvm.struct<(ptr, i64)>, !llvm.struct<(ptr, i64)>, ptr, i64)>>
  llvm.mlir.global weak_odr constant @"type:command-line-arguments.pair"() {addr_space = 0 : i32, go.init = "((i248;i248;a39:type:command-line-arguments.pair.gcdata(a31:go:str.cb01e165d88512b354b066ddi9;)a41:type:command-line-arguments.pair.uncommoni25;i8;i8;i7;)(a31:go:str.0d6e4079e36703ebd37c0072i4;)a39:type:command-line-arguments.pair.fieldsi3;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, !llvm.struct<(ptr, i64)>, ptr, i64)>
  llvm.mlir.global linkonce_odr constant @"type:[4096]command-line-arguments.pair"() {addr_space = 0 : i32, go.init = "((i1015808;i1015808;z(a31:go:str.beb81c36dd269dd9623de7b7i15;)zi17;i8;i8;i6;)a32:type:command-line-arguments.pairi4096;)"} : !llvm.struct<(!llvm.struct<(i64, i64, ptr, !llvm.struct<(ptr, i64)>, ptr, i8, i8, i8, i8)>, ptr, i64)>
  llvm.func @main.worker(%a0: i64, %a1: !llvm.ptr, %a2: !llvm.ptr) attributes {no_unwind, passthrough = [["frame-pointer", "non-leaf"]]} {
    %v2 = llvm.mlir.constant(1 : i64) : i64
    %v1 = llvm.alloca %v2 x !llvm.struct<(i8, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v4 = llvm.mlir.constant(1 : i64) : i64
    %v3 = llvm.alloca %v4 x !llvm.struct<(ptr, ptr, ptr, i8, i8)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v6 = llvm.mlir.constant(1 : i64) : i64
    %v5 = llvm.alloca %v6 x !llvm.struct<(ptr, ptr, ptr)> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v8 = llvm.mlir.constant(1 : i64) : i64
    %v7 = llvm.alloca %v8 x !llvm.ptr {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v54 = llvm.mlir.constant(1 : i64) : i64
    %v53 = llvm.alloca %v54 x !llvm.array<4096 x i64> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %v9 = llvm.mlir.constant(0 : i8) : i8
    llvm.store %v9, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v10 = llvm.mlir.addressof @main.worker$opendefer1 : !llvm.ptr
    llvm.store %v10, %v5 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v11 = llvm.getelementptr inbounds %v5[8] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v1, %v11 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v12 = llvm.getelementptr inbounds %v5[16] : (!llvm.ptr) -> !llvm.ptr, i8
    llvm.store %v3, %v12 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v18 = llvm.getelementptr inbounds %v1[0, 1] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i8, ptr)>
    llvm.store %a2, %v18 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v19 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v20 = llvm.mlir.constant(1 : i8) : i8
    %v21 = llvm.or %v19, %v20 : i8
    llvm.store %v21, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    %v22 = llvm.mlir.constant(0 : i8) : i8
    %v23 = llvm.icmp "eq" %v19, %v22 : i8
    llvm.cond_br %v23, ^x1, ^x2
  ^x1:
    %v24 = llvm.call @runtime.getg() : () -> !llvm.ptr
    llvm.store %v24, %v7 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    %v25 = llvm.getelementptr inbounds %v24[48] : (!llvm.ptr) -> !llvm.ptr, i8
    %v26 = llvm.load %v25 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v27 = llvm.mlir.constant(0 : i8) : i8
    %v28 = llvm.mlir.constant(0 : i8) : i8
    %v29 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v30 = llvm.insertvalue %v26, %v29[0] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v31 = llvm.insertvalue %v5, %v30[1] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v32 = llvm.insertvalue %v1, %v31[2] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v33 = llvm.insertvalue %v27, %v32[3] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    %v34 = llvm.insertvalue %v28, %v33[4] : !llvm.struct<(ptr, ptr, ptr, i8, i8)>
    llvm.store %v34, %v3 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, ptr, i8, i8)>, !llvm.ptr
    llvm.store %v3, %v25 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x2
  ^x2:
    %v35 = llvm.mlir.addressof @"type:[4096]command-line-arguments.pair" : !llvm.ptr
    %v36 = llvm.call @runtime.newobject(%v35) : (!llvm.ptr) -> !llvm.ptr
    %v37 = llvm.mlir.constant(4096 : i64) : i64
    %v38 = llvm.mlir.constant(0 : i64) : i64
    %v39 = llvm.mlir.constant(4096 : i64) : i64
    %v40 = llvm.icmp "ugt" %v39, %v37 : i64
    llvm.cond_br %v40 weights([1, 2000]), ^x3, ^x4
  ^x4:
    %v43 = llvm.sub %v39, %v38 : i64
    %v44 = llvm.sub %v37, %v38 : i64
    %v45 = llvm.getelementptr inbounds %v36[%v38] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v46 = llvm.mlir.constant(0 : i64) : i64
    %v47 = llvm.icmp "eq" %v44, %v46 : i64
    %v48 = llvm.select %v47, %v36, %v45 : i1, !llvm.ptr
    %v49 = llvm.mlir.undef : !llvm.struct<(ptr, i64, i64)>
    %v50 = llvm.insertvalue %v48, %v49[0] : !llvm.struct<(ptr, i64, i64)>
    %v51 = llvm.insertvalue %v43, %v50[1] : !llvm.struct<(ptr, i64, i64)>
    %v52 = llvm.insertvalue %v44, %v51[2] : !llvm.struct<(ptr, i64, i64)>
    %v55 = llvm.mlir.constant(32768 : i64) : i64
    %v56 = llvm.mlir.constant(0 : i8) : i8
    "llvm.intr.memset"(%v53, %v56, %v55) <{isVolatile = false}> : (!llvm.ptr, i8, i64) -> ()
    %v57 = llvm.mlir.constant(4096 : i64) : i64
    %v58 = llvm.mlir.constant(0 : i64) : i64
    %v59 = llvm.mlir.constant(4096 : i64) : i64
    %v60 = llvm.icmp "ugt" %v59, %v57 : i64
    llvm.cond_br %v60 weights([1, 2000]), ^x5, ^x6
  ^x6:
    %v63 = llvm.sub %v59, %v58 : i64
    %v64 = llvm.sub %v57, %v58 : i64
    %v65 = llvm.getelementptr inbounds %v53[%v58] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v66 = llvm.mlir.constant(0 : i64) : i64
    %v67 = llvm.icmp "eq" %v64, %v66 : i64
    %v68 = llvm.select %v67, %v53, %v65 : i1, !llvm.ptr
    %v69 = llvm.mlir.undef : !llvm.struct<(ptr, i64, i64)>
    %v70 = llvm.insertvalue %v68, %v69[0] : !llvm.struct<(ptr, i64, i64)>
    %v71 = llvm.insertvalue %v63, %v70[1] : !llvm.struct<(ptr, i64, i64)>
    %v72 = llvm.insertvalue %v64, %v71[2] : !llvm.struct<(ptr, i64, i64)>
    %v73 = llvm.mlir.addressof @"type:command-line-arguments.node" : !llvm.ptr
    %v74 = llvm.call @runtime.newobject(%v73) : (!llvm.ptr) -> !llvm.ptr
    %v75 = llvm.getelementptr inbounds %v74[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    %v76 = llvm.mlir.constant(-1 : i64) : i64
    llvm.store %v76, %v75 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v77 = llvm.mlir.constant(7919 : i64) : i64
    %v78 = llvm.mul %a0, %v77 : i64
    %v79 = llvm.mlir.constant(12345 : i64) : i64
    %v80 = llvm.add %v79, %v78 : i64
    %v81 = llvm.trunc %v80 : i64 to i32
    %v82 = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^bb2(%v81, %v82 : i32, i64)
  ^bb2(%v13: i32, %v14: i64):
    %v83 = llvm.mlir.constant(400 : i64) : i64
    %v84 = llvm.icmp "slt" %v14, %v83 : i64
    llvm.cond_br %v84, ^bb3, ^bb4
  ^bb3:
    %v85 = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^bb5(%v13, %v85 : i32, i64)
  ^bb5(%v15: i32, %v16: i64):
    %v86 = llvm.mlir.constant(4096 : i64) : i64
    %v87 = llvm.icmp "slt" %v16, %v86 : i64
    llvm.cond_br %v87, ^bb6, ^bb7
  ^bb6:
    %v88 = llvm.mlir.constant(13 : i64) : i64
    %v89 = llvm.mlir.constant(13 : i32) : i32
    %v90 = llvm.shl %v15, %v89 : i32
    %v91 = llvm.xor %v15, %v90 : i32
    %v92 = llvm.mlir.constant(17 : i64) : i64
    %v93 = llvm.mlir.constant(17 : i32) : i32
    %v94 = llvm.lshr %v91, %v93 : i32
    %v95 = llvm.xor %v91, %v94 : i32
    %v96 = llvm.mlir.constant(5 : i64) : i64
    %v97 = llvm.mlir.constant(5 : i32) : i32
    %v98 = llvm.shl %v95, %v97 : i32
    %v99 = llvm.xor %v95, %v98 : i32
    %v100 = llvm.mlir.constant(262144 : i32) : i32
    %v101 = llvm.urem %v99, %v100 : i32
    %v102 = llvm.zext %v101 : i32 to i64
    %v103 = llvm.mlir.constant(4 : i64) : i64
    %v104 = llvm.mul %v102, %v103 : i64
    %v105 = llvm.add %v104, %a0 : i64
    %v106 = llvm.mlir.addressof @main.slots : !llvm.ptr
    %v107 = llvm.load %v106 {alignment = 8 : i64} : !llvm.ptr -> !llvm.struct<(ptr, i64, i64)>
    %v108 = llvm.extractvalue %v107[0] : !llvm.struct<(ptr, i64, i64)>
    %v109 = llvm.extractvalue %v107[1] : !llvm.struct<(ptr, i64, i64)>
    %v110 = llvm.icmp "uge" %v105, %v109 : i64
    llvm.cond_br %v110 weights([1, 2000]), ^x7, ^x8
  ^x8:
    %v113 = llvm.getelementptr inbounds %v108[%v105] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr
    %v114 = llvm.load %v113 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v115 = llvm.mlir.zero : !llvm.ptr
    %v116 = llvm.icmp "eq" %v114, %v115 : !llvm.ptr
    llvm.cond_br %v116 weights([1, 2000]), ^x9, ^x10
  ^x10:
    %v117 = llvm.getelementptr inbounds %v114[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    %v118 = llvm.load %v117 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v119 = llvm.extractvalue %v72[0] : !llvm.struct<(ptr, i64, i64)>
    %v120 = llvm.extractvalue %v72[1] : !llvm.struct<(ptr, i64, i64)>
    %v121 = llvm.icmp "uge" %v16, %v120 : i64
    llvm.cond_br %v121 weights([1, 2000]), ^x11, ^x12
  ^x12:
    %v124 = llvm.getelementptr inbounds %v119[%v16] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    llvm.store %v118, %v124 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    %v125 = llvm.extractvalue %v52[0] : !llvm.struct<(ptr, i64, i64)>
    %v126 = llvm.extractvalue %v52[1] : !llvm.struct<(ptr, i64, i64)>
    %v127 = llvm.icmp "uge" %v16, %v126 : i64
    llvm.cond_br %v127 weights([1, 2000]), ^x13, ^x14
  ^x14:
    %v130 = llvm.getelementptr inbounds %v125[%v16] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    llvm.call @main.move(%v105, %v130, %v74) : (i64, !llvm.ptr, !llvm.ptr) -> ()
    %v131 = llvm.mlir.constant(8 : i64) : i64
    %v132 = llvm.add %v16, %v131 : i64
    llvm.br ^bb5(%v99, %v132 : i32, i64)
  ^bb7:
    %v133 = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^bb8(%v133 : i64)
  ^bb8(%v17: i64):
    %v134 = llvm.mlir.constant(4096 : i64) : i64
    %v135 = llvm.icmp "slt" %v17, %v134 : i64
    llvm.cond_br %v135, ^bb9, ^bb10
  ^bb9:
    %v136 = llvm.extractvalue %v52[0] : !llvm.struct<(ptr, i64, i64)>
    %v137 = llvm.extractvalue %v52[1] : !llvm.struct<(ptr, i64, i64)>
    %v138 = llvm.icmp "uge" %v17, %v137 : i64
    llvm.cond_br %v138 weights([1, 2000]), ^x15, ^x16
  ^x16:
    %v141 = llvm.getelementptr inbounds %v136[%v17] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v142 = llvm.getelementptr inbounds %v141[0, 2] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v143 = llvm.load %v142 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v144 = llvm.mlir.zero : !llvm.ptr
    %v145 = llvm.icmp "eq" %v143, %v144 : !llvm.ptr
    llvm.cond_br %v145 weights([1, 2000]), ^x17, ^x18
  ^x18:
    %v146 = llvm.getelementptr inbounds %v143[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(i64, !llvm.array<6 x i64>)>
    %v147 = llvm.load %v146 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v148 = llvm.extractvalue %v72[0] : !llvm.struct<(ptr, i64, i64)>
    %v149 = llvm.extractvalue %v72[1] : !llvm.struct<(ptr, i64, i64)>
    %v150 = llvm.icmp "uge" %v17, %v149 : i64
    llvm.cond_br %v150 weights([1, 2000]), ^x19, ^x20
  ^x20:
    %v153 = llvm.getelementptr inbounds %v148[%v17] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %v154 = llvm.load %v153 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v155 = llvm.icmp "eq" %v147, %v154 : i64
    %v156 = llvm.mlir.constant(true) : i1
    %v157 = llvm.xor %v155, %v156 : i1
    llvm.cond_br %v157, ^bb11, ^bb13
  ^bb11:
    %v158 = llvm.mlir.zero : !llvm.ptr
    %v159 = llvm.icmp "eq" %a1, %v158 : !llvm.ptr
    llvm.cond_br %v159 weights([1, 2000]), ^x21, ^x22
  ^x22:
    %v160 = llvm.load %a1 {alignment = 8 : i64, go.unsafe} : !llvm.ptr -> i64
    %v161 = llvm.mlir.constant(1 : i64) : i64
    %v162 = llvm.add %v160, %v161 : i64
    %v163 = llvm.mlir.zero : !llvm.ptr
    %v164 = llvm.icmp "eq" %a1, %v163 : !llvm.ptr
    llvm.cond_br %v164 weights([1, 2000]), ^x23, ^x24
  ^x24:
    llvm.store %v162, %a1 {alignment = 8 : i64, go.unsafe} : i64, !llvm.ptr
    llvm.br ^bb12
  ^bb12:
    %v165 = llvm.mlir.constant(8 : i64) : i64
    %v166 = llvm.add %v17, %v165 : i64
    llvm.br ^bb8(%v166 : i64)
  ^bb13:
    %v167 = llvm.extractvalue %v52[0] : !llvm.struct<(ptr, i64, i64)>
    %v168 = llvm.extractvalue %v52[1] : !llvm.struct<(ptr, i64, i64)>
    %v169 = llvm.icmp "uge" %v17, %v168 : i64
    llvm.cond_br %v169 weights([1, 2000]), ^x25, ^x26
  ^x26:
    %v172 = llvm.getelementptr inbounds %v167[%v17] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v173 = llvm.getelementptr inbounds %v172[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.struct<(ptr, !llvm.array<29 x i64>, ptr)>
    %v174 = llvm.load %v173 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v175 = llvm.icmp "eq" %v174, %v74 : !llvm.ptr
    %v176 = llvm.mlir.constant(true) : i1
    %v177 = llvm.xor %v175, %v176 : i1
    llvm.cond_br %v177, ^bb11, ^bb12
  ^bb10:
    %v178 = llvm.mlir.constant(1 : i64) : i64
    %v179 = llvm.add %v14, %v178 : i64
    llvm.br ^bb2(%v15, %v179 : i32, i64)
  ^bb4:
    %v180 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v181 = llvm.mlir.constant(0 : i8) : i8
    %v182 = llvm.icmp "ne" %v180, %v181 : i8
    llvm.cond_br %v182, ^x27, ^x28
  ^x27:
    %v183 = llvm.load %v1 {alignment = 8 : i64} : !llvm.ptr -> i8
    %v184 = llvm.mlir.constant(1 : i8) : i8
    %v185 = llvm.mlir.constant(-2 : i8) : i8
    %v186 = llvm.and %v183, %v185 : i8
    llvm.store %v186, %v1 {alignment = 8 : i64} : i8, !llvm.ptr
    llvm.call @"sync.(*WaitGroup).Done"(%a2) : (!llvm.ptr) -> ()
    %v187 = llvm.load %v7 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v188 = llvm.getelementptr inbounds %v187[48] : (!llvm.ptr) -> !llvm.ptr, i8
    %v189 = llvm.load %v188 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    %v190 = llvm.icmp "eq" %v189, %v3 : !llvm.ptr
    llvm.cond_br %v190 weights([2000, 1]), ^x29, ^x30
  ^x29:
    %v191 = llvm.load %v3 {alignment = 8 : i64} : !llvm.ptr -> !llvm.ptr
    llvm.store %v191, %v188 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr
    llvm.br ^x31
  ^x30:
    llvm.call @runtime.deferreturn(%v1) : (!llvm.ptr) -> ()
    llvm.br ^x31
  ^x31:
    llvm.br ^x28
  ^x28:
    llvm.return
  ^bb1:
    llvm.return
  ^x3:
    %v41 = llvm.mlir.constant(1 : i64) : i64
    %v42 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v41, %v39, %v42, %v37) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x5:
    %v61 = llvm.mlir.constant(1 : i64) : i64
    %v62 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v61, %v59, %v62, %v57) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x7:
    %v111 = llvm.mlir.constant(0 : i64) : i64
    %v112 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v111, %v105, %v112, %v109) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x9:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  ^x11:
    %v122 = llvm.mlir.constant(0 : i64) : i64
    %v123 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v122, %v16, %v123, %v120) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x13:
    %v128 = llvm.mlir.constant(0 : i64) : i64
    %v129 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v128, %v16, %v129, %v126) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x15:
    %v139 = llvm.mlir.constant(0 : i64) : i64
    %v140 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v139, %v17, %v140, %v137) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x17:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  ^x19:
    %v151 = llvm.mlir.constant(0 : i64) : i64
    %v152 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v151, %v17, %v152, %v149) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  ^x21:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  ^x23:
    llvm.call @runtime.panicnil() : () -> ()
    llvm.unreachable
  ^x25:
    %v170 = llvm.mlir.constant(0 : i64) : i64
    %v171 = llvm.mlir.constant(true) : i1
    llvm.call @runtime.panicBounds(%v170, %v17, %v171, %v168) : (i64, i64, i1, i64) -> ()
    llvm.unreachable
  }
  llvm.mlir.global internal constant @marmot.tlink.0() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:*string" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.1() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:*int" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.2() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:[6]int" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.3() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:*command-line-arguments.node" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.4() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:[1048576]*command-line-arguments.node" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.5() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:[4]int" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.6() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:*unsafe.Pointer" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.7() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:struct{F unsafe.Pointer;X0 int;X1 *int;X2 *sync.WaitGroup}" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.8() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:*command-line-arguments.pair" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.9() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:[29]int" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global internal constant @marmot.tlink.10() {addr_space = 0 : i32, alignment = 8 : i64, section = "marmot_tlinks"} : !llvm.ptr {
    %c1 = llvm.mlir.addressof @"type:[4096]command-line-arguments.pair" : !llvm.ptr
    llvm.return %c1 : !llvm.ptr
  }
  llvm.mlir.global appending @llvm.compiler.used() {addr_space = 0 : i32, section = "llvm.metadata"} : !llvm.array<11 x ptr> {
    %c1 = llvm.mlir.addressof @marmot.tlink.0 : !llvm.ptr
    %c2 = llvm.mlir.addressof @marmot.tlink.1 : !llvm.ptr
    %c3 = llvm.mlir.addressof @marmot.tlink.2 : !llvm.ptr
    %c4 = llvm.mlir.addressof @marmot.tlink.3 : !llvm.ptr
    %c5 = llvm.mlir.addressof @marmot.tlink.4 : !llvm.ptr
    %c6 = llvm.mlir.addressof @marmot.tlink.5 : !llvm.ptr
    %c7 = llvm.mlir.addressof @marmot.tlink.6 : !llvm.ptr
    %c8 = llvm.mlir.addressof @marmot.tlink.7 : !llvm.ptr
    %c9 = llvm.mlir.addressof @marmot.tlink.8 : !llvm.ptr
    %c10 = llvm.mlir.addressof @marmot.tlink.9 : !llvm.ptr
    %c11 = llvm.mlir.addressof @marmot.tlink.10 : !llvm.ptr
    %c12 = llvm.mlir.undef : !llvm.array<11 x ptr>
    %c13 = llvm.insertvalue %c1, %c12[0] : !llvm.array<11 x ptr>
    %c14 = llvm.insertvalue %c2, %c13[1] : !llvm.array<11 x ptr>
    %c15 = llvm.insertvalue %c3, %c14[2] : !llvm.array<11 x ptr>
    %c16 = llvm.insertvalue %c4, %c15[3] : !llvm.array<11 x ptr>
    %c17 = llvm.insertvalue %c5, %c16[4] : !llvm.array<11 x ptr>
    %c18 = llvm.insertvalue %c6, %c17[5] : !llvm.array<11 x ptr>
    %c19 = llvm.insertvalue %c7, %c18[6] : !llvm.array<11 x ptr>
    %c20 = llvm.insertvalue %c8, %c19[7] : !llvm.array<11 x ptr>
    %c21 = llvm.insertvalue %c9, %c20[8] : !llvm.array<11 x ptr>
    %c22 = llvm.insertvalue %c10, %c21[9] : !llvm.array<11 x ptr>
    %c23 = llvm.insertvalue %c11, %c22[10] : !llvm.array<11 x ptr>
    llvm.return %c23 : !llvm.array<11 x ptr>
  }
}
