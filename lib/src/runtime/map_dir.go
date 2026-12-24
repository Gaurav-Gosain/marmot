// Maps with MARMOT_MAPDIR=1 (build tag marmot_mapdir): the swiss tables of
// map.go, split into a directory of tables of at most 1024 slots, as gc's
// maps since Go 1.24. Without the tag, map.go builds one flat table.
//
// A table is an array of groups as in map.go: a group holds 8 control bytes
// (one uint64) followed by 8 slots, and a slot holds a key and then an
// element. The load factor is at most 7/8. While a map has one table it is
// m.tab and m.dir is nil, so small maps take the same paths as in map.go.
// The directory has 1<<depth entries, each a *table; the top depth bits of
// the hash select the entry. A table of localDepth L covers 1<<(depth-L)
// contiguous entries, starting at its index.
//
// Growth. A full table under 128 groups is rebuilt in place at twice the
// size (or the same size when tombstones dominate), as map.go rebuilds its
// one table. A full table of 128 groups splits into two new tables by the
// next hash bit, and the directory doubles first if the table covers one
// entry. The split never changes the old table: it is retired (index -1)
// and an iterator that holds it keeps reading it, then the collector frees
// it. So a map of n entries never holds twice its groups at once: the
// largest transient is one table.
//
// Iteration follows gc's: the iterator walks directory entries from a
// random offset, one table at a time (it skips the other entries of the
// table's run), from a random slot. A table that changed since the
// iterator entered it (rebuilt or retired) is read from the iterator's own
// array, and each entry is looked up in the map to see whether it still
// exists and to get its current element. Pure file.

//go:build marmot_mapdir

package runtime

import "unsafe"

const (
	groupSlots  = 8
	ctrlEmpty   = 0x80
	ctrlDeleted = 0xFE

	lsbs = 0x0101010101010101
	msbs = 0x8080808080808080

	// Key kinds for the fast paths.
	keyGeneric = 0
	keyMem32   = 1
	keyMem64   = 2
	keyString  = 3
	keyMem128  = 4 // 16 byte plain memory keys, slots 8 byte aligned

	// maxZero is the size of the shared zero value returned by mapaccess1
	// for missing keys.
	maxZero = 1024

	// maxInlineElem is the largest element stored in the slot itself.
	maxInlineElem = 128

	// maxTableGroups is the size of a table that splits instead of
	// growing: 1024 slots, as gc's maxTableCapacity.
	maxTableGroups = 128

	// hashBits is the width of a hash: a uintptr, which on wasm is wider
	// than a pointer.
	hashBits = unsafe.Sizeof(uintptr(0)) * 8
)

var zeroVal [maxZero]byte

// table is one swiss table of a map.
type table struct {
	groups     unsafe.Pointer // mask+1 groups
	mask       uintptr
	growthLeft int // empty slots that can still be filled
	tombstones int
	localDepth uint8
	index      int // first directory entry of the table; -1 once it is split
}

// hmap is the map header. A map value is a *hmap.
type hmap struct {
	count    int // number of live entries; must be first (maplen)
	seed     uintptr
	tab      table          // the only table while dir is nil
	dir      unsafe.Pointer // 1<<depth entries of *table, nil while one table
	depth    uint8
	clearSeq uint32
	iterSeq  uint32 // iterations started, for the random start slot
	// iters counts the compiled range loops over the map that have not
	// reached their end (atomic: concurrent readers may range). pinned is
	// set by an iteration that is not counted (reflect, linkname pullers):
	// its iterator may be copied or kept, so it is never known to be done.
	// Retired arrays are reused or freed only while no iteration is
	// counted and none is pinned (iterIdle).
	iters     uint32
	pinned    bool
	keyKind   uint8
	noscan    bool
	gcbits    *byte // pointer bitmap of one group, nil to scan conservatively
	key       *_type
	elem      *_type
	elemOff   uintptr // offset of the element (or of the pointer to it) in a slot
	indirect  bool    // the slot holds a pointer to the element
	slotSize  uintptr
	groupSize uintptr
}

// hiter is a map iteration. The compiler allocates it (zeroed) and reads
// key and elem after each mapiterinit/mapiternext call; key is nil when the
// iteration is over. reflect allocates it as internal/rtabi.Hiter, the
// layout of map.go's hiter: five pointers, three words and a uint32. So the
// directory iteration packs its state into those words.
type hiter struct {
	key  unsafe.Pointer
	elem unsafe.Pointer
	t    *maptype
	m    *hmap
	// tab is the table being iterated, nil between tables. While the
	// iterator walks m.tab (iterSingle), it holds m.tab's groups instead:
	// m.tab is rebuilt in place.
	tab *table
	// pos is the first directory entry of tab (or of the next table), at
	// the iterator's depth; with iterSingle, the mask of the groups.
	pos uintptr
	// left holds the directory entries not yet done (low bits), the
	// iterSingle flag, and the depth that pos and left use (top 8 bits).
	left uintptr
	// i holds the slots of tab visited (low half) and the random first
	// slot (high half).
	i        uintptr
	clearSeq uint32
}

// hiterABI is the layout of internal/rtabi.Hiter (reflect's view of
// hiter): five pointers, three words and a uint32. On wasm32 a pointer and
// a uintptr differ in size. The two constants below overflow if hiter
// grows or shrinks.
type hiterABI struct {
	_ [5]unsafe.Pointer
	_ [3]uintptr
	_ uint32
}

const (
	_ = unsafe.Sizeof(hiterABI{}) - unsafe.Sizeof(hiter{})
	_ = unsafe.Sizeof(hiter{}) - unsafe.Sizeof(hiterABI{})
)

const (
	iterDepthShift = hashBits - 8
	iterSingle     = uintptr(1) << (hashBits - 9)
	// iterCounted: the iteration is counted in hmap.iters until its end.
	iterCounted  = uintptr(1) << (hashBits - 10)
	iterLeftMask = iterCounted - 1
	iterFlags    = iterSingle | iterCounted
	iterHalf     = hashBits / 2
	iterSlotMask = uintptr(1)<<iterHalf - 1
)

func alignUp(n, a uintptr) uintptr {
	return (n + a - 1) &^ (a - 1)
}

