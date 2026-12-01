package model

// mapiter: iteration over a map while the loop body deletes, inserts, updates and clears
// (lib/src/runtime/map.go: mapiterinit, mapiternext, mapdelete, mapassign, grow, resize,
// insertNew, find, mapclear, at a2ca7475 where a compiled range calls mapiternext at the head
// of each round and reads the entry after it). The table, its probe order, the deleted and
// empty markers, growthLeft, the rehash of grow, and the iterator's walk over its own array
// (and the lookup it does once the table was rebuilt) are transcribed; groups have 2 slots
// here (8 in the code), keys are small integers with every assignment of home groups.
//
// Checked for every start offset and every body of up to 3 operations: no key is produced
// twice; a produced key is in the map at that moment, with its current element (so an entry
// deleted before it is reached is never produced); every key in the map for the whole loop is
// produced. The order before a2ca7475 (the iterator advanced before the body, the entry read
// after it) is caught.

import (
	"fmt"
	"strings"
	"testing"
)

const mGroupSlots = 2

const (
	slEmpty = iota
	slDeleted
	slFull
)

type mslot struct{ st, k, v int }

type mtable struct {
	slots                       []mslot
	mask                        int
	growthLeft, tombstones, cnt int
	clearSeq                    int
	home                        []int // home group bits of each key (hash >> 7)
}

func (m *mtable) clone() *mtable {
	t := *m
	t.slots = append([]mslot(nil), m.slots...)
	return &t
}

// find: the slot index of k, or -1 (map.go find)
func (m *mtable) find(k int) int {
	if m.slots == nil {
		return -1
	}
	g := m.home[k] & m.mask
	for i := 1; i <= m.mask+2; i++ {
		empty := false
		for s := 0; s < mGroupSlots; s++ {
			sl := m.slots[g*mGroupSlots+s]
			if sl.st == slFull && sl.k == k {
				return g*mGroupSlots + s
			}
			empty = empty || sl.st == slEmpty
		}
		if empty {
			return -1
		}
		g = (g + i) & m.mask
	}
	panic("find: no group with an empty slot")
}

func (m *mtable) groupHasEmpty(g int) bool {
	for s := 0; s < mGroupSlots; s++ {
		if m.slots[g*mGroupSlots+s].st == slEmpty {
			return true
		}
	}
	return false
}

// del: mapdelete
func (m *mtable) del(k int) {
	if m.cnt == 0 {
		return
	}
	j := m.find(k)
	if j < 0 {
		return
	}
	if m.groupHasEmpty(j / mGroupSlots) {
		m.slots[j] = mslot{st: slEmpty}
		m.growthLeft++
	} else {
		m.slots[j] = mslot{st: slDeleted}
		m.tombstones++
	}
	m.cnt--
}

// resize: a new array, every full slot of the old one inserted in order (insertNew); it
// returns the old array
func (m *mtable) resize(n int) []mslot {
	old := m.slots
	m.slots = make([]mslot, n*mGroupSlots)
	m.mask = n - 1
	m.growthLeft = n * mGroupSlots * 7 / 8
	m.tombstones = 0
	for _, sl := range old {
		if sl.st != slFull {
			continue
		}
		g := m.home[sl.k] & m.mask
		for i := 1; ; i++ {
			placed := false
			for s := 0; s < mGroupSlots; s++ {
				if j := g*mGroupSlots + s; m.slots[j].st != slFull {
					m.slots[j] = mslot{slFull, sl.k, sl.v}
					m.growthLeft--
					placed = true
					break
				}
			}
			if placed {
				break
			}
			g = (g + i) & m.mask
		}
	}
	return old
}

