module {
  llvm.func @smin(%x: i32, %y: i32) -> i32 {
    %c = llvm.icmp "slt" %x, %y : i32
    llvm.cond_br %c, ^take, ^join(%y : i32)
  ^take:
    llvm.br ^join(%x : i32)
  ^join(%v: i32):
    llvm.return %v : i32
  }
  llvm.func @umax(%x: i64, %y: i64) -> i64 {
    %c = llvm.icmp "ugt" %x, %y : i64
    llvm.cond_br %c, ^take, ^join(%x, %y : i64, i64)
  ^take:
    llvm.br ^join(%x, %x : i64, i64)
  ^join(%a: i64, %b: i64):
    %v = llvm.sub %b, %a : i64
    llvm.return %v : i64
  }
  llvm.func @guarded(%x: i32, %y: i32, %p: !llvm.ptr) -> i32 {
    %c = llvm.icmp "slt" %x, %y : i32
    llvm.cond_br %c, ^take, ^join(%y : i32)
  ^take:
    llvm.store %x, %p : i32, !llvm.ptr
    llvm.br ^join(%x : i32)
  ^join(%v: i32):
    llvm.return %v : i32
  }
  llvm.func @maximum(%p: !llvm.ptr, %n: i64, %start: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^header(%z, %start : i64, i64)
  ^header(%i: i64, %m: i64):
    %more = llvm.icmp "ult" %i, %n : i64
    llvm.cond_br %more, ^body, ^done
  ^body:
    %ptr = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i64
    %x = llvm.load %ptr : !llvm.ptr -> i64
    %j = llvm.add %i, %one : i64
    %gt = llvm.icmp "sgt" %x, %m : i64
    llvm.cond_br %gt, ^take, ^header(%j, %m : i64, i64)
  ^take:
    llvm.br ^header(%j, %x : i64, i64)
  ^done:
    llvm.return %m : i64
  }
}