// makemap implements make(map[k]v, hint).
func makemap(t *maptype, hint int) *hmap {
	if hint < 0 {
		hint = 0
	}
	m := (*hmap)(mallocConservative(unsafe.Sizeof(hmap{})))
	m.seed = uintptr(cheaprand64())
	m.key = t.key
	m.elem = t.elem
	k := t.key
	e := t.elem
	ealign := uintptr(e.align)
	if ealign == 0 {
		ealign = 1
	}
	kalign := uintptr(k.align)
	if kalign == 0 {
		kalign = 1
	}
	if k.tflag&tflagRegularMemory != 0 && k.size == 16 {
		// keyMem128 reads the key as two words.
		kalign = max(kalign, 8)
	}
	m.indirect = e.size > maxInlineElem
	if m.indirect {
		m.elemOff = alignUp(k.size, ptrSize)
		m.slotSize = alignUp(m.elemOff+ptrSize, max(kalign, ptrSize))
	} else {
		m.elemOff = alignUp(k.size, ealign)
		m.slotSize = alignUp(m.elemOff+e.size, max(kalign, ealign))
	}
	m.groupSize = 8 + groupSlots*m.slotSize
	m.noscan = k.ptrdata == 0 && e.ptrdata == 0 && !m.indirect
	if !m.noscan {
		m.gcbits = groupGCBits(t, m.groupSize, m.slotSize, m.elemOff, m.indirect)
	}
	switch {
	case k.kind == kindString:
		m.keyKind = keyString
	case k.tflag&tflagRegularMemory != 0 && k.size == 4:
		m.keyKind = keyMem32
	case k.tflag&tflagRegularMemory != 0 && k.size == 8:
		m.keyKind = keyMem64
	case k.tflag&tflagRegularMemory != 0 && k.size == 16:
		m.keyKind = keyMem128
	}
	if hint > 0 {
		// As gc: a hint whose entries would not fit in maxAlloc is
		// ignored. groupsForCount and resize multiply it unchecked, and a
		// hint of 1<<60 wrapped to a tiny table that resize then
		// initialized far past its end.
		if mem, overflow := mulUintptr(uintptr(hint), m.slotSize); overflow || mem > maxAlloc {
			hint = 0
		}
	}
	if hint > 0 {
		m.sizeFor(uintptr(hint))
	}
	return m
}

// makemap64 is makemap with an int64 hint.
func makemap64(t *maptype, hint int64) *hmap {
	if int64(int(hint)) != hint {
		hint = 0
	}
	return makemap(t, int(hint))
}

// makemap_small implements make(map[k]v) and map literals with few
// entries.
func makemap_small(t *maptype) *hmap {
	return makemap(t, 0)
}

// Group pointer bitmaps, one per map type, built on first use and kept for
// the life of the program (the collector reads them for every group
// array of the type).
type groupBits struct {
	t    *maptype
	bits *byte
	next *groupBits
}

var (
	groupBitsLock mutex
	groupBitsList *groupBits
)

// groupGCBits returns the pointer bitmap of one group of map type t (one
// bit per word, least significant bit first), or nil if the key or element
// must be scanned conservatively or the layout is not word aligned.
func groupGCBits(t *maptype, groupSize, slotSize, elemOff uintptr, indirect bool) *byte {
	k, e := t.key, t.elem
	if k.ptrdata != 0 && k.gcdata == nil || !indirect && e.ptrdata != 0 && e.gcdata == nil {
		return nil
	}
	if slotSize%ptrSize != 0 || elemOff%ptrSize != 0 && (e.ptrdata != 0 || indirect) {
		return nil
	}
	lock(&groupBitsLock)
	for gb := groupBitsList; gb != nil; gb = gb.next {
		if gb.t == t {
			unlock(&groupBitsLock)
			return gb.bits
		}
	}
	words := groupSize / ptrSize
	bits := (*byte)(mallocgc((words+7)/8, nil))
	set := func(w uintptr) {
		b := (*byte)(unsafe.Add(unsafe.Pointer(bits), w/8))
		*b |= 1 << (w % 8)
	}
	for s := uintptr(0); s < groupSlots; s++ {
		base := (8 + s*slotSize) / ptrSize
		for w := uintptr(0); w < k.ptrdata/ptrSize; w++ {
			if *(*byte)(unsafe.Add(unsafe.Pointer(k.gcdata), w/8))&(1<<(w%8)) != 0 {
				set(base + w)
			}
		}
		ebase := (8 + s*slotSize + elemOff) / ptrSize
		if indirect {
			set(ebase) // the pointer to the element
			continue
		}
		for w := uintptr(0); w < e.ptrdata/ptrSize; w++ {
			if *(*byte)(unsafe.Add(unsafe.Pointer(e.gcdata), w/8))&(1<<(w%8)) != 0 {
				set(ebase + w)
			}
		}
	}
	gb := (*groupBits)(mallocConservative(unsafe.Sizeof(groupBits{})))
	gb.t = t
	gb.bits = bits
	gb.next = groupBitsList
	groupBitsList = gb
	unlock(&groupBitsLock)
	return bits
}

// groupsForCount returns the number of groups needed to hold n entries
// under the load factor.
func groupsForCount(n uintptr) uintptr {
	slots := (n*8 + 6) / 7
	g := uintptr(1)
	for g*groupSlots < slots {
		g <<= 1
	}
	return g
}
func ctrlOf(grp unsafe.Pointer) *uint64 { return (*uint64)(grp) }

func (m *hmap) slotKey(grp unsafe.Pointer, s uintptr) unsafe.Pointer {
	return unsafe.Add(grp, 8+s*m.slotSize)
}

func (m *hmap) slotElem(grp unsafe.Pointer, s uintptr) unsafe.Pointer {
	return m.elemAt(unsafe.Add(grp, 8+s*m.slotSize))
}

// elemAt returns the element of the full slot that starts at slot.
func (m *hmap) elemAt(slot unsafe.Pointer) unsafe.Pointer {
	p := unsafe.Add(slot, m.elemOff)
	if m.indirect {
		return *(*unsafe.Pointer)(p)
	}
	return p
}

// newElem returns the element of a slot just claimed for a new key: for an
// indirect element, a new zeroed one, stored in the slot.
func (m *hmap) newElem(slot unsafe.Pointer) unsafe.Pointer {
	p := unsafe.Add(slot, m.elemOff)
	if m.indirect {
		e := mallocgc(m.elem.size, m.elem)
		*(*unsafe.Pointer)(p) = e
		return e
	}
	return p
}

func setCtrl(grp unsafe.Pointer, s uintptr, b uint8) {
	*(*uint8)(unsafe.Add(grp, s)) = b
}

