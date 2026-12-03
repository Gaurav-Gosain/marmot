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
