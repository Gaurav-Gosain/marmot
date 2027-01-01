// The reader reads every operation of the go dialect that codegen writes for a
// release build. A module it gives up on is read a second time by the MLIR
// parser, so --time names each reason. MARMOT_PARSE_CHECK compares the two
// modules.
// RUN: printf '%s %t.o\n' > %t.jobs
// RUN: MARMOT_PARSE_CHECK=1 %backend -O 2 --emit=obj -wpo -batch %t.jobs --time 2> %t.err
// RUN: %not grep "gave up" %t.err
// RUN: printf '%S/Inputs/reader_go_unknown.mlir %t.u.o\n' > %t.jobs2
// RUN: %not %backend -O 2 --emit=obj -wpo -batch %t.jobs2 --time 2> %t.err2
// RUN: grep -q "custom op 'go.unknown'" %t.err2

!mt0 = !llvm.struct<(ptr, i64)>
!mt1 = !llvm.struct<(ptr, i64, i64)>
!mt2 = !llvm.struct<(ptr, ptr)>
module {
  llvm.mlir.global external @"type:int"() : !llvm.array<8 x i64>
  llvm.mlir.global external @"type:[]int"() : !llvm.array<8 x i64>
  llvm.mlir.global external @"type:map[string]int"() : !llvm.array<8 x i64>
  llvm.mlir.global external @"type:chan int"() : !llvm.array<8 x i64>
  llvm.mlir.global external @"type:interface{}"() : !llvm.array<8 x i64>
  llvm.func @code(!llvm.ptr)

  llvm.func @memory(%p: !llvm.ptr, %n: i64, %s: !mt0, %b: !mt1) -> !llvm.ptr {
    go.nil_check %p
    %0 = go.new @"type:int", i64
    %1 = go.new @"type:int", i64 stack
    %2 = go.make_slice @"type:int", i64(%n, %n) : i64
    %3 = go.box @"type:int", %n : i64
    %4 = go.box @"type:int", %n stack : i64
    %5 = go.index %p[%n] len %n, i64 : i64
    %6 = go.index %p[%n] len %n, i64 unsigned nocheck : i64
    %7 = go.slice %p[%n : %n] cap %n, i64 : i64 -> !mt1
    %8 = go.slice %p[%n : %n : %n] cap %n, i64 len_bound unsigned : i64 -> !mt1
    %9 = go.make_closure @code(%p, %n), @"type:int" : (!llvm.ptr, i64) -> !llvm.ptr
    %10 = go.make_closure @code(), @"type:int" stack : () -> !llvm.ptr
    go.bounds_check %n, %n : i64
    go.bounds_check %n, %n unsigned : i64
    %11 = go.str_concat %s, %s, %s
    %12 = go.str_to_bytes %11
    %13 = go.bytes_to_str %12
    %14 = go.bytes_to_str %b nocopy
    llvm.store %13, %0 : !mt0, !llvm.ptr
    llvm.store %14, %5 : !mt0, !llvm.ptr
    llvm.return %3 : !llvm.ptr
  }

  llvm.func @interfaces(%p: !llvm.ptr, %n: i64) -> i64 {
    %0 = go.make_iface @"type:int", %p
    %1 = go.iface_call %0[2](%n, %p) : (i64, !llvm.ptr) -> i64
    go.iface_call %0[0]() : () -> ()
    %2 = go.type_assert %0, @"type:interface{}" -> @"type:int"
    %3, %4 = go.type_assert %0, @"type:interface{}" -> @"type:int" commaok
    %5, %6 = go.type_assert %0, @"type:interface{}" -> @"type:interface{}" from_iface to_iface commaok
    %7 = go.type_assert %0, @"type:interface{}" -> @"type:interface{}" from_iface to_any
    llvm.cond_br %4, ^yes, ^no
  ^yes:
    llvm.return %1 : i64
  ^no:
    go.panic %7
  }

  llvm.func @maps(%k: !mt0, %n: i64) -> i64 {
    %0 = go.make_map @"type:map[string]int", %n
    go.map_update %0[%k] = %n, @"type:map[string]int" : !mt0, i64
    %1 = go.map_lookup %0[%k], @"type:map[string]int" : !mt0 -> i64
    %2, %3 = go.map_lookup %0[%k], @"type:map[string]int" commaok : !mt0 -> i64
    go.map_delete %0[%k], @"type:map[string]int" : !mt0
    %4 = go.make_chan @"type:chan int", %n
    go.chan_send %4, %1 : i64
    %5 = go.chan_recv %4 : i64
    %6, %7 = go.chan_recv %4 commaok : i64
    llvm.return %5 : i64
  }

  llvm.func @control(%f: !llvm.ptr) {
    go.defer_frame ^body, ^recovered
  ^body:
    go.defer %f
    go.defer %f wrapped
    go.go %f
    go.run_defers
    llvm.return
  ^recovered:
    llvm.return
  }

  llvm.func @caught() -> !mt2 {
    %0 = go.recover
    llvm.return %0 : !mt2
  }
}