// Control byte matching, 8 slots at a time. The result has bit 8*i+7 set
// for each matching slot i.

func matchH2(ctrl uint64, h2 uintptr) uint64 {
	v := ctrl ^ (lsbs * uint64(h2))
	return ((v - lsbs) &^ v) & msbs
}

func matchEmpty(ctrl uint64) uint64 {
	return (ctrl &^ (ctrl << 6)) & msbs
}

func matchEmptyOrDeleted(ctrl uint64) uint64 {
	return ctrl & msbs
}

func matchFull(ctrl uint64) uint64 {
	return ^ctrl & msbs
}

// firstSlot returns the index of the lowest set match bit.
func firstSlot(b uint64) uintptr {
	return uintptr(trailingZeros64(b) >> 3)
}

// fmix64 is the murmur3 finalizer: a fast, well mixing hash for integer
// keys.
func fmix64(x uint64) uintptr {
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return uintptr(x)
}

// hash computes the hash of the key at k.
func (m *hmap) hash(k unsafe.Pointer) uintptr {
	switch m.keyKind {
	case keyMem32:
		return fmix64(uint64(*(*uint32)(k)) ^ uint64(m.seed))
	case keyMem64:
		return fmix64(*(*uint64)(k) ^ uint64(m.seed))
	case keyMem128:
		kk := (*[2]uint64)(k)
		return hash128(kk[0], kk[1], m.seed)
	case keyString:
		ss := (*stringStruct)(k)
		return hashBytes(ss.str, uintptr(ss.len), m.seed)
	}
	return typehash(m.key, k, m.seed)
}

// keyEqual reports whether the stored key a equals the key b.
func (m *hmap) keyEqual(a, b unsafe.Pointer) bool {
	switch m.keyKind {
	case keyMem32:
		return *(*uint32)(a) == *(*uint32)(b)
	case keyMem64:
		return *(*uint64)(a) == *(*uint64)(b)
	case keyMem128:
		return *(*[2]uint64)(a) == *(*[2]uint64)(b)
	case keyString:
		return *(*string)(a) == *(*string)(b)
	}
	return typeequal(m.key, a, b)
}

// hash128 hashes a 16 byte plain memory key given as two words.
func hash128(k0, k1 uint64, seed uintptr) uintptr {
	return fmix64((k0^uint64(seed))*0x9e3779b97f4a7c15 ^ k1)
}

// zeroFor returns a pointer to a zero value of type t.
func zeroFor(t *_type) unsafe.Pointer {
	if t.size <= maxZero {
		return unsafe.Pointer(&zeroVal[0])
	}
	return newZero(t)
}

// newZero is zeroFor for a large type. It is a call of its own, mapaccess1 and
// mapaccess2 read the element type once, and a nil map and a missing key share
// one zeroFor: anything larger is over the size that -release inlines (at -O 2
// by a few instructions), and then each lookup is a call.
//
//go:noinline
func newZero(t *_type) unsafe.Pointer { return mallocgc(t.size, t) }

// mapaccess1 implements v := m[k]. It never returns nil: a missing key
// yields a pointer to a zero value that must not be written.
func mapaccess1(t *maptype, m *hmap, key unsafe.Pointer) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	elem := t.elem
	if m == nil {
		mapNilHashCheck(t, key)
	} else if e := m.lookup(key); e != nil {
		return e
	}
	return zeroFor(elem)
}

// mapaccess2 implements v, ok := m[k].
func mapaccess2(t *maptype, m *hmap, key unsafe.Pointer) (unsafe.Pointer, bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	elem := t.elem
	if m == nil {
		mapNilHashCheck(t, key)
	} else if e := m.lookup(key); e != nil {
		return e, true
	}
	return zeroFor(elem), false
}

// mapNilHashCheck panics for unhashable interface keys used on a nil map,
// as the gc runtime does.
func mapNilHashCheck(t *maptype, key unsafe.Pointer) {
	if k := t.key; k.kind == kindInterface {
		nilHash(k, key)
	}
}

// nilHash hashes a key only to panic for an unhashable one. It is a call of
// its own, as newZero is, to keep mapaccess1 and mapaccess2 small.
//
//go:noinline
func nilHash(k *_type, key unsafe.Pointer) { typehash(k, key, 0) }

// ---- tables and the directory ----

// tableAt returns directory entry i (the only table while dir is nil).
func (m *hmap) tableAt(i uintptr) *table {
	if m.dir == nil {
		return &m.tab
	}
	return *(**table)(unsafe.Add(m.dir, i*ptrSize))
}

// tableFor returns the table of hash.
func (m *hmap) tableFor(hash uintptr) *table {
	if m.dir == nil {
		return &m.tab
	}
	return *(**table)(unsafe.Add(m.dir, (hash>>(hashBits-uintptr(m.depth)))*ptrSize))
}

// tableGroup returns group g of t.
func (m *hmap) tableGroup(t *table, g uintptr) unsafe.Pointer {
	return unsafe.Add(t.groups, g*m.groupSize)
}

// allocGroups gives t a new empty array of n groups.
func (m *hmap) allocGroups(t *table, n uintptr) {
	size := n * m.groupSize
	switch {
	case m.takeSpare(t, n):
	case m.noscan:
		t.groups = mallocgc(size, nil)
	case m.gcbits != nil:
		t.groups = mallocPrecise(size, m.gcbits, m.groupSize)
	default:
		t.groups = mallocConservative(size)
	}
	for g := uintptr(0); g < n; g++ {
		*ctrlOf(unsafe.Add(t.groups, g*m.groupSize)) = lsbs * ctrlEmpty
	}
	t.mask = n - 1
	t.growthLeft = int(n * groupSlots * 7 / 8)
	t.tombstones = 0
}

// newTable returns a new empty table of n groups.
func (m *hmap) newTable(n uintptr, localDepth uint8, index int) *table {
	t := (*table)(mallocConservative(unsafe.Sizeof(table{})))
	m.allocGroups(t, n)
	t.localDepth = localDepth
	t.index = index
	return t
}

// allocDir returns a new directory of n entries.
func allocDir(n uintptr) unsafe.Pointer {
	return mallocConservative(n * ptrSize)
}

func setDir(dir unsafe.Pointer, i uintptr, t *table) {
	*(**table)(unsafe.Add(dir, i*ptrSize)) = t
}

