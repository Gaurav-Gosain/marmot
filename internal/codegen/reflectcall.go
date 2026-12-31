package codegen

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/token"
	"go/types"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"golang.org/x/tools/go/ssa"
)

// Adapters for reflect.Value.Call (lib/src/runtime/type.go, functype.call
// and uncommontype.tfns). They exist only when the program can reach
// reflect.Value.Call.

// newAdapterGen returns a function generator for compiler written helpers.
func (m *moduleGen) newAdapterGen() *funcGen {
	f := &funcGen{m: m, tm: m.tm, vals: map[ssa.Value]string{}, blkName: map[*ssa.BasicBlock]string{}}
	m.initBufs(f)
	return f
}

func (f *funcGen) finishAdapter(head string) string {
	var out strings.Builder
	out.Grow(len(head) + f.pro.Len() + f.body.Len() + f.cold.Len() + len("  }\n"))
	out.WriteString(head)
	f.flushBufs(&out)
	out.WriteString("  }\n")
	return out.String()
}

func tupleStruct(t *types.Tuple) *types.Struct {
	fs := make([]*types.Var, t.Len())
	for i := range fs {
		fs[i] = types.NewField(token.NoPos, nil, fmt.Sprintf("X%d", i), t.At(i).Type(), false)
	}
	return types.NewStruct(fs, nil)
}

// callAdapter returns void call(closure, args, results) for signature sig:
// it loads the arguments from a Go struct of the parameter types, calls the
// func value, and stores the results into a Go struct of the result types.
//
// The adapter depends only on the ABI shape of sig: the memory layout of
// the argument and result structs and the machine types of the call. All
// signatures of one shape share it (tuios: one adapter per signature was
// 7 MB of code).
func (m *moduleGen) callAdapter(sig *types.Signature) string {
	ps, rs := tupleStruct(sig.Params()), tupleStruct(sig.Results())
	pmt, rmt := m.tm.memType(ps), m.tm.memType(rs)
	params, ret := m.sigTypes(sig, true)
	var shape strings.Builder
	fmt.Fprintf(&shape, "%s|%s|%s|%s", pmt, rmt, strings.Join(params, ","), ret)
	for i := 0; i < sig.Params().Len(); i++ {
		t := sig.Params().At(i).Type()
		fmt.Fprintf(&shape, "|%s/%s/%v", m.tm.memType(t), m.tm.valType(t), m.p.isPunned(t))
	}
	for j := 0; j < sig.Results().Len(); j++ {
		t := sig.Results().At(j).Type()
		fmt.Fprintf(&shape, "|%s/%s/%v", m.tm.memType(t), m.tm.valType(t), m.p.isPunned(t))
	}
	h := sha256.Sum256([]byte(shape.String()))
	sym := "reflectcall:" + hex.EncodeToString(h[:12])
	if m.defined[sym] {
		return sym
	}
	m.defined[sym] = true
	f := m.newAdapterGen()
	var args []string
	for i := 0; i < sig.Params().Len(); i++ {
		t := sig.Params().At(i).Type()
		args = append(args, f.load(f.gep("%args", pmt, 0, i), t))
	}
	args = f.refArgs(sigParamTypes(sig), args, 0)
	args = append(args, "%fv")
	code := f.markAddr(f.op("llvm.load %%fv {alignment = 8 : i64} : %s -> !llvm.ptr", tP))
	r := f.indirectCall(code, args, params, ret)
	for j := 0; j < sig.Results().Len(); j++ {
		t := sig.Results().At(j).Type()
		v := r
		if sig.Results().Len() > 1 {
			v = f.extractRaw(r, ret, j)
		}
		f.store(v, f.gep("%res", rmt, 0, j), t)
	}
	f.emit("llvm.return")
	// reflect calls the adapter as a func value (callAdapter), so it takes
	// the trailing closure parameter (unused) on every target: its LLVM type
	// must be the call site's. wasm checks the signature at run time, and
	// the whole-program devirtualization groups indirect call candidates by
	// LLVM type: with the 3-parameter type no adapter was a candidate of the
	// call in reflect.Value.call, and a lone closure of the 4-pointer type
	// was promoted with a trap on the fallback (tuios vt fuzz tests,
	// darwin/arm64 -release).
	head := fmt.Sprintf("  llvm.func linkonce_odr %s(%%fv: %s, %%args: %s, %%res: %s, %%unused: %s) attributes {no_unwind, passthrough = [[\"frame-pointer\", \"non-leaf\"]]} {\n", mlir.Symbol(sym), tP, tP, tP, tP)
	m.defs.WriteString(f.finishAdapter(head))
	return sym
}

// methodValueWrapper returns the tfn for a method whose itab function is
// ifn: a func value body that takes the method's arguments and the closure
// {tfn, recv}, and calls ifn(recv, args...).
func (m *moduleGen) methodValueWrapper(ifn string, method *types.Func) string {
	sym := ifn + "$tfn"
	if m.defined[sym] {
		return sym
	}
	m.defined[sym] = true
	sig := stripRecv(method.Type().(*types.Signature))
	params, ret := m.sigTypes(sig, false)
	f := m.newAdapterGen()
	at1 := f.gepByte("%ctx", f.m.p.ptrSize())
	recv := f.op("llvm.load %s "+f.ptrAlign()+" : %s -> %s", at1, f.pty(at1), tP)
	var head strings.Builder
	fmt.Fprintf(&head, "  llvm.func linkonce_odr %s(", mlir.Symbol(sym))
	args := []string{recv}
	for i, t := range params {
		fmt.Fprintf(&head, "%%a%d: %s, ", i, t)
		args = append(args, fmt.Sprintf("%%a%d", i))
	}
	head.WriteString("%ctx: " + tP + ")")
	if ret != "" {
		head.WriteString(" -> " + ret)
	}
	head.WriteString(" attributes {no_unwind, passthrough = [[\"frame-pointer\", \"non-leaf\"]]} {\n")
	code := f.addressOf(ifn)
	r := f.indirectCall(code, args, append([]string{tP}, params...), ret)
	if ret == "" {
		f.emit("llvm.return")
	} else {
		f.emit("llvm.return %s : %s", r, ret)
	}
	m.defs.WriteString(f.finishAdapter(head.String()))
	return sym
}
