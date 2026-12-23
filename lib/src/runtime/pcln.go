// The pc table: function names, files and lines for code addresses, which
// the compiler writes into the binary (versions 2 to 6; version 3 adds the
// inline trees that give the frames of inlined calls, versions 4 to 6 the stack
// maps, which only the C core reads). It serves
// runtime.Caller, runtime.Callers frames, FuncForPC and panic tracebacks.
//
// The table is read in place; lookups allocate nothing except when a name
// or file is returned as one string (prefix and rest are stored apart).
// Pure file.

package runtime

import "unsafe"

// pclnTable is a decoded header of the pc table.
type pclnTable struct {
	data    unsafe.Pointer // the table bytes
	size    uintptr
	base    uintptr // runtime address that function starts are relative to
	nfuncs  uint32
	nfiles  uint32
	ndirs   uint32
	npkgs   uint32
	quantum uint32
	textEnd uint32
	funcOff uint32
	fileOff uint32
	dirOff  uint32
	pkgOff  uint32
	lineOff uint32
	strOff  uint32
	// Version 3 inline trees; ninl is 0 in version 2.
	ninl      uint32
	inlIdxOff uint32
	inlOff    uint32
	// homePC's cache of out-of-line lookups, direct mapped.
	home [8]homeEntry
}

func (t *pclnTable) u32(off uint32) uint32 {
	p := unsafe.Add(t.data, uintptr(off))
	return uint32(*(*uint8)(p)) | uint32(*(*uint8)(unsafe.Add(p, 1)))<<8 |
		uint32(*(*uint8)(unsafe.Add(p, 2)))<<16 | uint32(*(*uint8)(unsafe.Add(p, 3)))<<24
}

func (t *pclnTable) byteAt(off uint32) uint8 {
	return *(*uint8)(unsafe.Add(t.data, uintptr(off)))
}

func (t *pclnTable) uvarint(off uint32) (uint32, uint32) {
	var v uint32
	var s uint
	for {
		c := t.byteAt(off)
		off++
		v |= uint32(c&0x7f) << s
		s += 7
		if c < 0x80 || s >= 35 {
			return v, off
		}
	}
}

// pclnInit checks the header of the table at data and fills t. It reports
// false for a missing or unknown table.
func (t *pclnTable) init(data unsafe.Pointer, size, base uintptr) bool {
	const hdr = 8 + 13*4
	if data == nil || size < hdr {
		return false
	}
	magic := "MRMTPCLN"
	for i := 0; i < len(magic); i++ {
		if *(*uint8)(unsafe.Add(data, i)) != magic[i] {
			return false
		}
	}
	t.data, t.size, t.base = data, size, base
	version := t.u32(8)
	if version < 2 || version > 6 {
		return false
	}
	if version >= 3 {
		if size < hdr+12 {
			return false
		}
		t.ninl = t.u32(60)
		t.inlIdxOff = t.u32(64)
		t.inlOff = t.u32(68)
		if uintptr(t.inlIdxOff)+uintptr(t.ninl)*8 > size {
			return false
		}
	}
	t.nfuncs = t.u32(12)
	t.nfiles = t.u32(16)
	t.ndirs = t.u32(20)
	t.npkgs = t.u32(24)
	t.quantum = t.u32(28)
	t.textEnd = t.u32(32)
	t.funcOff = t.u32(36)
	t.fileOff = t.u32(40)
	t.dirOff = t.u32(44)
	t.pkgOff = t.u32(48)
	t.lineOff = t.u32(52)
	t.strOff = t.u32(56)
	return uintptr(t.funcOff)+uintptr(t.nfuncs)*12 <= size && uintptr(t.strOff) <= size
}

// funcStart returns the start offset of function k.
func (t *pclnTable) funcStart(k uint32) uint32 { return t.u32(t.funcOff + 12*k) }