// sizeFor sizes an empty map for n entries (make with a hint).
func (m *hmap) sizeFor(n uintptr) {
	g := groupsForCount(n)
	if g <= maxTableGroups {
		m.allocGroups(&m.tab, g)
		return
	}
	nt := g / maxTableGroups // a power of two
	depth := uint8(0)
	for uintptr(1)<<depth < nt {
		depth++
	}
	dir := allocDir(nt)
	for i := uintptr(0); i < nt; i++ {
		setDir(dir, i, m.newTable(maxTableGroups, depth, int(i)))
	}
	m.dir = dir
	m.depth = depth
}

// tableUsed returns the full slots of t.
func tableUsed(t *table) int {
	return int((t.mask+1)*groupSlots*7/8) - t.growthLeft - t.tombstones
}

// growTable makes room in the full table t: a rebuild at twice the size
// (the same size when tombstones dominate), or a split at maxTableGroups.
// m.tab is rebuilt in place; a table of the directory is replaced by a new
// one, since an iterator holds only the table.
func (m *hmap) growTable(t *table) {
	n := t.mask + 1
	if m.dir != nil {
		if t.tombstones >= tableUsed(t) {
			m.replace(t, n)
			return
		}
		if n < maxTableGroups || uintptr(t.localDepth) >= hashBits-16 {
			m.replace(t, n*2)
			return
		}
		m.split(t)
		return
	}
	if t.tombstones >= tableUsed(t) {
		m.rebuild(t, n)
		return
	}
	// A table whose prefix already uses most hash bits (keys whose hashes
	// collide in their top bits) grows past the cap instead.
	if n < maxTableGroups || uintptr(t.localDepth) >= hashBits-16 {
		m.rebuild(t, n*2)
		return
	}
	m.split(t)
}

// rebuild moves the entries of t into a new array of n groups.
func (m *hmap) rebuild(t *table, n uintptr) {
	oldGroups := t.groups
	oldN := uintptr(0)
	if oldGroups != nil {
		oldN = t.mask + 1
	}
	m.allocGroups(t, n)
	for g := uintptr(0); g < oldN; g++ {
		grp := unsafe.Add(oldGroups, g*m.groupSize)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			s := firstSlot(b)
			k := m.slotKey(grp, s)
			m.insertNew(t, k, m.slotElem(grp, s), m.hash(k))
		}
	}
	// Only an iterator can still hold the old array: none is running
	// (iterIdle).
	if oldGroups != nil && m.iterIdle() {
		rt_free_idle(oldGroups, oldN*m.groupSize)
	}
}

// replace moves the entries of table t of the directory into a new table
// of n groups. t does not change: it is retired, for the iterators that
// hold it.
func (m *hmap) replace(t *table, n uintptr) {
	nt := m.newTable(n, t.localDepth, t.index)
	for g := uintptr(0); g <= t.mask; g++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			s := firstSlot(b)
			k := m.slotKey(grp, s)
			m.insertNew(nt, k, m.slotElem(grp, s), m.hash(k))
		}
	}
	run := uintptr(1) << (m.depth - t.localDepth)
	for i := uintptr(0); i < run; i++ {
		setDir(m.dir, uintptr(t.index)+i, nt)
	}
	t.index = -1
	if m.iterIdle() {
		m.keepSpare(t)
	}
}

// The spare array: in directory mode m.tab holds no entries, and its groups
// are the array of the table the last split retired, when no iteration
// is running (iterIdle: only then is nothing else holding it). The next split takes
// it for one of its two tables, so a run of splits allocates one array per
// split, not two, and leaves no garbage: rt_free_idle frees nothing during
// a concurrent mark, and splits come in bursts (a uniform hash fills all
// tables at once), so freed arrays would wait for the next cycle.

// keepSpare makes the array of the retired table t the spare, freeing the
// spare it replaces.
func (m *hmap) keepSpare(t *table) {
	if m.tab.groups != nil {
		rt_free_idle(m.tab.groups, (m.tab.mask+1)*m.groupSize)
	}
	m.tab.groups = t.groups
	m.tab.mask = t.mask
	t.groups = nil
}

// takeSpare gives table t the spare array if it has n groups. The array is
// cleared: stale keys and elements must not keep objects alive. Every live
// entry it held was copied, with write barriers, into the tables that
// replaced it, so clearing it hides no reachable object from the marker.
func (m *hmap) takeSpare(t *table, n uintptr) bool {
	if m.dir == nil || m.tab.groups == nil || m.tab.mask+1 != n {
		return false
	}
	t.groups = m.tab.groups
	m.tab.groups = nil
	m.tab.mask = 0
	memclrNoHeapPointers(t.groups, n*m.groupSize)
	return true
}

// split replaces the full table t of maxTableGroups groups with two new
// tables, by the hash bit below t's prefix. t itself does not change: it
// is retired, for the iterators that hold it.
func (m *hmap) split(t *table) {
	if m.dir == nil {
		// The first split: the directory gets one entry, a heap copy of
		// m.tab. m.tab is retired and keeps no groups.
		nt := (*table)(mallocConservative(unsafe.Sizeof(table{})))
		*nt = m.tab
		nt.index = 0
		dir := allocDir(1)
		setDir(dir, 0, nt)
		m.dir = dir
		m.depth = 0
		m.tab.index = -1
		m.tab.groups = nil
		m.tab.mask = 0
		t = nt
	}
	if t.localDepth == m.depth {
		m.growDir()
	}
	d := t.localDepth + 1
	run := uintptr(1) << (m.depth - t.localDepth)
	lo := m.newTable(t.mask+1, d, t.index)
	hi := m.newTable(t.mask+1, d, t.index+int(run/2))
	bit := hashBits - uintptr(d)
	for g := uintptr(0); g <= t.mask; g++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			s := firstSlot(b)
			k := m.slotKey(grp, s)
			h := m.hash(k)
			dst := lo
			if h>>bit&1 != 0 {
				dst = hi
			}
			m.insertNew(dst, k, m.slotElem(grp, s), h)
		}
	}
	first := uintptr(t.index)
	for i := uintptr(0); i < run; i++ {
		if i < run/2 {
			setDir(m.dir, first+i, lo)
		} else {
			setDir(m.dir, first+i, hi)
		}
	}
	t.index = -1
	if m.iterIdle() {
		m.keepSpare(t)
	}
}

