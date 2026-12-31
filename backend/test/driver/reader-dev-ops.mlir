// The tier0 reader reads every operation that codegen writes in a dev build.
// A module it gives up on is read a second time by the MLIR parser, so
// --time names each reason. MARMOT_PARSE_CHECK compares the two modules.
// RUN: printf '%s %t.o\n' > %t.jobs
// RUN: MARMOT_PARSE_CHECK=1 %backend -tier0 -batch %t.jobs --time 2> %t.err
// RUN: %not grep "gave up" %t.err
// RUN: printf '%S/Inputs/reader_unknown.mlir %t.u.o\n' > %t.jobs2
// RUN: %backend -tier0 -batch %t.jobs2 --time 2> %t.err2
// RUN: grep -q "reader gave up 1: operation llvm.freeze" %t.err2

module {
  llvm.func @bits(%a: f64) -> i64 {
    %0 = llvm.bitcast %a : f64 to i64
    llvm.return %0 : i64
  }

  llvm.func @float(%a: i32) -> f32 {
    %0 = llvm.bitcast %a : i32 to f32
    llvm.return %0 : f32
  }

  llvm.func @loop(%n: i64) -> i64 {
    %zero = llvm.mlir.constant(0 : i64) : i64
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.br ^head(%zero : i64)
  ^head(%i: i64):
    %next = llvm.add %i, %one : i64
    %more = llvm.icmp "slt" %next, %n : i64
    llvm.cond_br %more, ^head(%next : i64), ^done {loop_annotation = #llvm.loop_annotation<unroll = #llvm.loop_unroll<disable = true>>}
  ^done:
    llvm.return %next : i64
  }

  llvm.func @spin(%p: !llvm.ptr) {
    llvm.br ^again
  ^again:
    %one = llvm.mlir.constant(1 : i64) : i64
    llvm.store volatile %one, %p : i64, !llvm.ptr
    llvm.br ^again {loop_annotation = #llvm.loop_annotation<unroll = #llvm.loop_unroll<disable = true>>}
  }
}
