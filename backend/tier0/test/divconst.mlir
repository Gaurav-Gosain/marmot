// MARMOT_TIER0_DIVCONST=1: division and remainder by constants, signed and unsigned, widths 8 to 64.
// Generated with the table in divconst_main.c (same order). The divisors for the unsigned ops include
// values of 2^(w-1) and more, which the signed ops do not take.
module {
  llvm.func @sdiv64_2(%x: i64) -> i64 { %c = llvm.mlir.constant(2 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_3(%x: i64) -> i64 { %c = llvm.mlir.constant(3 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_5(%x: i64) -> i64 { %c = llvm.mlir.constant(5 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_7(%x: i64) -> i64 { %c = llvm.mlir.constant(7 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_10(%x: i64) -> i64 { %c = llvm.mlir.constant(10 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_23(%x: i64) -> i64 { %c = llvm.mlir.constant(23 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_25(%x: i64) -> i64 { %c = llvm.mlir.constant(25 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_60(%x: i64) -> i64 { %c = llvm.mlir.constant(60 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_641(%x: i64) -> i64 { %c = llvm.mlir.constant(641 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_1000(%x: i64) -> i64 { %c = llvm.mlir.constant(1000 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_65535(%x: i64) -> i64 { %c = llvm.mlir.constant(65535 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_65536(%x: i64) -> i64 { %c = llvm.mlir.constant(65536 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_2147483647(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483647 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_2147483648(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483648 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_2147483649(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483649 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_4294967297(%x: i64) -> i64 { %c = llvm.mlir.constant(4294967297 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_4611686018427387904(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387904 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_4611686018427387907(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387907 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv64_9223372036854775807(%x: i64) -> i64 { %c = llvm.mlir.constant(9223372036854775807 : i64) : i64
    %r = llvm.sdiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_2(%x: i64) -> i64 { %c = llvm.mlir.constant(2 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_3(%x: i64) -> i64 { %c = llvm.mlir.constant(3 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_5(%x: i64) -> i64 { %c = llvm.mlir.constant(5 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_7(%x: i64) -> i64 { %c = llvm.mlir.constant(7 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_10(%x: i64) -> i64 { %c = llvm.mlir.constant(10 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_23(%x: i64) -> i64 { %c = llvm.mlir.constant(23 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_25(%x: i64) -> i64 { %c = llvm.mlir.constant(25 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_60(%x: i64) -> i64 { %c = llvm.mlir.constant(60 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_641(%x: i64) -> i64 { %c = llvm.mlir.constant(641 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_1000(%x: i64) -> i64 { %c = llvm.mlir.constant(1000 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_65535(%x: i64) -> i64 { %c = llvm.mlir.constant(65535 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_65536(%x: i64) -> i64 { %c = llvm.mlir.constant(65536 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_2147483647(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483647 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_2147483648(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483648 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_2147483649(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483649 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_4294967297(%x: i64) -> i64 { %c = llvm.mlir.constant(4294967297 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_4611686018427387904(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387904 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_4611686018427387907(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387907 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_9223372036854775807(%x: i64) -> i64 { %c = llvm.mlir.constant(9223372036854775807 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_9223372036854775813(%x: i64) -> i64 { %c = llvm.mlir.constant(-9223372036854775803 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_18446744073709551615(%x: i64) -> i64 { %c = llvm.mlir.constant(-1 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @udiv64_9223372036854775808(%x: i64) -> i64 { %c = llvm.mlir.constant(-9223372036854775808 : i64) : i64
    %r = llvm.udiv %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_2(%x: i64) -> i64 { %c = llvm.mlir.constant(2 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_3(%x: i64) -> i64 { %c = llvm.mlir.constant(3 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_5(%x: i64) -> i64 { %c = llvm.mlir.constant(5 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_7(%x: i64) -> i64 { %c = llvm.mlir.constant(7 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_10(%x: i64) -> i64 { %c = llvm.mlir.constant(10 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_23(%x: i64) -> i64 { %c = llvm.mlir.constant(23 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_25(%x: i64) -> i64 { %c = llvm.mlir.constant(25 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_60(%x: i64) -> i64 { %c = llvm.mlir.constant(60 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_641(%x: i64) -> i64 { %c = llvm.mlir.constant(641 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_1000(%x: i64) -> i64 { %c = llvm.mlir.constant(1000 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_65535(%x: i64) -> i64 { %c = llvm.mlir.constant(65535 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_65536(%x: i64) -> i64 { %c = llvm.mlir.constant(65536 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_2147483647(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483647 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_2147483648(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483648 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_2147483649(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483649 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_4294967297(%x: i64) -> i64 { %c = llvm.mlir.constant(4294967297 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_4611686018427387904(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387904 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_4611686018427387907(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387907 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @srem64_9223372036854775807(%x: i64) -> i64 { %c = llvm.mlir.constant(9223372036854775807 : i64) : i64
    %r = llvm.srem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_2(%x: i64) -> i64 { %c = llvm.mlir.constant(2 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_3(%x: i64) -> i64 { %c = llvm.mlir.constant(3 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_5(%x: i64) -> i64 { %c = llvm.mlir.constant(5 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_7(%x: i64) -> i64 { %c = llvm.mlir.constant(7 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_10(%x: i64) -> i64 { %c = llvm.mlir.constant(10 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_23(%x: i64) -> i64 { %c = llvm.mlir.constant(23 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_25(%x: i64) -> i64 { %c = llvm.mlir.constant(25 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_60(%x: i64) -> i64 { %c = llvm.mlir.constant(60 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_641(%x: i64) -> i64 { %c = llvm.mlir.constant(641 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_1000(%x: i64) -> i64 { %c = llvm.mlir.constant(1000 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_65535(%x: i64) -> i64 { %c = llvm.mlir.constant(65535 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_65536(%x: i64) -> i64 { %c = llvm.mlir.constant(65536 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_2147483647(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483647 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_2147483648(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483648 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_2147483649(%x: i64) -> i64 { %c = llvm.mlir.constant(2147483649 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_4294967297(%x: i64) -> i64 { %c = llvm.mlir.constant(4294967297 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_4611686018427387904(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387904 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_4611686018427387907(%x: i64) -> i64 { %c = llvm.mlir.constant(4611686018427387907 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_9223372036854775807(%x: i64) -> i64 { %c = llvm.mlir.constant(9223372036854775807 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_9223372036854775813(%x: i64) -> i64 { %c = llvm.mlir.constant(-9223372036854775803 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_18446744073709551615(%x: i64) -> i64 { %c = llvm.mlir.constant(-1 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @urem64_9223372036854775808(%x: i64) -> i64 { %c = llvm.mlir.constant(-9223372036854775808 : i64) : i64
    %r = llvm.urem %x, %c : i64
    llvm.return %r : i64 }
  llvm.func @sdiv32_2(%x: i32) -> i32 { %c = llvm.mlir.constant(2 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_3(%x: i32) -> i32 { %c = llvm.mlir.constant(3 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_5(%x: i32) -> i32 { %c = llvm.mlir.constant(5 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_7(%x: i32) -> i32 { %c = llvm.mlir.constant(7 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_10(%x: i32) -> i32 { %c = llvm.mlir.constant(10 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_23(%x: i32) -> i32 { %c = llvm.mlir.constant(23 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_60(%x: i32) -> i32 { %c = llvm.mlir.constant(60 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_641(%x: i32) -> i32 { %c = llvm.mlir.constant(641 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_65536(%x: i32) -> i32 { %c = llvm.mlir.constant(65536 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv32_2147483647(%x: i32) -> i32 { %c = llvm.mlir.constant(2147483647 : i32) : i32
    %r = llvm.sdiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_2(%x: i32) -> i32 { %c = llvm.mlir.constant(2 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_3(%x: i32) -> i32 { %c = llvm.mlir.constant(3 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_5(%x: i32) -> i32 { %c = llvm.mlir.constant(5 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_7(%x: i32) -> i32 { %c = llvm.mlir.constant(7 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_10(%x: i32) -> i32 { %c = llvm.mlir.constant(10 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_23(%x: i32) -> i32 { %c = llvm.mlir.constant(23 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_60(%x: i32) -> i32 { %c = llvm.mlir.constant(60 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_641(%x: i32) -> i32 { %c = llvm.mlir.constant(641 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_65536(%x: i32) -> i32 { %c = llvm.mlir.constant(65536 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_2147483647(%x: i32) -> i32 { %c = llvm.mlir.constant(2147483647 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_2147483649(%x: i32) -> i32 { %c = llvm.mlir.constant(-2147483647 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @udiv32_4294967295(%x: i32) -> i32 { %c = llvm.mlir.constant(-1 : i32) : i32
    %r = llvm.udiv %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_2(%x: i32) -> i32 { %c = llvm.mlir.constant(2 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_3(%x: i32) -> i32 { %c = llvm.mlir.constant(3 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_5(%x: i32) -> i32 { %c = llvm.mlir.constant(5 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_7(%x: i32) -> i32 { %c = llvm.mlir.constant(7 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_10(%x: i32) -> i32 { %c = llvm.mlir.constant(10 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_23(%x: i32) -> i32 { %c = llvm.mlir.constant(23 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_60(%x: i32) -> i32 { %c = llvm.mlir.constant(60 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_641(%x: i32) -> i32 { %c = llvm.mlir.constant(641 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_65536(%x: i32) -> i32 { %c = llvm.mlir.constant(65536 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @srem32_2147483647(%x: i32) -> i32 { %c = llvm.mlir.constant(2147483647 : i32) : i32
    %r = llvm.srem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_2(%x: i32) -> i32 { %c = llvm.mlir.constant(2 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_3(%x: i32) -> i32 { %c = llvm.mlir.constant(3 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_5(%x: i32) -> i32 { %c = llvm.mlir.constant(5 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_7(%x: i32) -> i32 { %c = llvm.mlir.constant(7 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_10(%x: i32) -> i32 { %c = llvm.mlir.constant(10 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_23(%x: i32) -> i32 { %c = llvm.mlir.constant(23 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_60(%x: i32) -> i32 { %c = llvm.mlir.constant(60 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_641(%x: i32) -> i32 { %c = llvm.mlir.constant(641 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_65536(%x: i32) -> i32 { %c = llvm.mlir.constant(65536 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_2147483647(%x: i32) -> i32 { %c = llvm.mlir.constant(2147483647 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_2147483649(%x: i32) -> i32 { %c = llvm.mlir.constant(-2147483647 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @urem32_4294967295(%x: i32) -> i32 { %c = llvm.mlir.constant(-1 : i32) : i32
    %r = llvm.urem %x, %c : i32
    llvm.return %r : i32 }
  llvm.func @sdiv16_2(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(2 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_3(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(3 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_7(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(7 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_10(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(10 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_100(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(100 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_16384(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(16384 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv16_32767(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(32767 : i16) : i16
    %r = llvm.sdiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_2(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(2 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_3(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(3 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_7(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(7 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_10(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(10 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_100(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(100 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_16384(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(16384 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_32767(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(32767 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_40000(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(-25536 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @udiv16_65535(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(-1 : i16) : i16
    %r = llvm.udiv %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_2(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(2 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_3(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(3 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_7(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(7 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_10(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(10 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_100(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(100 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_16384(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(16384 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @srem16_32767(%x: i16 {llvm.signext}) -> (i16 {llvm.signext}) { %c = llvm.mlir.constant(32767 : i16) : i16
    %r = llvm.srem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_2(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(2 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_3(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(3 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_7(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(7 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_10(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(10 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_100(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(100 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_16384(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(16384 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_32767(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(32767 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_40000(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(-25536 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @urem16_65535(%x: i16 {llvm.zeroext}) -> (i16 {llvm.zeroext}) { %c = llvm.mlir.constant(-1 : i16) : i16
    %r = llvm.urem %x, %c : i16
    llvm.return %r : i16 }
  llvm.func @sdiv8_2(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(2 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @sdiv8_3(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(3 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @sdiv8_7(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(7 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @sdiv8_10(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(10 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @sdiv8_100(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(100 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @sdiv8_127(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(127 : i8) : i8
    %r = llvm.sdiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_2(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(2 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_3(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(3 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_7(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(7 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_10(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(10 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_100(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(100 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_127(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(127 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_200(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(-56 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @udiv8_255(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(-1 : i8) : i8
    %r = llvm.udiv %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_2(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(2 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_3(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(3 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_7(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(7 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_10(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(10 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_100(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(100 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @srem8_127(%x: i8 {llvm.signext}) -> (i8 {llvm.signext}) { %c = llvm.mlir.constant(127 : i8) : i8
    %r = llvm.srem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_2(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(2 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_3(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(3 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_7(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(7 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_10(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(10 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_100(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(100 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_127(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(127 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_200(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(-56 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
  llvm.func @urem8_255(%x: i8 {llvm.zeroext}) -> (i8 {llvm.zeroext}) { %c = llvm.mlir.constant(-1 : i8) : i8
    %r = llvm.urem %x, %c : i8
    llvm.return %r : i8 }
}