// growDir doubles the directory: each entry becomes two.
func (m *hmap) growDir() {
	n := uintptr(1) << m.depth
	nd := allocDir(2 * n)
	for i := uintptr(0); i < n; i++ {
		t := m.tableAt(i)
		setDir(nd, 2*i, t)
		setDir(nd, 2*i+1, t)
	}
	for i := uintptr(0); i < n; {
		t := m.tableAt(i)
		i += uintptr(1) << (m.depth - t.localDepth)
		t.index *= 2
	}
	m.dir = nd
	m.depth++
}

// insertNew inserts an entry known to be absent into table t with room.
// It does not change count.
func (m *hmap) insertNew(t *table, k, e unsafe.Pointer, hash uintptr) {
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp := m.tableGroup(t, g)
		if b := matchEmptyOrDeleted(*ctrlOf(grp)); b != 0 {
			s := firstSlot(b)
			setCtrl(grp, s, uint8(hash&0x7f))
			typedmemmove(m.key, m.slotKey(grp, s), k)
			if m.indirect {
				*(*unsafe.Pointer)(unsafe.Add(m.slotKey(grp, s), m.elemOff)) = e // the same element
			} else {
				typedmemmove(m.elem, m.slotElem(grp, s), e)
			}
			t.growthLeft--
			return
		}
		g = (g + i) & t.mask
	}
}

// keeps: p, on a free list.
//
//go:linkname rt_free_idle rt_free_idle
func rt_free_idle(p unsafe.Pointer, size uintptr)

// ---- lookup ----

// find returns the table, group and slot of key k, or a nil group.
func (m *hmap) find(k unsafe.Pointer, hash uintptr) (t *table, grp unsafe.Pointer, slot uintptr) {
	t = m.tableFor(hash)
	if t.groups == nil {
		return t, nil, 0
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp = m.tableGroup(t, g)
		ctrl := *ctrlOf(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			s := firstSlot(b)
			if m.keyEqual(m.slotKey(grp, s), k) {
				return t, grp, s
			}
		}
		if matchEmpty(ctrl) != 0 {
			return t, nil, 0
		}
		g = (g + i) & t.mask
	}
}

// find64 is find for 8 byte plain memory keys.
func (m *hmap) find64(key uint64) unsafe.Pointer {
	hash := fmix64(key ^ uint64(m.seed))
	t := m.tableFor(hash)
	if t.groups == nil {
		return nil
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
			if *(*uint64)(slot) == key {
				return m.elemAt(slot)
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & t.mask
	}
}

// find128 is find for 16 byte plain memory keys.
func (m *hmap) find128(k0, k1 uint64) unsafe.Pointer {
	hash := hash128(k0, k1, m.seed)
	t := m.tableFor(hash)
	if t.groups == nil {
		return nil
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
			if (*[2]uint64)(slot)[0] == k0 && (*[2]uint64)(slot)[1] == k1 {
				return m.elemAt(slot)
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & t.mask
	}
}

// find32 is find for 4 byte plain memory keys.
func (m *hmap) find32(key uint32) unsafe.Pointer {
	hash := fmix64(uint64(key) ^ uint64(m.seed))
	t := m.tableFor(hash)
	if t.groups == nil {
		return nil
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
			if *(*uint32)(slot) == key {
				return m.elemAt(slot)
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & t.mask
	}
}

// findstr is find for string keys.
func (m *hmap) findstr(key string) unsafe.Pointer {
	hash := hashBytes(unsafe.Pointer(unsafe.StringData(key)), uintptr(len(key)), m.seed)
	t := m.tableFor(hash)
	if t.groups == nil {
		return nil
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & t.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(t.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
			if len(*(*string)(slot)) == len(key) &&
				(unsafe.StringData(*(*string)(slot)) == unsafe.StringData(key) || *(*string)(slot) == key) {
				return m.elemAt(slot)
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & t.mask
	}
}

// lookup returns a pointer to the element for key k, or nil.
func (m *hmap) lookup(k unsafe.Pointer) unsafe.Pointer {
	if m.count == 0 {
		// Hash anyway so that unhashable interface keys panic, as in
		// the gc runtime.
		if m.keyKind == keyGeneric {
			m.hash(k)
		}
		return nil
	}
	switch m.keyKind {
	case keyMem64:
		return m.find64(*(*uint64)(k))
	case keyMem128:
		kk := (*[2]uint64)(k)
		return m.find128(kk[0], kk[1])
	case keyMem32:
		return m.find32(*(*uint32)(k))
	case keyString:
		return m.findstr(*(*string)(k))
	}
	hash := m.hash(k)
	_, grp, s := m.find(k, hash)
	if grp == nil {
		return nil
	}
	return m.slotElem(grp, s)
}

// mapassign implements m[k] = v: it returns the slot where the caller
// stores the element.
func mapassign(t *maptype, m *hmap, key unsafe.Pointer) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	switch m.keyKind {
	case keyMem64:
		return m.assign64(*(*uint64)(key))
	case keyMem128:
		kk := (*[2]uint64)(key)
		return m.assign128(kk[0], kk[1])
	case keyMem32:
		return m.assign32(*(*uint32)(key))
	case keyString:
		return m.assignstr(*(*string)(key))
	}
	hash := m.hash(key)
	h2 := hash & 0x7f
	for {
		if m.dir == nil && m.tab.groups == nil {
			m.allocGroups(&m.tab, 1)
		}
		tb := m.tableFor(hash)
		g := (hash >> 7) & tb.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := m.tableGroup(tb, g)
			ctrl := *ctrlOf(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				s := firstSlot(b)
				k := m.slotKey(grp, s)
				if m.keyEqual(k, key) {
					if m.keyKind == keyGeneric && m.key.tflag&tflagRegularMemory == 0 {
						// Update the key, as gc does for keys whose
						// equal values can differ (+0 and -0, strings,
						// interfaces).
						typedmemmove(m.key, k, key)
					}
					return m.slotElem(grp, s)
				}
			}
			if insGrp == nil {
				if b := matchEmptyOrDeleted(ctrl); b != 0 {
					insGrp = grp
					insSlot = firstSlot(b)
				}
			}
			if matchEmpty(ctrl) != 0 {
				break
			}
			g = (g + i) & tb.mask
		}
		if slot := m.insertAt(tb, insGrp, insSlot, h2); slot != nil {
			typedmemmove(m.key, slot, key)
			return m.newElem(slot)
		}
		m.growTable(tb)
	}
}

// insertAt claims the empty or deleted slot s of grp in table t for a new
// key with hash h2 and returns the slot, or nil if t must grow first.
func (m *hmap) insertAt(t *table, grp unsafe.Pointer, s uintptr, h2 uintptr) unsafe.Pointer {
	wasEmpty := *(*uint8)(unsafe.Add(grp, s)) == ctrlEmpty
	if wasEmpty && t.growthLeft == 0 {
		return nil
	}
	if wasEmpty {
		t.growthLeft--
	} else {
		t.tombstones--
	}
	setCtrl(grp, s, uint8(h2))
	m.count++
	return unsafe.Add(grp, 8+s*m.slotSize)
}

// assign64 is mapassign for 8 byte plain memory keys.
func (m *hmap) assign64(key uint64) unsafe.Pointer {
	hash := fmix64(key ^ uint64(m.seed))
	h2 := hash & 0x7f
	for {
		if m.dir == nil && m.tab.groups == nil {
			m.allocGroups(&m.tab, 1)
		}
		t := m.tableFor(hash)
		g := (hash >> 7) & t.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(t.groups, g*m.groupSize)
			ctrl := *(*uint64)(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
				if *(*uint64)(slot) == key {
					return m.elemAt(slot)
				}
			}
			if insGrp == nil {
				if b := matchEmptyOrDeleted(ctrl); b != 0 {
					insGrp, insSlot = grp, firstSlot(b)
				}
			}
			if matchEmpty(ctrl) != 0 {
				break
			}
			g = (g + i) & t.mask
		}
		if slot := m.insertAt(t, insGrp, insSlot, h2); slot != nil {
			*(*uint64)(slot) = key
			return m.newElem(slot)
		}
		m.growTable(t)
	}
}

// assign128 is mapassign for 16 byte plain memory keys.
func (m *hmap) assign128(k0, k1 uint64) unsafe.Pointer {
	hash := hash128(k0, k1, m.seed)
	h2 := hash & 0x7f
	for {
		if m.dir == nil && m.tab.groups == nil {
			m.allocGroups(&m.tab, 1)
		}
		t := m.tableFor(hash)
		g := (hash >> 7) & t.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(t.groups, g*m.groupSize)
			ctrl := *(*uint64)(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
				if (*[2]uint64)(slot)[0] == k0 && (*[2]uint64)(slot)[1] == k1 {
					return m.elemAt(slot)
				}
			}
			if insGrp == nil {
				if b := matchEmptyOrDeleted(ctrl); b != 0 {
					insGrp, insSlot = grp, firstSlot(b)
				}
			}
			if matchEmpty(ctrl) != 0 {
				break
			}
			g = (g + i) & t.mask
		}
		if slot := m.insertAt(t, insGrp, insSlot, h2); slot != nil {
			*(*[2]uint64)(slot) = [2]uint64{k0, k1}
			return m.newElem(slot)
		}
		m.growTable(t)
	}
}

// assign32 is mapassign for 4 byte plain memory keys.
func (m *hmap) assign32(key uint32) unsafe.Pointer {
	hash := fmix64(uint64(key) ^ uint64(m.seed))
	h2 := hash & 0x7f
	for {
		if m.dir == nil && m.tab.groups == nil {
			m.allocGroups(&m.tab, 1)
		}
		t := m.tableFor(hash)
		g := (hash >> 7) & t.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(t.groups, g*m.groupSize)
			ctrl := *(*uint64)(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
				if *(*uint32)(slot) == key {
					return m.elemAt(slot)
				}
			}
			if insGrp == nil {
				if b := matchEmptyOrDeleted(ctrl); b != 0 {
					insGrp, insSlot = grp, firstSlot(b)
				}
			}
			if matchEmpty(ctrl) != 0 {
				break
			}
			g = (g + i) & t.mask
		}
		if slot := m.insertAt(t, insGrp, insSlot, h2); slot != nil {
			*(*uint32)(slot) = key
			return m.newElem(slot)
		}
		m.growTable(t)
	}
}

