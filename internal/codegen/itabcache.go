package codegen

import (
	"fmt"
	"go/types"
	"os"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
)

// Per-site itab caches (MARMOT_ITABCACHE=1, off by default).
//
// Without the switch, every assertion to a non-empty interface (x.(I), its
// comma-ok form, a type switch case I, a conversion between interface types)
// calls runtime.assertE2I or assertE2I2, and those probe the global itab
// table each time. gc gives such a site a cache of its own and checks it
// inline. With the switch, each site gets itabCacheSlots pointer slots of
// zeroed writable data, named after the function that holds the site (so
// every copy of a shared function names them alike), and this code:
//
//	e := atomic load acquire of slot[hash(typ)]
//	hit := e != nil && e.typ == typ && e.inter == I
//	if hit && e.flags&itabBad == 0 { itab = e }
//	else if hit && commaok          { itab = nil }  // cached negative result
//	else { itab = runtime.assertE2I[2]Cache(inter, typ, &slot[hash(typ)]) }
//
// A hit checks the interface word too: the slot arrays of a shared
// function (a generic instance, a wrapper) are linkonce_odr and shared by
// name between its copies, and two copies need not number their sites alike
// (a pass may fold an assertion away in one copy only). With both words
// checked, two sites that share an array can only miss more often.
//
// The runtime functions do what assertE2I and assertE2I2 do, and also store
// the itab they found, good or bad, in the slot (lib/src/runtime/itabcache.go
// says why a slot cannot pair a type with the wrong itab, and why the slots
// need no GC scanning). backend/lib/Dialect/Go/GoToLLVM.cpp emits the same
// code for go.type_assert.
var optItabCache = os.Getenv("MARMOT_ITABCACHE") == "1"

// itabCacheRuntime are the runtime functions that only cache sites call.
// Without the switch they are not compiled, so the runtime, and every
// program, builds to the same bytes as without the cache.
var itabCacheRuntime = map[string]bool{"lookupItab": true, "assertE2ICache": true, "assertE2I2Cache": true}

// itabCacheSlots is the number of slots of one site: a type switch or
// fmt's handleMethods sees a few dynamic types at one site.
const itabCacheSlots = 4

// itabCached returns the itab for converting a value of dynamic type typ
// (nil for a nil interface) to the non-empty interface type at. With commaOk
// the result is nil when typ is nil or does not implement at; without it
// those cases panic as runtime.assertE2I does.
func (f *funcGen) itabCached(at types.Type, typ string, commaOk bool) string {
	f.nItabCache++
	sym := fmt.Sprintf("%s$itabc%d", f.statSym, f.nItabCache)
	if !f.m.defined[sym] {
		f.m.constGlobal(sym, "linkonce_odr", false, cZero(mlir.Array(itabCacheSlots, mlir.Ptr)))
	}
	ps := f.m.p.ptrSize()
	want := f.typeDesc(at)
	// The slot index mixes bits 3 and up of the descriptor address.
	ti := f.op("llvm.ptrtoint %s : %s to i64", typ, f.pty(typ))
	h := f.op("llvm.xor %s, %s : i64",
		f.op("llvm.lshr %s, %s : i64", ti, f.constInt(3, mlir.I64)),
		f.op("llvm.lshr %s, %s : i64", ti, f.constInt(7, mlir.I64)))
	idx := f.op("llvm.and %s, %s : i64", h, f.constInt(itabCacheSlots-1, mlir.I64))
	base := f.addressOf(sym)
	slot := f.derived(base, f.op("llvm.getelementptr %s[%s] : (!llvm.ptr, i64) -> !llvm.ptr, !llvm.ptr", base, idx))
	e := f.op("llvm.load %s atomic acquire {alignment = %d : i64} : !llvm.ptr -> %s", slot, ps, tP)
	n := f.null()
	nonNil := f.op("llvm.icmp \"ne\" %s, %s : %s", e, n, tP)
	chk, hit, slow, done := f.newBlock(), f.newBlock(), f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s weights([1000, 1]), %s, %s", nonNil, chk, slow)

	fmt.Fprintf(f.b, "  %s:\n", chk)
	ei := f.op("llvm.load %s "+f.ptrAlign()+" : %s -> %s", e, f.pty(e), tP)
	et := f.op("llvm.load %s "+f.ptrAlign()+" : %s -> %s", f.gepByte(e, ps), f.pty(e), tP)
	same := f.op("llvm.and %s, %s : i1",
		f.op("llvm.icmp \"eq\" %s, %s : %s", et, typ, tP),
		f.op("llvm.icmp \"eq\" %s, %s : %s", ei, f.gcv(want), tP))
	f.emit("llvm.cond_br %s weights([1000, 1]), %s, %s", same, hit, slow)

	fmt.Fprintf(f.b, "  %s:\n", hit)
	flags := f.op("llvm.load %s {alignment = 4 : i64} : %s -> i32", f.gepByte(e, 2*ps+4), f.pty(e))
	bad := f.op("llvm.icmp \"ne\" %s, %s : i32", f.op("llvm.and %s, %s : i32", flags, f.constInt(1, mlir.I32)), f.constInt(0, mlir.I32))
	if commaOk {
		r := f.op("llvm.select %s, %s, %s : i1, %s", bad, n, e, tP)
		f.emit("llvm.br %s(%s : %s)", done, r, tP)
	} else {
		f.emit("llvm.cond_br %s weights([1, 1000]), %s, %s(%s : %s)", bad, slow, done, e, tP)
	}

	fmt.Fprintf(f.b, "  %s:\n", slow)
	name := "assertE2ICache"
	if commaOk {
		name = "assertE2I2Cache"
	}
	r := f.rtcall(name, want, typ, slot)
	f.emit("llvm.br %s(%s : %s)", done, r, tP)

	res := f.newVal()
	fmt.Fprintf(f.b, "  %s(%s: %s):\n", done, res, tP)
	return res
}
