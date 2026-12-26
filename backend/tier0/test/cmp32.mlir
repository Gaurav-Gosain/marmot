module {
  llvm.func @cmp32(%a: i32, %b: i32) -> i32 {
    %neg = llvm.mlir.constant(-128 : i32) : i32
    %high = llvm.mlir.constant(-2147483648 : i32) : i32
    %lt = llvm.icmp "slt" %a, %b : i32
    %u = llvm.icmp "uge" %a, %high : i32
    %n = llvm.icmp "sle" %a, %neg : i32
    %x = llvm.zext %lt : i1 to i32
    %y = llvm.zext %u : i1 to i32
    %z = llvm.zext %n : i1 to i32
    %yy = llvm.add %y, %y : i32
    %zz = llvm.add %z, %z : i32
    %zzzz = llvm.add %zz, %zz : i32
    %xy = llvm.add %x, %yy : i32
    %xyz = llvm.add %xy, %zzzz : i32
    %branch = llvm.icmp "ugt" %a, %b : i32
    llvm.cond_br %branch, ^yes, ^no
  ^yes:
    %eight = llvm.mlir.constant(8 : i32) : i32
    %out = llvm.add %xyz, %eight : i32
    llvm.return %out : i32
  ^no:
    llvm.return %xyz : i32
  }
}