// assignstr is mapassign for string keys.
func (m *hmap) assignstr(key string) unsafe.Pointer {
	hash := hashBytes(unsafe.Pointer(unsafe.StringData(key)), uintptr(len(key)), m.seed)
	h2 := hash & 0x7f
	for {
		if m.dir == nil && m.tab.groups == nil {
			m.allocGroups(&m.tab, 1)
		}
		t := m.tableFor(hash)
		g := (hash >> 7) & t.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(t.groups, g*m.groupSize)
			ctrl := *(*uint64)(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
				if k := (*string)(slot); len(*k) == len(key) &&
					(unsafe.StringData(*k) == unsafe.StringData(key) || *k == key) {
					// Store the new key: equal strings may differ in
					// backing memory, and gc keeps the latest.
					*k = key
					return m.elemAt(slot)
				}
			}
			if insGrp == nil {
				if b := matchEmptyOrDeleted(ctrl); b != 0 {
					insGrp, insSlot = grp, firstSlot(b)
				}
			}
			if matchEmpty(ctrl) != 0 {
				break
			}
			g = (g + i) & t.mask
		}
		if slot := m.insertAt(t, insGrp, insSlot, h2); slot != nil {
			*(*string)(slot) = key
			return m.newElem(slot)
		}
		m.growTable(t)
	}
}

// mapdelete implements delete(m, k).
func mapdelete(t *maptype, m *hmap, key unsafe.Pointer) {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil || m.count == 0 {
		if m == nil {
			mapNilHashCheck(t, key)
		} else if m.keyKind == keyGeneric {
			m.hash(key)
		}
		return
	}
	hash := m.hash(key)
	tb, grp, s := m.find(key, hash)
	if grp == nil {
		return
	}
	// Clear the slot so the collector does not keep its referents.
	memclrNoHeapPointers(m.slotKey(grp, s), m.slotSize)
	if matchEmpty(*ctrlOf(grp)) != 0 {
		// Probes never continue past a group with an empty slot, so
		// this slot can become empty again.
		setCtrl(grp, s, ctrlEmpty)
		tb.growthLeft++
	} else {
		setCtrl(grp, s, ctrlDeleted)
		tb.tombstones++
	}
	m.count--
}

// maplen implements len(m).
func maplen(m *hmap) int {
	if m == nil {
		return 0
	}
	// gc instruments len(m) as a read of the map.
	if raceenabled {
		raceReadAddr(unsafe.Pointer(m))
	}
	return m.count
}