// assign: mapassign of k with element v; onResize sees each old array
func (m *mtable) assign(k, v int, onResize func(old []mslot)) {
	for {
		if m.slots == nil {
			m.resize(1)
		}
		g := m.home[k] & m.mask
		ins := -1
		for i := 1; ; i++ {
			empty := false
			for s := 0; s < mGroupSlots; s++ {
				j := g*mGroupSlots + s
				sl := m.slots[j]
				if sl.st == slFull && sl.k == k {
					m.slots[j].v = v
					return
				}
				if ins < 0 && sl.st != slFull {
					ins = j
				}
				empty = empty || sl.st == slEmpty
			}
			if empty {
				break
			}
			g = (g + i) & m.mask
		}
		wasEmpty := m.slots[ins].st == slEmpty
		if wasEmpty && m.growthLeft == 0 {
			n := m.mask + 1 // grow
			if m.tombstones < m.cnt {
				n *= 2
			}
			onResize(m.resize(n))
			continue
		}
		if wasEmpty {
			m.growthLeft--
		} else {
			m.tombstones--
		}
		m.slots[ins] = mslot{slFull, k, v}
		m.cnt++
		return
	}
}

// clear: mapclear, in place
func (m *mtable) clear() {
	if m.slots == nil {
		return
	}
	for j := range m.slots {
		m.slots[j] = mslot{st: slEmpty}
	}
	m.cnt, m.tombstones = 0, 0
	m.growthLeft = (m.mask + 1) * mGroupSlots * 7 / 8
	m.clearSeq++
}

// miter: hiter
type miter struct {
	own      []mslot // the array the iteration started on, once the map has another one
	rebuilt  bool
	mask     int
	start, i int
	clearSeq int
	none     bool // the map had no array at the start
}

// next: mapiternext; the slot found (array index, and for a rebuilt table the current
// slot of the key), ok false at the end
func (it *miter) next(m *mtable) (j, cur int, ok bool) {
	if it.none {
		return 0, 0, false
	}
	total := (it.mask + 1) * mGroupSlots
	for it.i < total {
		j := (it.start + it.i) & (total - 1)
		it.i++
		arr := m.slots
		if it.rebuilt {
			arr = it.own
		}
		if arr[j].st != slFull {
			continue
		}
		if it.rebuilt {
			c := m.find(arr[j].k)
			if c < 0 {
				continue
			}
			return j, c, true
		}
		return j, j, true
	}
	return 0, 0, false
}

type mrun struct {
	m        *mtable
	it       miter
	produced []bool
	whole    []bool // in the map for the whole loop so far
	ops      int
	trace    []string
}

func (r *mrun) clone() *mrun {
	t := *r
	t.m = r.m.clone()
	t.it.own = r.it.own
	t.produced = append([]bool(nil), r.produced...)
	t.whole = append([]bool(nil), r.whole...)
	t.trace = append([]string(nil), r.trace...)
	return &t
}

type mapCfg struct {
	keys, groups, maxOps int
	before               bool // the order before a2ca7475: the entry is read after the body
}

// body: every operation the body may run (or none), applied to r
func (r *mrun) bodies(c mapCfg) []*mrun {
	out := []*mrun{r.clone()}
	if r.ops >= c.maxOps {
		return out
	}
	for op := 0; op < 2*c.keys+1; op++ {
		t := r.clone()
		t.ops++
		onResize := func(old []mslot) {
			if !t.it.rebuilt {
				t.it.own, t.it.rebuilt = old, true
			}
		}
		switch {
		case op < c.keys:
			t.m.del(op)
			t.whole[op] = false
			t.trace = append(t.trace, fmt.Sprintf("delete %d", op))
		case op < 2*c.keys:
			k := op - c.keys
			t.m.assign(k, 100+t.ops, onResize)
			t.trace = append(t.trace, fmt.Sprintf("m[%d] = %d", k, 100+t.ops))
		default:
			t.m.clear()
			for k := range t.whole {
				t.whole[k] = false
			}
			t.trace = append(t.trace, "clear")
		}
		out = append(out, t)
	}
	return out
}

// produce checks one produced entry
func (r *mrun) produce(k, v int) string {
	if k < 0 {
		return "a cleared slot is produced (key zero)"
	}
	if r.produced[k] {
		return fmt.Sprintf("key %d produced twice", k)
	}
	r.produced[k] = true
	j := r.m.find(k)
	if j < 0 {
		return fmt.Sprintf("key %d produced but not in the map", k)
	}
	if r.m.slots[j].v != v {
		return fmt.Sprintf("key %d produced with element %d, the map holds %d", k, v, r.m.slots[j].v)
	}
	return ""
}