// findFunc returns the index of the function holding offset off.
func (t *pclnTable) findFunc(off uint32) (uint32, bool) {
	if t.nfuncs == 0 || off >= t.textEnd || off < t.funcStart(0) {
		return 0, false
	}
	lo, hi := uint32(0), t.nfuncs // invariant: start(lo) <= off, start(hi) > off
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		if t.funcStart(mid) <= off {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo, true
}

// cstr returns the NUL terminated string at strOff+off without copying.
func (t *pclnTable) cstr(off uint32) string {
	p := unsafe.Add(t.data, uintptr(t.strOff)+uintptr(off))
	n := 0
	for *(*uint8)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return unsafe.String((*byte)(p), n)
}

// record splits the prefixed string record at off into its prefix (from
// the table of string offsets at tab) and the rest.
func (t *pclnTable) record(off, tab, ntab uint32) (prefix, rest string) {
	rec := t.cstr(off)
	idx, n := t.uvarint(t.strOff + off)
	rest = rec[n-(t.strOff+off):]
	if idx >= 1 && idx <= ntab {
		prefix = t.cstr(t.u32(tab + 4*(idx-1)))
	}
	return prefix, rest
}

// funcName returns the name of function k as package prefix and rest.
func (t *pclnTable) funcName(k uint32) (string, string) {
	return t.record(t.u32(t.funcOff+12*k+4), t.pkgOff, t.npkgs)
}

// fileName returns file f as directory prefix and rest.
func (t *pclnTable) fileName(f uint32) (string, string) {
	if f >= t.nfiles {
		return "", "?"
	}
	return t.record(t.u32(t.fileOff+4*f), t.dirOff, t.ndirs)
}

// line returns the file index and line of offset off in function k.
func (t *pclnTable) line(k, off uint32) (file, line uint32) {
	i := t.lineOff + t.u32(t.funcOff+12*k+8)
	n, i := t.uvarint(i)
	line, i = t.uvarint(i)
	file, i = t.uvarint(i)
	pc := t.funcStart(k)
	l, f := line, file
	for ; n > 0; n-- {
		var d, z uint32
		d, i = t.uvarint(i)
		z, i = t.uvarint(i)
		v := int32(z>>1) ^ -int32(z&1)
		changed := v & 1
		pc += d * t.quantum
		l = uint32(int32(l) + (v-changed)/2)
		if changed != 0 {
			f, i = t.uvarint(i)
		}
		if pc > off {
			break
		}
		line, file = l, f
	}
	return file, line
}

// pcInfo describes a code address.
type pcInfo struct {
	entry      uintptr // start address of the function
	namePrefix string
	name       string
	filePrefix string
	file       string
	line       int
}

// lookup describes pc, an address inside a function (callers pass a
// return address minus one).
func (t *pclnTable) lookup(pc uintptr) (pcInfo, bool) {
	if t.data == nil || pc < t.base || pc-t.base >= 1<<32 {
		return pcInfo{}, false
	}
	off := uint32(pc - t.base)
	k, ok := t.findFunc(off)
	if !ok {
		return pcInfo{}, false
	}
	var r pcInfo
	r.entry = t.base + uintptr(t.funcStart(k))
	r.namePrefix, r.name = t.funcName(k)
	f, l := t.line(k, off)
	if l != 0 {
		// Line 0: a function without line information (C code of the
		// runtime core), listed by name only.
		r.filePrefix, r.file = t.fileName(f)
	}
	r.line = int(l)
	return r, true
}

// inlineTree returns the offset of the inline tree of function k, or
// false if k has no inlined calls.
func (t *pclnTable) inlineTree(k uint32) (uint32, bool) {
	lo, hi := uint32(0), t.ninl
	for lo < hi {
		mid := lo + (hi-lo)/2
		fk := t.u32(t.inlIdxOff + 8*mid)
		switch {
		case fk == k:
			return t.inlOff + t.u32(t.inlIdxOff+8*mid+4), true
		case fk < k:
			lo = mid + 1
		default:
			hi = mid
		}
	}
	return 0, false
}

// inlNode is one inlined call of an inline tree.
type inlNode struct {
	parent  uint32 // 0: the function itself; k: node k-1
	nameRec uint32
	file    uint32
	line    uint32
}

// inlNodeAt decodes node idx (0-based) of the tree whose node list starts
// at off (after the node count).
func (t *pclnTable) inlNodeAt(off, idx uint32) inlNode {
	var n inlNode
	for i := uint32(0); i <= idx; i++ {
		n.parent, off = t.uvarint(off)
		n.nameRec, off = t.uvarint(off)
		n.file, off = t.uvarint(off)
		n.line, off = t.uvarint(off)
	}
	return n
}

// inlineNode returns the 1-based node of the innermost inlined call that
// covers offset off in function k, the node list offset, or 0.
func (t *pclnTable) inlineNode(k, off uint32) (node, nodes uint32) {
	tree, ok := t.inlineTree(k)
	if !ok {
		return 0, 0
	}
	n, i := t.uvarint(tree)
	nodes = i
	for j := uint32(0); j < n; j++ { // skip the nodes
		for f := 0; f < 4; f++ {
			_, i = t.uvarint(i)
		}
	}
	nr, i := t.uvarint(i)
	at := t.funcStart(k)
	for j := uint32(0); j < nr; j++ {
		var gap, l, nd uint32
		gap, i = t.uvarint(i)
		l, i = t.uvarint(i)
		nd, i = t.uvarint(i)
		lo := at + gap*t.quantum
		at = lo + l*t.quantum
		if off < lo {
			break
		}
		if off < at {
			return nd, nodes
		}
	}
	return 0, nodes
}

// A virtual pc names a frame inlined at a call site that has no code of its
// own left (its callee's inlined code is all its code there, and the binary
// has no out-of-line copy): gc gives such a frame the pc of an inline mark,
// marmot gives runtime.Caller a value that is no code address. It holds the
// call site (an offset in the text, the return address minus one) and the
// number of inner frames to drop there; FuncForPC, Func.FileLine and
// CallersFrames decode it. The low bits are mid-stride, so that pc-1 and
// pc+1, which callers compute, decode the same.
const vpcTag = 0xB

// virtualPC returns the virtual pc of frame j (1 or more) of the logical
// frames at at.
func (t *pclnTable) virtualPC(at uintptr, j int) (uintptr, bool) {
	if unsafe.Sizeof(at) < 8 || at < t.base || at-t.base >= 1<<32 || j <= 0 || j >= maxInlineDepth {
		return 0, false
	}
	return uintptr(uint64(vpcTag)<<60 | uint64(at-t.base)<<8 | uint64(j)<<3 | 4), true
}

// realPC decodes a virtual pc: the code address and the frames to drop.
func (t *pclnTable) realPC(pc uintptr) (uintptr, int, bool) {
	v := uint64(pc)
	if unsafe.Sizeof(pc) < 8 || v>>60 != vpcTag {
		return pc, 0, false
	}
	return t.base + uintptr(uint32(v>>8)), int(v >> 3 & 31), true
}

// frames stores the logical frames at pc, innermost first, in out and
// returns how many it stored: the frames of calls inlined at pc, then the
// function holding pc. For a virtual pc, the frames from the one it names
// outward. It allocates nothing.
func (t *pclnTable) frames(pc uintptr, out []pcInfo) int {
	if real, j, ok := t.realPC(pc); ok {
		var all [maxInlineDepth]pcInfo
		n := t.frames(real, all[:])
		if j >= n {
			return 0
		}
		return copy(out, all[j:n])
	}
	info, ok := t.lookup(pc)
	if !ok || len(out) == 0 {
		return 0
	}
	node, nodes := uint32(0), uint32(0)
	if t.ninl != 0 {
		k, _ := t.findFunc(uint32(pc - t.base))
		node, nodes = t.inlineNode(k, uint32(pc-t.base))
	}
	n := 0
	cur := info // name of the innermost frame, file and line from the rows
	for node != 0 && n < len(out) {
		nd := t.inlNodeAt(nodes, node-1)
		cur.namePrefix, cur.name = t.record(nd.nameRec, t.pkgOff, t.npkgs)
		out[n] = cur
		n++
		// The caller's frame: its line is the call site.
		cur.filePrefix, cur.file = t.fileName(nd.file)
		cur.line = int(nd.line)
		node = nd.parent
	}
	if n < len(out) {
		cur.namePrefix, cur.name = info.namePrefix, info.name
		out[n] = cur
		n++
	}
	return n
}

// homePC returns a pc whose innermost logical frame is frame j (0: the
// innermost) of the frames at at (a return address minus one), so that
// FuncForPC and CallersFrames resolve it to that frame: gc's Caller returns
// a pc of the logical frame, marmot's call site is one pc for all the frames
// inlined there. The result is one past the start of a code range whose
// innermost inlined call is that frame's (for the function itself, a range
// no inlined call covers), so that the result minus one is inside it too.
// Among such ranges it prefers one whose line row is the line of the call
// that frame j makes (the line Caller reports), so that
// FuncForPC(pc).FileLine(pc) agrees with Caller, as gc's inline mark does.
// When all of the frame's code here is code inlined into it, the result is
// in the binary's out-of-line copy of that function, if it has one. It
// reports false when there is none (then the caller keeps its pc).
func (t *pclnTable) homePC(at uintptr, j int) (uintptr, bool) {
	if t.ninl == 0 || j == 0 || at < t.base || at-t.base >= 1<<32 {
		return 0, false
	}
	off := uint32(at - t.base)
	k, ok := t.findFunc(off)
	if !ok {
		return 0, false
	}
	node, nodes := t.inlineNode(k, off)
	if node == 0 {
		return 0, false
	}
	// target is frame j's node (0: the function k itself); child is frame
	// j-1's, whose call site in frame j is the line Caller reports.
	target, child := node, node
	for i := 0; i < j && target != 0; i++ {
		child = target
		target = t.inlNodeAt(nodes, target-1).parent
	}
	call := t.inlNodeAt(nodes, child-1)
	if o, ok := t.ownCode(k, target, call.file, call.line); ok {
		return t.base + uintptr(o), true
	}
	if target == 0 {
		return 0, false
	}
	// The out-of-line copy: the function with the node's name. Lookups are
	// cached: each miss scans every function (testify's Called asks for the
	// same few callers on every call).
	nd := t.inlNodeAt(nodes, target-1)
	key := uint64(nd.nameRec+1)<<32 | uint64(call.file)
	if o, ok := t.homeCached(key, call.line); ok {
		return t.base + uintptr(o), o != 0
	}
	pre, name := t.record(nd.nameRec, t.pkgOff, t.npkgs)
	var o uint32
	for x := uint32(0); x < t.nfuncs; x++ {
		if x == k {
			continue
		}
		if p, n := t.funcName(x); n == name && p == pre {
			if c, ok := t.ownCode(x, 0, call.file, call.line); ok {
				o = c
				break
			}
		}
	}
	t.homeStore(key, call.line, o)
	return t.base + uintptr(o), o != 0
}

// homeEntry is one result of homePC's cache. ver is odd while a goroutine
// writes the entry and changes with each write, so a reader that finds the
// same even ver before and after the two words has them from one write.
type homeEntry struct {
	ver uint64
	key uint64 // name record plus 1, file; 0: empty
	val uint64 // line, offset
}

// homeSlot returns the cache entry for the function and file in key and line.
func (t *pclnTable) homeSlot(key uint64, line uint32) *homeEntry {
	const m = 0x9E3779B97F4A7C15
	return &t.home[(key*m^uint64(line))*m>>32&uint64(len(t.home)-1)]
}

// homeCached returns the cached out-of-line result for key and line (offset
// 0: the function has no out-of-line copy). An entry that is being written
// is a miss: a traceback waits for nobody.
func (t *pclnTable) homeCached(key uint64, line uint32) (uint32, bool) {
	e := t.homeSlot(key, line)
	ver := atomicLoad64(&e.ver)
	k, v := atomicLoad64(&e.key), atomicLoad64(&e.val)
	if ver&1 != 0 || k != key || uint32(v>>32) != line || atomicLoad64(&e.ver) != ver {
		return 0, false
	}
	return uint32(v), true
}

// homeStore caches a result, unless another goroutine writes that entry.
func (t *pclnTable) homeStore(key uint64, line, off uint32) {
	e := t.homeSlot(key, line)
	ver := atomicLoad64(&e.ver)
	if ver&1 != 0 || !atomicCas64(&e.ver, ver, ver+1) {
		return
	}
	atomicStore64(&e.key, key)
	atomicStore64(&e.val, uint64(line)<<32|uint64(off))
	atomicStore64(&e.ver, ver+2)
}

// ownCode returns one past the start of a code range of function k whose
// innermost inlined call is node (1-based), or, for node 0, a range no
// inlined call covers; the range has at least 2 bytes. It prefers a part of
// such a range whose line row is file:line.
func (t *pclnTable) ownCode(k, node, file, line uint32) (uint32, bool) {
	start := t.funcStart(k)
	end := t.textEnd
	if k+1 < t.nfuncs {
		end = t.funcStart(k + 1)
	}
	var first uint32 // the first range found (0: none yet)
	tree, ok := t.inlineTree(k)
	if !ok {
		if node == 0 && end >= start+2 {
			if o, ok := t.rowIn(k, end, start, end, file, line); ok {
				return o, true
			}
			return start + 1, true
		}
		return 0, false
	}
	n, i := t.uvarint(tree)
	for x := uint32(0); x < n; x++ {
		for f := 0; f < 4; f++ {
			_, i = t.uvarint(i)
		}
	}
	nr, i := t.uvarint(i)
	pos, prevEnd := start, start
	for x := uint32(0); x <= nr; x++ {
		lo, hi := end, end
		var nd uint32
		if x < nr {
			var gap, l uint32
			gap, i = t.uvarint(i)
			l, i = t.uvarint(i)
			nd, i = t.uvarint(i)
			lo = pos + gap*t.quantum
			hi = lo + l*t.quantum
		}
		// The candidate: the gap before this range for node 0 (after the
		// last range, the rest of the function), the range itself for its node.
		cl, ch := uint32(0), uint32(0)
		if node == 0 {
			cl, ch = prevEnd, lo
		} else if x < nr && nd == node {
			cl, ch = lo, hi
		}
		if ch >= cl+2 {
			if o, ok := t.rowIn(k, end, cl, ch, file, line); ok {
				return o, true
			}
			if first == 0 {
				first = cl + 1
			}
		}
		prevEnd, pos = hi, hi
	}
	return first, first != 0
}

// rowIn returns one past the start of a part of [lo, hi) in function k
// (which ends at fend) whose line row is file:line, at least 2 bytes long.
func (t *pclnTable) rowIn(k, fend, lo, hi, file, line uint32) (uint32, bool) {
	i := t.lineOff + t.u32(t.funcOff+12*k+8)
	n, i := t.uvarint(i)
	l, i := t.uvarint(i)
	f, i := t.uvarint(i)
	cur := t.funcStart(k)
	for x := uint32(0); ; x++ {
		next, nl, nf := fend, l, f
		if x < n {
			var d, z uint32
			d, i = t.uvarint(i)
			z, i = t.uvarint(i)
			v := int32(z>>1) ^ -int32(z&1)
			changed := v & 1
			next = cur + d*t.quantum
			nl = uint32(int32(l) + (v-changed)/2)
			if changed != 0 {
				nf, i = t.uvarint(i)
			}
		}
		if l == line && f == file {
			a, b := cur, next
			if a < lo {
				a = lo
			}
			if b > hi {
				b = hi
			}
			if b >= a+2 {
				return a + 1, true
			}
		}
		if x >= n || next >= hi {
			return 0, false
		}
		cur, l, f = next, nl, nf
	}
}