// mapclear implements clear(m). Each table is emptied in place, as map.go
// empties its one table.
func mapclear(t *maptype, m *hmap) {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil || m.dir == nil && m.tab.groups == nil {
		return
	}
	n := uintptr(1) << m.depth
	for i := uintptr(0); i < n; {
		tb := m.tableAt(i)
		i += uintptr(1) << (m.depth - tb.localDepth)
		ng := tb.mask + 1
		memclrNoHeapPointers(tb.groups, ng*m.groupSize)
		for g := uintptr(0); g < ng; g++ {
			*ctrlOf(m.tableGroup(tb, g)) = lsbs * ctrlEmpty
		}
		tb.tombstones = 0
		tb.growthLeft = int(ng * groupSlots * 7 / 8)
	}
	m.count = 0
	m.clearSeq++
	// A new seed makes NaN keys and collisions independent of the past.
	// The tables are empty, so the entries need not move.
	m.seed = uintptr(cheaprand64())
}

// mapiterinit starts an iteration over m and advances it to the first
// entry. it must be zeroed.
func mapiterinit(t *maptype, m *hmap, it *hiter) {
	if m != nil && !m.pinned {
		m.pinned = true
	}
	iterStart(t, m, it, false)
	mapiternext(it)
}

// mapiterstart starts an iteration over m before its first entry: the
// first mapiternext gives the first entry. A compiled range calls
// mapiternext at the head of each round, then reads it.key and it.elem, so
// the body runs with the iterator on the entry it produced (map.go). it
// must be zeroed.
func mapiterstart(t *maptype, m *hmap, it *hiter) {
	iterStart(t, m, it, true)
}

// iterStart starts it over m. A counted iteration adds itself to m.iters
// until mapiternext reaches the end. A compiled range is counted: its
// iterator lives in the loop's frame and is never copied. A loop that
// breaks, returns or panics stays counted, and the map then keeps its
// retired arrays for the GC, as with any pinned iteration.
func iterStart(t *maptype, m *hmap, it *hiter, counted bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	it.t = t
	it.m = m
	it.key = nil
	it.elem = nil
	it.tab = nil
	if m == nil || m.count == 0 {
		it.left = 0
		return
	}
	seq := atomicXadd32(&m.iterSeq, 1)
	if seq == 0 {
		atomicXadd32(&m.iterSeq, 1)
	}
	r := fmix64(uint64(m.seed) ^ uint64(seq)*0x9e3779b97f4a7c15)
	n := uintptr(1) << m.depth
	it.pos = r >> 8 & (n - 1)
	it.left = n | uintptr(m.depth)<<iterDepthShift
	it.i = (r & iterSlotMask) << iterHalf
	it.clearSeq = m.clearSeq
	if counted {
		atomicXadd32(&m.iters, 1)
		it.left |= iterCounted
	}
}

// iterIdle reports whether no iteration may hold a retired table or array:
// none counted is running and none uncounted ever started.
func (m *hmap) iterIdle() bool {
	return atomicLoad32(&m.iters) == 0 && !m.pinned
}

// mapiternext advances it to the next entry; it.key is nil at the end.
func mapiternext(it *hiter) {
	m := it.m
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m == nil {
		it.key = nil
		it.elem = nil
		return
	}
	for {
		depth := uint8(it.left >> iterDepthShift)
		single := it.left&iterSingle != 0
		flags := it.left & iterFlags
		left := it.left & iterLeftMask
		// The directory grew since the last call: express the position
		// at the new depth (each entry became 1<<s entries).
		if m.depth != depth {
			s := m.depth - depth
			depth = m.depth
			if !single {
				it.pos <<= s
			}
			left <<= s
			it.left = left | uintptr(depth)<<iterDepthShift | flags
		}
		if it.tab == nil {
			if left == 0 {
				if it.left&iterCounted != 0 {
					it.left &^= iterCounted
					atomicXadd32(&m.iters, -1)
				}
				it.key = nil
				it.elem = nil
				return
			}
			if m.dir == nil {
				// One table: hold its groups, which a rebuild replaces.
				it.tab = (*table)(m.tab.groups)
				it.pos = m.tab.mask
				it.left |= iterSingle
				single = true
			} else {
				tb := m.tableAt(it.pos)
				// The random first entry may lie inside a table's run:
				// start at the run's first entry instead. Later
				// entries are reached run by run.
				it.pos = uintptr(tb.index)
				it.tab = tb
			}
			it.i &^= iterSlotMask
		}
		var groups unsafe.Pointer
		var mask uintptr
		var changed bool
		if single {
			groups = unsafe.Pointer(it.tab)
			mask = it.pos
			changed = m.dir != nil || m.tab.groups != groups
		} else {
			groups = it.tab.groups
			mask = it.tab.mask
			changed = it.tab.index < 0
		}
		total := (mask + 1) * groupSlots
		start := it.i >> iterHalf
		for it.i&iterSlotMask < total {
			j := (start + it.i&iterSlotMask) & (total - 1)
			it.i++
			grp := unsafe.Add(groups, (j>>3)*m.groupSize)
			s := j & 7
			c := *(*uint8)(unsafe.Add(grp, s))
			if c&ctrlEmpty != 0 {
				continue // empty or deleted
			}
			k := m.slotKey(grp, s)
			e := m.slotElem(grp, s)
			if changed {
				// The table was rebuilt or split since the iterator
				// entered it. Report the entry only if it is still in
				// the map, with its current element.
				if !m.keyEqual(k, k) {
					// NaN keys cannot be looked up; they stay unless
					// the map was cleared.
					if it.clearSeq != m.clearSeq {
						continue
					}
				} else {
					cur := m.lookup(k)
					if cur == nil {
						continue
					}
					e = cur
				}
			}
			it.key = k
			it.elem = e
			return
		}
		// The table is done: skip the rest of its run. A retired table
		// keeps its local depth, so the step covers the run it had; m.tab
		// covers every entry.
		span := uintptr(1) << depth
		if !single {
			span = uintptr(1) << (depth - it.tab.localDepth)
			it.pos = (it.pos + span) & (uintptr(1)<<depth - 1)
		} else {
			it.pos = 0
		}
		left -= span
		it.left = left | uintptr(depth)<<iterDepthShift | flags&iterCounted
		it.tab = nil
	}
}

