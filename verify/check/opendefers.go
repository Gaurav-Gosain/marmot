package main

// opendefers.go: ties verify/lean/Defer.lean (runner_order, runner_once) to the emitted MLIR.
// Open-coded defers keep a pending bitmask in the frame: defer number i sets bit 1<<i, and
// both the runner (F$opendeferN, called by the runtime on panic and Goexit) and the inline
// exit sequence before each return run the pending defers. The Lean model needs each of them
// to take bits from the highest down, to clear a bit in the mask before its call (so a
// re-entry after a panic in the call does not run it again), and to run nothing that is not
// pending. This checker walks every path of the runner and of the parent function, with
// the mask as the only state it reads:
//   - set:   store (load P | C) to P, a defer statement (P is the mask pointer)
//   - test:  cond_br on (load P & C) != 0
//   - clear: store (load P & ^C) to P
//   - call:  any call but runtime.getg and runtime.deferreturn
// Once a path has tested or cleared a bit since the last set, it is in the exit sequence,
// and there: tests and clears go strictly from the highest bit down; the true edge of a
// test of C clears C next; every call follows its own clear (no call runs with no bit
// cleared for it); and in the parent, no path returns with a bit that may still be pending.
// The runner tests exactly the bits its parent sets.

import (
	"fmt"
	"math/bits"
	"os"
	"sort"
	"strings"
)

type odResult struct {
	runners, parents, defers int
	bad                      []string
}

const odTop = int64(1) << 62

type odState struct {
	lastTest, lastClear, expect int64
	armed, exit, print          bool
	pending                     uint64
}

type odFunc struct {
	f       *Func
	mask    string // the mask pointer
	runner  bool
	sets    uint64 // bits set by defer statements (parent)
	tests   uint64 // bits tested (runner)
	bad     map[string]bool
	visited map[string]bool
}

func single(c int64) bool { return c > 0 && c&(c-1) == 0 }

// maskOperand: v is (load mask & K) or (load mask | K) for op name; returns K
func (o *odFunc) maskOperand(v, name string) (int64, bool) {
	d := o.f.Def[v]
	if d == nil || d.Name != name || len(d.Operands) != 2 {
		return 0, false
	}
	for i := range 2 {
		l := o.f.Def[d.Operands[i]]
		if l == nil || l.Name != "llvm.load" || len(l.Operands) != 1 || l.Operands[0] != o.mask {
			continue
		}
		if k, _, ok := o.f.Const(d.Operands[1-i]); ok {
			return k, true
		}
	}
	return 0, false
}

func (o *odFunc) isLoadMask(v string) bool {
	l := o.f.Def[v]
	return l != nil && l.Name == "llvm.load" && len(l.Operands) == 1 && l.Operands[0] == o.mask
}

func (o *odFunc) fail(format string, a ...any) {
	o.bad[o.f.Name+": "+fmt.Sprintf(format, a...)] = true
}

func callee(op *Op) string {
	t := strings.TrimSpace(op.Text)
	if i := strings.IndexByte(t, '('); i > 0 {
		t = t[:i]
	}
	// a calling convention comes first: "preserve_allcc @rt_card_range"
	if i := strings.LastIndexByte(t, ' '); i >= 0 {
		t = t[i+1:]
	}
	return t
}

func (o *odFunc) walk(b *Block, from int, s odState) {
	key := fmt.Sprintf("%s/%d/%v", b.Name, from, s)
	if o.visited[key] {
		return
	}
	o.visited[key] = true
	for _, op := range b.Ops[from:] {
		switch op.Name {
		case "llvm.store":
			if len(op.Operands) != 2 || op.Operands[1] != o.mask {
				continue
			}
			v := op.Operands[0]
			if k, ok := o.maskOperand(v, "llvm.or"); ok && single(k) {
				s = odState{lastTest: odTop, lastClear: odTop, pending: s.pending | uint64(k)}
				o.sets |= uint64(k)
				continue
			}
			if k, ok := o.maskOperand(v, "llvm.and"); ok && k < 0 && single(^k) {
				c := ^k
				if s.expect != 0 && s.expect != c {
					o.fail("in %s, the test of bit %d is followed by a clear of bit %d", b.Name, s.expect, c)
				}
				if c >= s.lastClear || c > s.lastTest {
					o.fail("in %s, bit %d is cleared after a lower bit (order is not highest first)", b.Name, c)
				}
				s.lastClear, s.lastTest = c, min(s.lastTest, c)
				s.expect, s.armed, s.exit = 0, true, true
				s.pending &^= uint64(c)
				continue
			}
			if k, _, ok := o.f.Const(v); ok && k == 0 {
				s = odState{lastTest: odTop, lastClear: odTop}
				continue
			}
			o.fail("in %s, a store to the defer mask is not a set, a clear or zero: %s", b.Name, op.Text)
		case "llvm.call":
			c := callee(op)
			if c == "@runtime.getg" || c == "@runtime.deferreturn" {
				continue
			}
			if !s.exit {
				continue
			}
			// a deferred println is one call: printlock, the print calls, printunlock
			if s.print {
				s.print = c != "@runtime.printunlock"
				continue
			}
			if s.expect != 0 {
				o.fail("in %s, %s runs before the tested bit %d is cleared", b.Name, c, s.expect)
			} else if !s.armed {
				o.fail("in %s, %s runs in the exit sequence with no bit cleared for it", b.Name, c)
			}
			s.armed = false
			s.print = c == "@runtime.printlock"
		case "llvm.return":
			if !o.runner && s.pending != 0 {
				o.fail("in %s, the function returns with defer bits %#x pending", b.Name, s.pending)
			}
			return
		case "llvm.cond_br":
			if len(b.Succs) != 2 || len(op.Operands) < 1 {
				break
			}
			t, f := s, s
			if ic := o.f.Def[op.Operands[0]]; ic != nil && ic.Name == "llvm.icmp" && strings.Contains(ic.Text, `"ne"`) && len(ic.Operands) == 2 {
				z, _, zok := o.f.Const(ic.Operands[1])
				if zok && z == 0 {
					if k, ok := o.maskOperand(ic.Operands[0], "llvm.and"); ok && single(k) {
						if k >= s.lastTest || k >= s.lastClear {
							o.fail("in %s, bit %d is tested after a lower bit (order is not highest first)", b.Name, k)
						}
						if s.expect != 0 {
							o.fail("in %s, bit %d is tested before the tested bit %d is cleared", b.Name, k, s.expect)
						}
						o.tests |= uint64(k)
						t.lastTest, f.lastTest = k, k
						t.exit, f.exit = true, true
						t.expect = k
						f.pending &^= uint64(k)
					} else if o.isLoadMask(ic.Operands[0]) {
						f.pending = 0
					}
				}
			}
			for i, st := range []odState{t, f} {
				if n := o.f.ByName[b.Succs[i].Block]; n != nil {
					o.walk(n, 0, st)
				}
			}
			return
		case "llvm.br", "llvm.switch":
			for _, sc := range b.Succs {
				if n := o.f.ByName[sc.Block]; n != nil {
					o.walk(n, 0, s)
				}
			}
			return
		}
	}
}

