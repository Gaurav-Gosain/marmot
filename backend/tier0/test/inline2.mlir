// MARMOT_TIER0_INLCONST=1 (MIR leaf inlining, constants not counted): vbyte is the shape of
// net/textproto.validHeaderFieldByte as the frontend lowers Go's shifts (26 operations, 10 of them
// constants), called once per byte in count.
module {
  llvm.func @vbyte(%c: i8) -> i1 {
    %z8 = llvm.zext %c : i8 to i64
    %w = llvm.mlir.constant(64 : i64) : i64
    %big = llvm.icmp "uge" %z8, %w : i64
    %zero = llvm.mlir.constant(0 : i64) : i64
    %s = llvm.select %big, %zero, %z8 : i1, i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %sh = llvm.shl %one, %s : i64
    %r = llvm.select %big, %zero, %sh : i1, i64
    %lo = llvm.mlir.constant(288068722172624896 : i64) : i64
    %a = llvm.and %r, %lo : i64
    %c64 = llvm.mlir.constant(64 : i8) : i8
    %d = llvm.sub %c, %c64 : i8
    %z2 = llvm.zext %d : i8 to i64
    %w2 = llvm.mlir.constant(64 : i64) : i64
    %big2 = llvm.icmp "uge" %z2, %w2 : i64
    %zero2 = llvm.mlir.constant(0 : i64) : i64
    %s2 = llvm.select %big2, %zero2, %z2 : i1, i64
    %one2 = llvm.mlir.constant(1 : i64) : i64
    %sh2 = llvm.shl %one2, %s2 : i64
    %r2 = llvm.select %big2, %zero2, %sh2 : i1, i64
    %hi = llvm.mlir.constant(6341068274398134270 : i64) : i64
    %b = llvm.and %r2, %hi : i64
    %o = llvm.or %a, %b : i64
    %zero3 = llvm.mlir.constant(0 : i64) : i64
    %ne = llvm.icmp "ne" %o, %zero3 : i64
    llvm.return %ne : i1 }
  llvm.func @count(%p: !llvm.ptr, %n: i64) -> i64 {
    %z = llvm.mlir.constant(0 : i64) : i64
    llvm.br ^h(%z, %z : i64, i64)
  ^h(%i: i64, %k: i64):
    %c = llvm.icmp "slt" %i, %n : i64
    llvm.cond_br %c, ^b, ^e
  ^b:
    %q = llvm.getelementptr %p[%i] : (!llvm.ptr, i64) -> !llvm.ptr, i8
    %x = llvm.load %q : !llvm.ptr -> i8
    %v = llvm.call @vbyte(%x) : (i8) -> i1
    %v64 = llvm.zext %v : i1 to i64
    %k2 = llvm.add %k, %v64 : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    %i2 = llvm.add %i, %one : i64
    llvm.br ^h(%i2, %k2 : i64, i64)
  ^e:
    llvm.return %k : i64 }

}