// Fast entry points for maps with 4 byte, 8 byte and string keys, with the
// key passed by value. The compiler may use them when the key type is a
// 4 or 8 byte plain memory type (integers, pointers, chans; not floats) or
// a string, and the element is at most 1024 bytes. They are equivalent to
// the generic entry points.

func mapaccess1_fast32(t *maptype, m *hmap, key uint32) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.find32(key); e != nil {
			return e
		}
	}
	return unsafe.Pointer(&zeroVal[0])
}

func mapaccess2_fast32(t *maptype, m *hmap, key uint32) (unsafe.Pointer, bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.find32(key); e != nil {
			return e, true
		}
	}
	return unsafe.Pointer(&zeroVal[0]), false
}

func mapassign_fast32(t *maptype, m *hmap, key uint32) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	return m.assign32(key)
}

func mapdelete_fast32(t *maptype, m *hmap, key uint32) {
	mapdelete(t, m, unsafe.Pointer(&key))
}

func mapaccess1_fast64(t *maptype, m *hmap, key uint64) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.find64(key); e != nil {
			return e
		}
	}
	return unsafe.Pointer(&zeroVal[0])
}

func mapaccess2_fast64(t *maptype, m *hmap, key uint64) (unsafe.Pointer, bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.find64(key); e != nil {
			return e, true
		}
	}
	return unsafe.Pointer(&zeroVal[0]), false
}

func mapassign_fast64(t *maptype, m *hmap, key uint64) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	return m.assign64(key)
}

func mapdelete_fast64(t *maptype, m *hmap, key uint64) {
	mapdelete(t, m, unsafe.Pointer(&key))
}

// 16 byte plain memory keys (integer arrays and structs without padding),
// passed as the first and second 8 bytes of the key in memory.

func mapaccess1_fast128(t *maptype, m *hmap, k0, k1 uint64) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.keyKind != keyMem128 {
		key := [2]uint64{k0, k1}
		return mapaccess1(t, m, unsafe.Pointer(&key))
	}
	if m != nil && m.count != 0 {
		if e := m.find128(k0, k1); e != nil {
			return e
		}
	}
	return zeroFor(t.elem)
}

func mapaccess2_fast128(t *maptype, m *hmap, k0, k1 uint64) (unsafe.Pointer, bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.keyKind != keyMem128 {
		key := [2]uint64{k0, k1}
		return mapaccess2(t, m, unsafe.Pointer(&key))
	}
	if m != nil && m.count != 0 {
		if e := m.find128(k0, k1); e != nil {
			return e, true
		}
	}
	return zeroFor(t.elem), false
}

func mapassign_fast128(t *maptype, m *hmap, k0, k1 uint64) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	if m.keyKind != keyMem128 {
		// Not a two word key map (the compiler and makemap disagree on
		// the key type): take the generic path.
		key := [2]uint64{k0, k1}
		return mapassign(t, m, unsafe.Pointer(&key))
	}
	return m.assign128(k0, k1)
}

func mapdelete_fast128(t *maptype, m *hmap, k0, k1 uint64) {
	key := [2]uint64{k0, k1}
	mapdelete(t, m, unsafe.Pointer(&key))
}

func mapaccess1_faststr(t *maptype, m *hmap, key string) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.findstr(key); e != nil {
			return e
		}
	}
	return zeroFor(t.elem)
}

func mapaccess2_faststr(t *maptype, m *hmap, key string) (unsafe.Pointer, bool) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m != nil && m.count != 0 {
		if e := m.findstr(key); e != nil {
			return e, true
		}
	}
	return zeroFor(t.elem), false
}

func mapassign_faststr(t *maptype, m *hmap, key string) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	return m.assignstr(key)
}

func mapdelete_faststr(t *maptype, m *hmap, key string) {
	mapdelete(t, m, unsafe.Pointer(&key))
}

// Lookups of string keyed maps by a byte slice, without allocating the
// key. Compiler source rewrites reach them by linkname (for example
// m[strings.ToUpper(w)]++ built in a scratch buffer).

// mapaccess_faststr_bytes returns the element slot of key string(b), or
// nil if it is absent.
func mapaccess_faststr_bytes(t *maptype, m *hmap, b []byte) unsafe.Pointer {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m == nil || m.count == 0 {
		return nil
	}
	return m.findstr(unsafe.String(unsafe.SliceData(b), len(b)))
}

// mapkeys_faststr appends the keys of the string keyed map m to dst, in
// table order (unspecified). A nil or empty map leaves dst unchanged.
func mapkeys_faststr(t *maptype, m *hmap, dst []string) []string {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m == nil || m.count == 0 {
		return dst
	}
	n := uintptr(1) << m.depth
	for i := uintptr(0); i < n; {
		tb := m.tableAt(i)
		i += uintptr(1) << (m.depth - tb.localDepth)
		for g := uintptr(0); g <= tb.mask; g++ {
			grp := m.tableGroup(tb, g)
			for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
				dst = append(dst, *(*string)(m.slotKey(grp, firstSlot(b))))
			}
		}
	}
	return dst
}

// mapentries_faststr is mapkeys_faststr that also copies the element of
// each appended key: the element of the key appended as dst[len(dst)+i]
// is stored at index i of the element array dv, which has room for
// len(m) elements.
func mapentries_faststr(t *maptype, m *hmap, dst []string, dv unsafe.Pointer) []string {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m == nil || m.count == 0 {
		return dst
	}
	j := uintptr(0)
	n := uintptr(1) << m.depth
	for i := uintptr(0); i < n; {
		tb := m.tableAt(i)
		i += uintptr(1) << (m.depth - tb.localDepth)
		for g := uintptr(0); g <= tb.mask; g++ {
			grp := m.tableGroup(tb, g)
			for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
				s := firstSlot(b)
				dst = append(dst, *(*string)(m.slotKey(grp, s)))
				typedmemmove(m.elem, unsafe.Add(dv, j*m.elem.size), m.slotElem(grp, s))
				j++
			}
		}
	}
	return dst
}

// mapassign_faststr_bytes is m[string(b)] = v: it returns the element
// slot and allocates the key string only when the key is new.
func mapassign_faststr_bytes(t *maptype, m *hmap, b []byte) unsafe.Pointer {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil {
		panicnilmap()
	}
	if m.count != 0 {
		if e := m.findstr(unsafe.String(unsafe.SliceData(b), len(b))); e != nil {
			return e
		}
	}
	return m.assignstr(string(b))
}
