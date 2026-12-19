package codegen

import (
	"fmt"
	"go/constant"
	"go/types"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Stack buffers for conversions, as gc's
// tmpBuf: string(b) and []byte(s) whose result does not escape use a
// 32 byte frame buffer when the data fits (else the runtime allocates);
// []byte(constant) that does not escape gets a frame array of its exact
// length (up to 64 KB). The result is a copy, as without the buffer. A
// conversion in a loop must not reach a phi, so a value never outlives
// the iteration that filled the buffer.

const tmpBufSize = 32

// frameBufOff says why no frame buffer is used in this function at all, for
// the allocation report ("" when frame buffers are possible).
func (f *funcGen) frameBufOff() string {
	switch {
	case !optStackConv:
		return "frame buffers for conversions and small makes are off (MARMOT_STACKCONV=0)"
	case f.region != "":
		return "the function allocates in its caller's region, which uses no frame buffers"
	case f.safe(famFrameBuf):
		return "the frame buffer checker rejected a frame buffer of this function"
	case len(f.reuseAppend) > 0:
		// In-place reuse frees an old backing array on growth; it must
		// never see a frame buffer.
		return "the function frees old append arrays (MARMOT_REUSE), which rules out frame buffers"
	}
	return ""
}

// stackConvert puts the result of v in a frame buffer when it can. When it
// cannot, why says so for the allocation report, or is "" when the reason is
// escape (the report finds that one).
func (f *funcGen) stackConvert(v *ssa.Convert) (bool, string) {
	if why := f.frameBufOff(); why != "" {
		return false, why
	}
	toBytes := false
	if bs, ok := v.Type().Underlying().(*types.Slice); ok && isString(v.X.Type()) && !isRuneElem(bs.Elem()) {
		toBytes = true
	} else if bs, ok := v.X.Type().Underlying().(*types.Slice); !ok || !isString(v.Type()) || isRuneElem(bs.Elem()) {
		// string(r), []rune(s) and string(runes) get no frame buffer. When
		// the result escapes, the report names the escape; when it does
		// not, the report needs this reason.
		if f.m.p.escapes(v, map[ssa.Value]bool{}, inLoop(v.Block())) {
			return false, ""
		}
		return false, "a rune conversion: frame buffers hold only string and byte slice conversions"
	}
	if f.m.p.escapes(v, map[ssa.Value]bool{}, inLoop(v.Block())) {
		return false, ""
	}
	if toBytes {
		if c, ok := v.X.(*ssa.Const); ok && c.Value != nil && c.Value.Kind() == constant.String {
			s := constant.StringVal(c.Value)
			if len(s) == 0 {
				return false, "an empty string: the runtime returns no new memory"
			}
			if int64(len(s)) > f.m.p.maxStackVar() {
				return false, fmt.Sprintf("too large for the frame (%d bytes, the limit is %d)", len(s), f.m.p.maxStackVar())
			}
			if why := f.frameFull(int64(len(s))); why != "" {
				return false, why
			}
			buf := f.alloca(fmt.Sprintf("!llvm.array<%d x i8>", len(s)), 1, int64(len(s)))
			x := f.value(v.X)
			f.memmove(buf, f.extractRaw(x, tString, 0), int64(len(s)), nil)
			n := f.constInt(int64(len(s)), mlir.I64)
			f.vals[v] = f.build(tSlice, buf, n, n)
			f.frameBufs = append(f.frameBufs, v)
			return true, ""
		}
	}
	x := f.value(v.X)
	at := tSlice
	if toBytes {
		at = tString
	}
	src := f.extractRaw(x, at, 0)
	n := f.extractRaw(x, at, 1)
	buf := f.alloca(fmt.Sprintf("!llvm.array<%d x i8>", tmpBufSize), 1, tmpBufSize)
	small := f.op("llvm.icmp \"ule\" %s, %s : i64", n, f.constInt(tmpBufSize, mlir.I64))
	yes, no, join := f.newBlock(), f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s, %s, %s", small, yes, no)
	f.b.WriteString("  " + yes + ":\n")
	f.emit("\"llvm.intr.memmove\"(%s, %s, %s) <{isVolatile = false}> : (%s, %s, i64) -> ()", buf, src, n, f.pty(buf), f.pty(src))
	f.emit("llvm.br %s(%s : %s)", join, f.gcv(buf), tP)
	f.b.WriteString("  " + no + ":\n")
	var heap string
	if toBytes {
		heap = f.extractRaw(f.rtcall("stringtoslicebyte", x), tSlice, 0)
	} else {
		heap = f.extractRaw(f.rtcall("slicebytetostring", x), tString, 0)
	}
	f.emit("llvm.br %s(%s : %s)", join, heap, tP)
	p := f.newVal()
	f.b.WriteString("  " + join + "(" + p + ": " + tP + "):\n")
	if toBytes {
		f.vals[v] = f.build(tSlice, p, n, n)
	} else {
		f.vals[v] = f.makeString(p, n)
	}
	f.frameBufs = append(f.frameBufs, v)
	return true, ""
}

// stackMakeSlice gives make([]T, n, m) whose slice does not escape a
// zeroed 32 byte frame buffer when cap*sizeof(T) fits (gc 1.25); bad or
// larger sizes go to runtime.makeslice, which also panics as required.
// why is as for stackConvert.
func (f *funcGen) stackMakeSlice(v *ssa.MakeSlice, l, c string) (bool, string) {
	if why := f.frameBufOff(); why != "" {
		return false, why
	}
	st := v.Type().Underlying().(*types.Slice)
	es := f.m.p.opts.Sizes.Sizeof(st.Elem())
	if es == 0 {
		return false, "zero-size elements: the runtime returns no new memory"
	}
	if es > tmpBufSize {
		return false, fmt.Sprintf("elements of %d bytes, larger than the %d byte frame buffer", es, tmpBufSize)
	}
	if f.m.p.escapes(v, map[ssa.Value]bool{}, inLoop(v.Block())) {
		return false, ""
	}
	maxCap := int64(tmpBufSize) / es
	align := max(f.m.p.opts.Sizes.Alignof(st.Elem()), 8)
	buf := f.alloca(fmt.Sprintf("!llvm.array<%d x i8>", tmpBufSize), align, tmpBufSize)
	capOK := f.op("llvm.icmp \"ule\" %s, %s : i64", c, f.constInt(maxCap, mlir.I64))
	lenOK := f.op("llvm.icmp \"ule\" %s, %s : i64", l, c) // unsigned: also rejects l < 0
	ok := f.op("llvm.and %s, %s : i1", capOK, lenOK)
	yes, no, join := f.newBlock(), f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s, %s, %s", ok, yes, no)
	f.b.WriteString("  " + yes + ":\n")
	f.memset(buf, tmpBufSize)
	f.emit("llvm.br %s(%s : %s)", join, f.gcv(buf), tP)
	f.b.WriteString("  " + no + ":\n")
	hp := f.rtcall("makeslice", f.typeDesc(st.Elem()), l, c)
	f.emit("llvm.br %s(%s : %s)", join, hp, tP)
	p := f.newVal()
	f.b.WriteString("  " + join + "(" + p + ": " + tP + "):\n")
	f.vals[v] = f.build(tSlice, p, l, c)
	f.frameBufs = append(f.frameBufs, v)
	return true, ""
}