// CheckOpenDefers checks every runner and every parent function in an llvm dialect file.
func CheckOpenDefers(path string) (odResult, error) {
	var r odResult
	fh, err := os.Open(path)
	if err != nil {
		return r, err
	}
	defer fh.Close()
	fns, err := Parse(fh)
	if err != nil {
		return r, fmt.Errorf("%s: %v", path, err)
	}
	byName := map[string]*Func{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	bad := map[string]bool{}
	sets := map[string]uint64{}
	tests := map[string]uint64{}
	runners := map[string][]string{} // parent -> its runners
	for _, f := range fns {
		i := strings.Index(f.Name, "$opendefer")
		if i < 0 {
			continue
		}
		parent := f.Name[:i]
		runners[parent] = append(runners[parent], f.Name)
		// the mask pointer: the load of ctx[8]
		mask := ""
		for _, op := range f.Blocks[0].Ops {
			if op.Name == "llvm.getelementptr" && len(op.Results) == 1 && strings.Contains(op.Text, "[8]") && len(op.Operands) == 1 {
				if _, isArg := f.FArg[op.Operands[0]]; !isArg {
					continue
				}
				for _, u := range f.Blocks[0].Ops {
					if u.Name == "llvm.load" && len(u.Operands) == 1 && u.Operands[0] == op.Results[0] && len(u.Results) == 1 {
						mask = u.Results[0]
					}
				}
			}
		}
		if mask == "" {
			bad[f.Name+": no defer mask (a load of ctx[8]) in the entry block"] = true
			continue
		}
		o := &odFunc{f: f, mask: mask, runner: true, bad: bad, visited: map[string]bool{}}
		o.walk(f.Blocks[0], 0, odState{lastTest: odTop, lastClear: odTop, pending: ^uint64(0)})
		if o.sets != 0 {
			o.fail("the runner sets defer bits %#x", o.sets)
		}
		tests[parent] |= o.tests
		r.runners++
	}
	for parent := range runners {
		f := byName[parent]
		if f == nil {
			bad[parent+": the function of runner "+runners[parent][0]+" is not in the file"] = true
			continue
		}
		masks := parentMasks(f, runners[parent])
		if len(masks) != 1 {
			bad[fmt.Sprintf("%s: %d defer masks (stored at offset 8 of the frame that names the runner), want 1", parent, len(masks))] = true
			continue
		}
		for m := range masks {
			o := &odFunc{f: f, mask: m, bad: bad, visited: map[string]bool{}}
			o.walk(f.Blocks[0], 0, odState{lastTest: odTop, lastClear: odTop})
			sets[parent] = o.sets
			r.defers += bits.OnesCount64(o.sets)
		}
		if sets[parent] != tests[parent] {
			bad[fmt.Sprintf("%s: the function sets defer bits %#x but its runner tests %#x", parent, sets[parent], tests[parent])] = true
		}
		r.parents++
	}
	for b := range bad {
		r.bad = append(r.bad, b)
	}
	sort.Strings(r.bad)
	return r, nil
}

// parentMasks: the defer mask of a parent function is the pointer it stores at offset 8 of
// the defer frame whose first word is the runner (store @runner, F; F[8] = mask). It does
// not use the exit sequence, which a function that never returns does not have.
func parentMasks(f *Func, runners []string) map[string]bool {
	isRunner := map[string]bool{}
	for _, r := range runners {
		isRunner["@"+r] = true
	}
	frames := map[string]bool{}
	for _, b := range f.Blocks {
		for _, op := range b.Ops {
			if op.Name != "llvm.store" || len(op.Operands) != 2 {
				continue
			}
			if a := f.Def[op.Operands[0]]; a != nil && a.Name == "llvm.mlir.addressof" && isRunner[strings.ReplaceAll(strings.Fields(a.Text)[0], `"`, "")] {
				frames[op.Operands[1]] = true
			}
		}
	}
	masks := map[string]bool{}
	for _, b := range f.Blocks {
		for _, op := range b.Ops {
			if op.Name != "llvm.store" || len(op.Operands) != 2 {
				continue
			}
			g := f.Def[op.Operands[1]]
			if g != nil && g.Name == "llvm.getelementptr" && len(g.Operands) == 1 && frames[g.Operands[0]] && strings.Contains(g.Text, "[8]") {
				masks[op.Operands[0]] = true
			}
		}
	}
	return masks
}
