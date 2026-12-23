package codegen

import (
	"fmt"
	"go/types"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// Constant map literals, like gc's maplit for large literals: the
// constant entries of a map literal become two private read-only arrays,
// keys and values, and one loop of mapassign and a value copy, instead of
// a mapassign call per entry (tuios fa.init, icons.init, html.init).
//
// The entries are the MapUpdates of a MakeMap in its block, in order, up
// to the first other use of the map; the constant ones before the first
// that is not constant (a run-time key may equal a constant one, and the
// later update wins) run as the loop, at the place of the last of them. Off with MARMOT_LITCOPY=0 (litcopy.go).
//
// MARMOT_MAPLIT_ALL, on by default: when every entry of the literal has a Go constant
// key and no two keys are equal, all the constant entries fold, also those
// after a run-time value (ultraviolet's buildKeysTable starts with one, so
// nothing folded). No entry overwrites another, so the order of the
// updates does not matter: the loop runs at the last folded update, the
// others stay where they are. The keys are checked because updates right
// after the literal (m := map...{...}; m["a"] = x) look the same in SSA.

// minMapLitEntries is the fewest constant entries worth a loop.
const minMapLitEntries = 8

// mapLit is a folded map literal: the loop runs at its last update.
type mapLit struct {
	keys, vals string // private arrays
	n          int64
	mt         *types.Map
}

// findConstMaps folds the constant map literals of f.fn. Stores into the
// images it consumes go into done (litcopy.go).
func (f *funcGen) findConstMaps(s *staticInit, done map[ssa.Instruction]bool) {
	if f.safe(famMapLit) {
		return // the map literal checker rejected a fold of this function
	}
	for _, b := range f.fn.Blocks {
		for _, instr := range b.Instrs {
			mm, ok := instr.(*ssa.MakeMap)
			if !ok {
				continue
			}
			f.constMap(s, mm, done)
		}
	}
	f.checkMapLits(s)
}

// checkMapLits runs the map literal checker (ssacheck.MapLits, with the escape checkers) over
// the folded map literals of f.fn. A reject turns folding off in f.fn in the next pass.
func (f *funcGen) checkMapLits(s *staticInit) {
	if len(f.mapLitChecks) == 0 || !f.m.p.passcheck.On("escape") {
		return
	}
	// The package's static loads are noted on m.static (staticGlobalLoad), or on s itself
	// during the analysis.
	seen := func(ld *ssa.UnOp) bool {
		return s.loadSeen[ld] || f.m.static != nil && f.m.static.loadSeen[ld]
	}
	n, bad := ssacheck.MapLits(f.mapLitChecks, seen, s.isStaticObj)
	f.m.vc.MapLit.Add(int64(n))
	if len(bad) > 0 {
		f.reject(famMapLit, "escape", "folded map literals", bad)
	}
}

func (f *funcGen) constMap(s *staticInit, mm *ssa.MakeMap, done map[ssa.Instruction]bool) {
	b := mm.Block()
	mt := mapTypeOf(mm.Type())
	var ups []*ssa.MapUpdate
	var keys, vals []cv
	// all: the updates of the literal; constKeys: all have constant keys,
	// no two equal.
	var all []*ssa.MapUpdate
	constKeys := true
	seen := map[string]bool{}
	var ops []*ssa.Value
	for _, instr := range b.Instrs {
		u, ok := instr.(*ssa.MapUpdate)
		if !ok || u.Map != ssa.Value(mm) {
			// The literal ends at the first other use of the map: a lookup,
			// len, delete, range, a call, a store or a capture of it. The
			// loop runs at the place of the last folded update, so a read
			// before that place would see the map without the folded
			// entries (maplit_uses.go).
			if _, debug := instr.(*ssa.DebugRef); !debug && usesValue(instr, mm, &ops) {
				break
			}
			continue
		}
		if f.skipInstr[u] || f.fuseSlot[u] != "" {
			break
		}
		all = append(all, u)
		if c, ok := u.Key.(*ssa.Const); !ok || seen[constKey(c)] {
			constKeys = false
		} else {
			seen[constKey(c)] = true
		}
	}
	whole := optMapLitAll && constKeys // MARMOT_MAPLIT_ALL, on by default (lifetime.go)
	for _, u := range all {
		k, ok := s.staticValue(u.Key)
		var v cv
		if ok {
			v, ok = s.staticValue(u.Value)
		}
		if !ok {
			if whole {
				continue // stays a mapassign of its own, in its place
			}
			break
		}
		ups = append(ups, u)
		keys = append(keys, k)
		vals = append(vals, v)
	}
	if len(ups) < minMapLitEntries {
		return
	}
	n := int64(len(ups))
	array := func(t types.Type, elems []cv) string {
		img := s.image(types.NewArray(t, n))
		for i := range elems {
			v := elems[i]
			img.at(i).leaf = &v
		}
		f.m.nstr++
		sym := fmt.Sprintf(".mapc.%d", f.m.nstr)
		f.m.constGlobal(sym, "private", true, s.value(img))
		return sym
	}
	ml := &mapLit{keys: array(mt.Key(), keys), vals: array(mt.Elem(), vals), n: n, mt: mt}
	f.mapLitChecks = append(f.mapLitChecks, ssacheck.MapLit{Map: mm, Folded: ups})
	for _, u := range ups[:len(ups)-1] {
		f.skip(u)
		done[u] = true
	}
	done[ups[len(ups)-1]] = true
	if f.mapLits == nil {
		f.mapLits = map[*ssa.MapUpdate]*mapLit{}
	}
	f.mapLits[ups[len(ups)-1]] = ml
}

// usesValue reports whether instr has v as an operand.
func usesValue(instr ssa.Instruction, v ssa.Value, ops *[]*ssa.Value) bool {
	*ops = instr.Operands((*ops)[:0])
	for _, op := range *ops {
		if op != nil && *op == v {
			return true
		}
	}
	return false
}

// constKey is a key of a Go constant that equal constants share.
func constKey(c *ssa.Const) string {
	if c.Value == nil {
		return "nil"
	}
	return c.Value.ExactString()
}

// mapLitLoop emits the loop of a folded map literal into map m.
func (f *funcGen) mapLitLoop(m string, mapType types.Type, ml *mapLit) {
	kt, vt := f.tm.memType(ml.mt.Key()), f.tm.memType(ml.mt.Elem())
	vsize := f.m.p.opts.Sizes.Sizeof(ml.mt.Elem())
	td := f.typeDesc(mapType)
	keys, vals := f.addressOf(ml.keys), f.addressOf(ml.vals)
	n := f.constInt(ml.n, mlir.I64)
	one := f.constInt(1, mlir.I64)
	zero := f.constInt(0, mlir.I64)
	loop, done := f.newBlock(), f.newBlock()
	f.emit("llvm.br %s(%s : i64)", loop, zero)
	i := f.newVal()
	f.b.WriteString("  " + loop + "(" + i + ": i64):\n")
	slot := f.rtcall("mapassign", td, m, f.gepDyn(keys, kt, i))
	if vsize > 0 {
		src := f.gepDyn(vals, vt, i)
		f.wbCopy(slot, src, ml.mt.Elem(), vsize)
		f.memmove(slot, src, vsize, ml.mt.Elem())
	}
	next := f.op("llvm.add %s, %s : i64", i, one)
	more := f.op("llvm.icmp \"ult\" %s, %s : i64", next, n)
	// MARMOT_MAPLIT_ALL, on by default: not unrolled. The loop is there for size, and
	// LLVM unrolls a short one back into a mapassign call per entry.
	if optMapLitAll {
		f.emit("llvm.cond_br %s, %s(%s : i64), %s {loop_annotation = #llvm.loop_annotation<unroll = #llvm.loop_unroll<disable = true>>}", more, loop, next, done)
	} else {
		f.emit("llvm.cond_br %s, %s(%s : i64), %s", more, loop, next, done)
	}
	f.b.WriteString("  " + done + ":\n")
}
