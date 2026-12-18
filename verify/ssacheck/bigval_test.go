package ssacheck

import (
	"strings"
	"testing"
)

const bvBody = `    %1 = llvm.mlir.constant(1 : i64) : i64
    %2 = llvm.alloca %1 x !llvm.array<40 x i64> {alignment = 8 : i64} : (i64) -> !llvm.ptr
    %3 = llvm.mlir.constant(320 : i64) : i64
    "llvm.intr.memmove"(%2, %a0, %3) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, i64) -> ()
    %4 = llvm.getelementptr inbounds %2[0, 3] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<40 x i64>
    %5 = llvm.load %4 {alignment = 8 : i64} : !llvm.ptr -> i64
    llvm.call @main.use(%2) : (!llvm.ptr) -> ()
    llvm.br ^bb1(%2 : !llvm.ptr)
  ^bb1(%6: !llvm.ptr):
    %7 = llvm.load %6 {alignment = 8 : i64} : !llvm.ptr -> i64
    WRITE
    llvm.return %5 : i64
`

func TestBigVal(t *testing.T) {
	for _, c := range []struct {
		why, write string
		params     []string
		reject     bool
	}{
		{"reads only", "", nil, false},
		{"a store into the copy through a phi", "llvm.store %5, %6 {alignment = 8 : i64} : i64, !llvm.ptr", nil, true},
		{"a second memmove into the copy", `"llvm.intr.memmove"(%4, %a0, %3) <{isVolatile = false}> : (!llvm.ptr, !llvm.ptr, i64) -> ()`, nil, true},
		{"the pointer stored as a value", "llvm.store %2, %a1 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr", nil, true},
		{"passed to the runtime", "llvm.call @rt_memclr(%6, %3) : (!llvm.ptr, i64) -> ()", nil, true},
		{"an argument of a func value", "llvm.call %a1(%6) : !llvm.ptr, (!llvm.ptr) -> ()", nil, false},
		{"called as a func value", "llvm.call %6() : !llvm.ptr, () -> ()", nil, true},
		{"inside a result aggregate, then a field read", "%8 = llvm.insertvalue %6, %a2[0] : !llvm.struct<(ptr, i1)>\n    %9 = llvm.extractvalue %8[1] : !llvm.struct<(ptr, i1)>\n    llvm.cond_br %9, ^bb1(%6 : !llvm.ptr), ^bb1(%6 : !llvm.ptr)", nil, false},
		{"inside an aggregate that is returned", "%8 = llvm.insertvalue %6, %a2[0] : !llvm.struct<(ptr, i1)>\n    llvm.return %8 : !llvm.struct<(ptr, i1)>", nil, true},
		{"inside an aggregate, stored through", "%8 = llvm.insertvalue %6, %a2[0] : !llvm.struct<(ptr, i1)>\n    %9 = llvm.extractvalue %8[0] : !llvm.struct<(ptr, i1)>\n    llvm.store %5, %9 {alignment = 8 : i64} : i64, !llvm.ptr", nil, true},
		// A map range tuple (ok, key, value copy): the key is another element, the copy is not.
		{"a range tuple, the key stored", "%8 = llvm.insertvalue %6, %a2[2] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>\n    %9 = llvm.extractvalue %8[1] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>\n    llvm.store %9, %a1 {alignment = 8 : i64} : !llvm.struct<(ptr, i64)>, !llvm.ptr", nil, false},
		{"a range tuple through a phi, the copy stored", "%8 = llvm.insertvalue %6, %a2[2] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>\n    llvm.br ^bb2(%8 : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>)\n  ^bb2(%10: !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>):\n    %9 = llvm.extractvalue %10[2] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>, ptr)>\n    llvm.store %9, %a1 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr", nil, true},
		{"a nested aggregate, the inner element extracted", "%8 = llvm.insertvalue %6, %a2[1, 0] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>)>\n    %9 = llvm.extractvalue %8[1] : !llvm.struct<(i1, !llvm.struct<(ptr, i64)>)>\n    %11 = llvm.extractvalue %9[0] : !llvm.struct<(ptr, i64)>\n    llvm.store %5, %11 {alignment = 8 : i64} : i64, !llvm.ptr", nil, true},
		{"overwritten in the aggregate, then stored", "%8 = llvm.insertvalue %6, %a2[0] : !llvm.struct<(ptr, i1)>\n    %9 = llvm.insertvalue %a1, %8[0] : !llvm.struct<(ptr, i1)>\n    llvm.store %9, %a1 {alignment = 8 : i64} : !llvm.struct<(ptr, i1)>, !llvm.ptr", nil, false},
		// A select send case {chan, elem, 1} in a cases array that only selectgo reads.
		{"a select send case", "%20 = llvm.alloca %1 x !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>> {alignment = 8 : i64} : (i64) -> !llvm.ptr\n    %21 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, i8)>\n    %22 = llvm.insertvalue %a3, %21[0] : !llvm.struct<(ptr, ptr, i8)>\n    %23 = llvm.insertvalue %6, %22[1] : !llvm.struct<(ptr, ptr, i8)>\n    %24 = llvm.mlir.constant(1 : i8) : i8\n    %25 = llvm.insertvalue %24, %23[2] : !llvm.struct<(ptr, ptr, i8)>\n    %26 = llvm.getelementptr %20[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>>\n    llvm.store %25, %26 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, i8)>, !llvm.ptr\n    %27 = llvm.mlir.constant(true) : i1\n    %28 = llvm.call @runtime.selectgo(%20, %1, %27) : (!llvm.ptr, i64, i1) -> !llvm.struct<(i64, i1)>", nil, false},
		{"a select receive case", "%20 = llvm.alloca %1 x !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>> {alignment = 8 : i64} : (i64) -> !llvm.ptr\n    %21 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, i8)>\n    %22 = llvm.insertvalue %a3, %21[0] : !llvm.struct<(ptr, ptr, i8)>\n    %23 = llvm.insertvalue %6, %22[1] : !llvm.struct<(ptr, ptr, i8)>\n    %24 = llvm.mlir.constant(0 : i8) : i8\n    %25 = llvm.insertvalue %24, %23[2] : !llvm.struct<(ptr, ptr, i8)>\n    %26 = llvm.getelementptr %20[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>>\n    llvm.store %25, %26 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, i8)>, !llvm.ptr\n    %27 = llvm.mlir.constant(true) : i1\n    %28 = llvm.call @runtime.selectgo(%20, %1, %27) : (!llvm.ptr, i64, i1) -> !llvm.struct<(i64, i1)>", nil, true},
		{"a select cases array passed elsewhere", "%20 = llvm.alloca %1 x !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>> {alignment = 8 : i64} : (i64) -> !llvm.ptr\n    %21 = llvm.mlir.undef : !llvm.struct<(ptr, ptr, i8)>\n    %22 = llvm.insertvalue %a3, %21[0] : !llvm.struct<(ptr, ptr, i8)>\n    %23 = llvm.insertvalue %6, %22[1] : !llvm.struct<(ptr, ptr, i8)>\n    %24 = llvm.mlir.constant(1 : i8) : i8\n    %25 = llvm.insertvalue %24, %23[2] : !llvm.struct<(ptr, ptr, i8)>\n    %26 = llvm.getelementptr %20[0, 0] : (!llvm.ptr) -> !llvm.ptr, !llvm.array<1 x !llvm.struct<(ptr, ptr, i8)>>\n    llvm.store %25, %26 {alignment = 8 : i64} : !llvm.struct<(ptr, ptr, i8)>, !llvm.ptr\n    %27 = llvm.mlir.constant(true) : i1\n    %28 = llvm.call @runtime.selectgo(%20, %1, %27) : (!llvm.ptr, i64, i1) -> !llvm.struct<(i64, i1)>\n    llvm.call @rt_memclr(%20, %1) : (!llvm.ptr, i64) -> ()", nil, true},
		// Big map keys and channel elements go to the runtime by pointer (bigmap.go).
		{"a big map key assigned", "%8 = llvm.call @runtime.mapassign(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.ptr", nil, false},
		{"a big map key looked up", "%8 = llvm.call @runtime.mapaccess1(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.ptr", nil, false},
		{"a big map key looked up, comma ok", "%8 = llvm.call @runtime.mapaccess2(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.struct<(ptr, i1)>", nil, false},
		{"a big map key deleted", "llvm.call @runtime.mapdelete(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> ()", nil, false},
		{"a big value sent on a channel", "llvm.call @runtime.chansend1(%a1, %6) : (!llvm.ptr, !llvm.ptr) -> ()", nil, false},
		// Barrier calls read a big value that is the source of a copy (wasm: no calling convention).
		{"the source of a range barrier", "llvm.call @rt_wb_range(%a1, %6, %3) : (!llvm.ptr, !llvm.ptr, i32) -> ()", nil, false},
		{"the source of a range barrier, preserve_all", "llvm.call preserve_allcc @rt_wb_range(%a1, %6, %3) : (!llvm.ptr, !llvm.ptr, i64) -> ()", nil, false},
		{"the source of a barrier copy", "llvm.call @rt_wbmove(%a1, %6, %3) : (!llvm.ptr, !llvm.ptr, i64) -> ()", nil, false},
		{"the destination of a range barrier, preserve_all", "llvm.call preserve_allcc @rt_wb_range(%6, %a1, %3) : (!llvm.ptr, !llvm.ptr, i64) -> ()", nil, true},
		{"an unlisted runtime function, preserve_all", "llvm.call preserve_allcc @rt_card_unlisted(%6, %3) : (!llvm.ptr, i64) -> ()", nil, true},
		{"the destination of a card range", "llvm.call preserve_allcc @rt_card_range(%6, %3) : (!llvm.ptr, i64) -> ()", nil, false},
		{"the copy as the map operand", "%8 = llvm.call @runtime.mapassign(%a1, %6, %a2) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.ptr", nil, true},
		{"the copy as a receive destination", "llvm.call @runtime.chanrecv1(%a1, %6) : (!llvm.ptr, !llvm.ptr) -> ()", nil, true},
		{"a big map key, the copy also stored to a global", "%8 = llvm.call @runtime.mapassign(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.ptr\n    %9 = llvm.mlir.addressof @main.g : !llvm.ptr\n    llvm.store %6, %9 {alignment = 8 : i64} : !llvm.ptr, !llvm.ptr", nil, true},
		{"a big map key, the copy also passed to an unlisted runtime function", "%8 = llvm.call @runtime.mapassign(%a1, %a2, %6) : (!llvm.ptr, !llvm.ptr, !llvm.ptr) -> !llvm.ptr\n    llvm.call @runtime.mapclear(%a1, %6) : (!llvm.ptr, !llvm.ptr) -> ()", nil, true},
		{"an op the rule does not know", "%8 = llvm.ptrtoint %6 : !llvm.ptr to i64", nil, true},
		{"a write through a big parameter", "llvm.store %5, %a0 {alignment = 8 : i64} : i64, !llvm.ptr", []string{"%a0"}, true},
		{"the big parameter read by the copy", "", []string{"%a0"}, false},
	} {
		text := strings.Replace(bvBody, "WRITE", c.write, 1)
		n, bad := BigVal("main.f", text, []string{"%2"}, c.params)
		if n != 1+len(c.params) {
			t.Errorf("%s: %d roots checked", c.why, n)
		}
		if got := len(bad) > 0; got != c.reject {
			t.Errorf("%s: rejected=%v, want %v: %v", c.why, got, c.reject, bad)
		}
	}
}