// round: the compiled range from the current state to the end; the first violation, or ""
func (r *mrun) loop(c mapCfg) string {
	if c.before {
		return r.loopBefore(c)
	}
	j, cur, ok := r.it.next(r.m)
	if !ok {
		for k, w := range r.whole {
			if w && !r.produced[k] {
				return fmt.Sprintf("key %d was in the map for the whole loop and is not produced", k)
			}
		}
		return ""
	}
	_ = j
	sl := r.m.slots[cur]
	r.trace = append(r.trace, fmt.Sprintf("produce %d:%d", sl.k, sl.v))
	if e := r.produce(sl.k, sl.v); e != "" {
		return e
	}
	for _, t := range r.bodies(c) {
		if e := t.loop(c); e != "" {
			return e + " after: " + strings.Join(t.trace, ", ")
		}
	}
	return ""
}

// loopBefore: the iterator is advanced, then the body runs, then the entry is read
func (r *mrun) loopBefore(c mapCfg) string {
	j, cur, ok := r.it.next(r.m)
	if !ok {
		return ""
	}
	for _, t := range r.bodies(c) {
		arr := t.m.slots
		idx := cur
		if t.it.rebuilt && !r.it.rebuilt {
			// the table was rebuilt in this body: the pointer is into the old array
			arr, idx = t.it.own, j
		}
		sl := arr[idx]
		k, v := sl.k, sl.v
		if sl.st != slFull {
			k = -1
		}
		if e := t.produce(k, v); e != "" {
			return e + " after: " + strings.Join(t.trace, ", ")
		}
		if e := t.loopBefore(c); e != "" {
			return e
		}
	}
	return ""
}

// mapCheck: every assignment of home groups, every initial key set (keys 0..n-1 inserted in
// order), every start offset
func mapCheck(c mapCfg) (string, int) {
	runs := 0
	homes := make([]int, c.keys)
	var rec func(i int) string
	rec = func(i int) string {
		if i < c.keys {
			for h := 0; h < 4; h++ {
				homes[i] = h
				if e := rec(i + 1); e != "" {
					return e
				}
			}
			return ""
		}
		for n := 0; n <= c.keys; n++ {
			m := &mtable{home: append([]int(nil), homes...)}
			m.resize(c.groups)
			for k := 0; k < n; k++ {
				m.assign(k, k, func([]mslot) {})
			}
			total := (m.mask + 1) * mGroupSlots
			for start := 0; start < total; start++ {
				r := &mrun{m: m.clone(), produced: make([]bool, c.keys), whole: make([]bool, c.keys)}
				for k := 0; k < n; k++ {
					r.whole[k] = true
				}
				r.it = miter{mask: m.mask, start: start, clearSeq: m.clearSeq}
				runs++
				if e := r.loop(c); e != "" {
					return fmt.Sprintf("homes %v, %d keys, start %d: %s", homes, n, start, e)
				}
			}
		}
		return ""
	}
	return rec(0), runs
}

func TestMapIter(t *testing.T) {
	for _, c := range []mapCfg{{keys: 3, groups: 1, maxOps: 3}, {keys: 3, groups: 2, maxOps: 3}, {keys: 4, groups: 2, maxOps: 2}} {
		e, n := mapCheck(c)
		t.Logf("%+v: %d iterations", c, n)
		if e != "" {
			t.Errorf("%+v: %s", c, e)
		}
	}
}

func TestMapIterBeforeA2ca7475(t *testing.T) {
	e, _ := mapCheck(mapCfg{keys: 3, groups: 1, maxOps: 2, before: true})
	if e == "" {
		t.Fatal("the order before a2ca7475 shows no wrong entry: the model misses the bug")
	}
	t.Log("caught:", e)
}
