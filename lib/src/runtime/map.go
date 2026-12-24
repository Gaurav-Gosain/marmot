// Maps: an open addressing hash table in the swiss table style.
//
// The table is an array of groups. A group holds 8 control bytes (one
// uint64) followed by 8 slots; a slot holds a key and then an element. A
// control byte is ctrlEmpty, ctrlDeleted, or for a full slot the low 7 bits
// (h2) of the key's hash. The upper hash bits (h1) select the first group;
// probing visits groups in triangular order, which covers every group of a
// power of two table. Control bytes are matched 8 at a time with plain
// 64 bit arithmetic.
//
// The load factor is at most 7/8. When an insert finds no room the table is
// rebuilt into a new array (twice the size, or the same size when deleted
// slots dominate). Entries never move inside an array, so an iterator that
// holds an older array stays valid: for each entry of its array it looks
// the key up in the current table to see whether the entry still exists and
// to get its current element.
//
// Maps with 4, 8, 16 byte plain memory keys or string keys use fast paths.
//
// An element larger than maxInlineElem bytes is stored outside the table
// (as gc does): the slot holds a pointer to it, allocated when the key is
// inserted. Empty slots then cost a pointer, not an element, and growth
// moves the pointer. Pure file. MARMOT_MAPDIR=1 builds map_dir.go instead.
//go:build !marmot_mapdir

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
)

var zeroVal [maxZero]byte

// hmap is the map header. A map value is a *hmap.
type hmap struct {
	count      int // number of live entries; must be first (maplen)
	seed       uintptr
	groups     unsafe.Pointer // ngroups groups
	mask       uintptr        // ngroups - 1
	growthLeft int            // empty slots that can still be filled
	tombstones int
	clearSeq   uint32
	iterSeq    uint32 // iterations started, for the random start slot
	keyKind    uint8
	noscan     bool
	gcbits     *byte // pointer bitmap of one group, nil to scan conservatively
	key        *_type
	elem       *_type
	elemOff    uintptr // offset of the element (or of the pointer to it) in a slot
	indirect   bool    // the slot holds a pointer to the element
	slotSize   uintptr
	groupSize  uintptr
}

// hiter is a map iteration. The compiler allocates it (zeroed) and reads
// key and elem after each mapiterinit/mapiternext call; key is nil when the
// iteration is over.
type hiter struct {
	key  unsafe.Pointer
	elem unsafe.Pointer
	t    *maptype
	m    *hmap

	groups   unsafe.Pointer // array being iterated
	mask     uintptr
	start    uintptr // random first slot index
	i        uintptr // slots visited
	clearSeq uint32
}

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
		m.resize(groupsForCount(uintptr(hint)))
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

func (m *hmap) group(g uintptr) unsafe.Pointer {
	return unsafe.Add(m.groups, g*m.groupSize)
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

// find returns the slot of key k, or nil.
func (m *hmap) find(k unsafe.Pointer, hash uintptr) (grp unsafe.Pointer, slot uintptr) {
	if m.groups == nil {
		return nil, 0
	}
	h2 := hash & 0x7f
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp = m.group(g)
		ctrl := *ctrlOf(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			s := firstSlot(b)
			if m.keyEqual(m.slotKey(grp, s), k) {
				return grp, s
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil, 0
		}
		g = (g + i) & m.mask
	}
}

// find64 is find for 8 byte plain memory keys.
func (m *hmap) find64(key uint64) unsafe.Pointer {
	hash := fmix64(key ^ uint64(m.seed))
	h2 := hash & 0x7f
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(m.groups, g*m.groupSize)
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
		g = (g + i) & m.mask
	}
}

// hash128 hashes a 16 byte plain memory key given as two words.
func hash128(k0, k1 uint64, seed uintptr) uintptr {
	return fmix64((k0^uint64(seed))*0x9e3779b97f4a7c15 ^ k1)
}

// find128 is find for 16 byte plain memory keys.
func (m *hmap) find128(k0, k1 uint64) unsafe.Pointer {
	hash := hash128(k0, k1, m.seed)
	h2 := hash & 0x7f
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(m.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := (*[2]uint64)(unsafe.Add(grp, 8+firstSlot(b)*m.slotSize))
			if slot[0] == k0 && slot[1] == k1 {
				return m.elemAt(unsafe.Pointer(slot))
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & m.mask
	}
}

// find32 is find for 4 byte plain memory keys.
func (m *hmap) find32(key uint32) unsafe.Pointer {
	hash := fmix64(uint64(key) ^ uint64(m.seed))
	h2 := hash & 0x7f
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(m.groups, g*m.groupSize)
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
		g = (g + i) & m.mask
	}
}

// findstr is find for string keys.
func (m *hmap) findstr(key string) unsafe.Pointer {
	hash := hashBytes(unsafe.Pointer(unsafe.StringData(key)), uintptr(len(key)), m.seed)
	h2 := hash & 0x7f
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp := unsafe.Add(m.groups, g*m.groupSize)
		ctrl := *(*uint64)(grp)
		for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
			slot := unsafe.Add(grp, 8+firstSlot(b)*m.slotSize)
			if k := *(*string)(slot); len(k) == len(key) &&
				(unsafe.StringData(k) == unsafe.StringData(key) || k == key) {
				return m.elemAt(slot)
			}
		}
		if matchEmpty(ctrl) != 0 {
			return nil
		}
		g = (g + i) & m.mask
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
	grp, s := m.find(k, hash)
	if grp == nil {
		return nil
	}
	return m.slotElem(grp, s)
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

// mapassign implements m[k] = v: it returns the slot where the caller
// stores the element. The key is stored by mapassign.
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
	for {
		if m.groups == nil {
			m.resize(1)
		}
		h2 := hash & 0x7f
		g := (hash >> 7) & m.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := m.group(g)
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
			g = (g + i) & m.mask
		}
		// Not present. insGrp is set: the probe ended at a group with an
		// empty slot.
		wasEmpty := *(*uint8)(unsafe.Add(insGrp, insSlot)) == ctrlEmpty
		if wasEmpty && m.growthLeft == 0 {
			m.grow()
			continue
		}
		if wasEmpty {
			m.growthLeft--
		} else {
			m.tombstones--
		}
		setCtrl(insGrp, insSlot, uint8(h2))
		typedmemmove(m.key, m.slotKey(insGrp, insSlot), key)
		m.count++
		return m.newElem(m.slotKey(insGrp, insSlot))
	}
}

// insertAt claims the empty or deleted slot s of grp for a new key with
// hash h2 and returns the element slot, or nil if the table must grow
// first.
func (m *hmap) insertAt(grp unsafe.Pointer, s uintptr, h2 uintptr) unsafe.Pointer {
	wasEmpty := *(*uint8)(unsafe.Add(grp, s)) == ctrlEmpty
	if wasEmpty && m.growthLeft == 0 {
		return nil
	}
	if wasEmpty {
		m.growthLeft--
	} else {
		m.tombstones--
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
		if m.groups == nil {
			m.resize(1)
		}
		g := (hash >> 7) & m.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(m.groups, g*m.groupSize)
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
			g = (g + i) & m.mask
		}
		if slot := m.insertAt(insGrp, insSlot, h2); slot != nil {
			*(*uint64)(slot) = key
			return m.newElem(slot)
		}
		m.grow()
	}
}

// assign128 is mapassign for 16 byte plain memory keys.
func (m *hmap) assign128(k0, k1 uint64) unsafe.Pointer {
	hash := hash128(k0, k1, m.seed)
	h2 := hash & 0x7f
	for {
		if m.groups == nil {
			m.resize(1)
		}
		g := (hash >> 7) & m.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(m.groups, g*m.groupSize)
			ctrl := *(*uint64)(grp)
			for b := matchH2(ctrl, h2); b != 0; b &= b - 1 {
				slot := (*[2]uint64)(unsafe.Add(grp, 8+firstSlot(b)*m.slotSize))
				if slot[0] == k0 && slot[1] == k1 {
					return m.elemAt(unsafe.Pointer(slot))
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
			g = (g + i) & m.mask
		}
		if slot := m.insertAt(insGrp, insSlot, h2); slot != nil {
			*(*[2]uint64)(slot) = [2]uint64{k0, k1}
			return m.newElem(slot)
		}
		m.grow()
	}
}

// assign32 is mapassign for 4 byte plain memory keys.
func (m *hmap) assign32(key uint32) unsafe.Pointer {
	hash := fmix64(uint64(key) ^ uint64(m.seed))
	h2 := hash & 0x7f
	for {
		if m.groups == nil {
			m.resize(1)
		}
		g := (hash >> 7) & m.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(m.groups, g*m.groupSize)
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
			g = (g + i) & m.mask
		}
		if slot := m.insertAt(insGrp, insSlot, h2); slot != nil {
			*(*uint32)(slot) = key
			return m.newElem(slot)
		}
		m.grow()
	}
}

// assignstr is mapassign for string keys.
func (m *hmap) assignstr(key string) unsafe.Pointer {
	hash := hashBytes(unsafe.Pointer(unsafe.StringData(key)), uintptr(len(key)), m.seed)
	h2 := hash & 0x7f
	for {
		if m.groups == nil {
			m.resize(1)
		}
		g := (hash >> 7) & m.mask
		var insGrp unsafe.Pointer
		var insSlot uintptr
		for i := uintptr(1); ; i++ {
			grp := unsafe.Add(m.groups, g*m.groupSize)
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
			g = (g + i) & m.mask
		}
		if slot := m.insertAt(insGrp, insSlot, h2); slot != nil {
			*(*string)(slot) = key
			return m.newElem(slot)
		}
		m.grow()
	}
}

// grow rebuilds the table when it is full: twice as large, or the same
// size if at least half of the used slots are tombstones.
func (m *hmap) grow() {
	n := m.mask + 1
	if m.tombstones < m.count {
		n *= 2
	}
	m.resize(n)
}

// resize moves all entries into a new array of n groups.
func (m *hmap) resize(n uintptr) {
	oldGroups := m.groups
	oldN := uintptr(0)
	if oldGroups != nil {
		oldN = m.mask + 1
	}
	size := n * m.groupSize
	switch {
	case m.noscan:
		m.groups = mallocgc(size, nil)
	case m.gcbits != nil:
		m.groups = mallocPrecise(size, m.gcbits, m.groupSize)
	default:
		m.groups = mallocConservative(size)
	}
	for g := uintptr(0); g < n; g++ {
		*ctrlOf(m.group(g)) = lsbs * ctrlEmpty
	}
	m.mask = n - 1
	m.growthLeft = int(n * groupSlots * 7 / 8)
	m.tombstones = 0
	for g := uintptr(0); g < oldN; g++ {
		grp := unsafe.Add(oldGroups, g*m.groupSize)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			s := firstSlot(b)
			k := m.slotKey(grp, s)
			m.insertNew(k, m.slotElem(grp, s), m.hash(k))
		}
	}
	// Only an iterator can still hold the old array (it reads its own
	// array to stay valid). A map that was never iterated has none: give
	// the old array back now instead of at the next collection (not during
	// a concurrent mark, which may hold it already). A reader racing this
	// writer (undefined behavior) may then read reused memory instead of a
	// stale table.
	if oldGroups != nil && m.iterSeq == 0 {
		rt_free_idle(oldGroups, oldN*m.groupSize)
	}
}

// keeps: p, on a free list.
//
//go:linkname rt_free_idle rt_free_idle
func rt_free_idle(p unsafe.Pointer, size uintptr)

// insertNew inserts an entry known to be absent into a table with room.
// It does not change count.
func (m *hmap) insertNew(k, e unsafe.Pointer, hash uintptr) {
	g := (hash >> 7) & m.mask
	for i := uintptr(1); ; i++ {
		grp := m.group(g)
		if b := matchEmptyOrDeleted(*ctrlOf(grp)); b != 0 {
			s := firstSlot(b)
			setCtrl(grp, s, uint8(hash&0x7f))
			typedmemmove(m.key, m.slotKey(grp, s), k)
			if m.indirect {
				*(*unsafe.Pointer)(unsafe.Add(m.slotKey(grp, s), m.elemOff)) = e // the same element
			} else {
				typedmemmove(m.elem, m.slotElem(grp, s), e)
			}
			m.growthLeft--
			return
		}
		g = (g + i) & m.mask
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
	grp, s := m.find(key, hash)
	if grp == nil {
		return
	}
	// Clear the slot so the collector does not keep its referents.
	memclrNoHeapPointers(m.slotKey(grp, s), m.slotSize)
	if matchEmpty(*ctrlOf(grp)) != 0 {
		// Probes never continue past a group with an empty slot, so
		// this slot can become empty again.
		setCtrl(grp, s, ctrlEmpty)
		m.growthLeft++
	} else {
		setCtrl(grp, s, ctrlDeleted)
		m.tombstones++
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

// mapclear implements clear(m).
func mapclear(t *maptype, m *hmap) {
	if raceenabled && m != nil {
		raceWriteAddr(unsafe.Pointer(m))
	}
	if m == nil || m.groups == nil {
		return
	}
	n := m.mask + 1
	memclrNoHeapPointers(m.groups, n*m.groupSize)
	for g := uintptr(0); g < n; g++ {
		*ctrlOf(m.group(g)) = lsbs * ctrlEmpty
	}
	m.count = 0
	m.tombstones = 0
	m.growthLeft = int(n * groupSlots * 7 / 8)
	m.clearSeq++
	// A new seed makes NaN keys and collisions independent of the past.
	m.seed = uintptr(cheaprand64())
}

// mapiterinit starts an iteration over m and advances it to the first
// entry. it must be zeroed.
func mapiterinit(t *maptype, m *hmap, it *hiter) {
	mapiterstart(t, m, it)
	mapiternext(it)
}

// mapiterstart starts an iteration over m before its first entry: the
// first mapiternext gives the first entry. A compiled range calls
// mapiternext at the head of each round, then reads it.key and it.elem, so
// the body runs with the iterator on the entry it produced: a delete in the
// body of an entry not yet produced takes it out of the iteration (the Go
// spec), where an iterator already advanced to it would read a cleared slot
// (a nil element, key zero, a key twice). it must be zeroed.
func mapiterstart(t *maptype, m *hmap, it *hiter) {
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	it.t = t
	it.m = m
	it.key = nil
	it.elem = nil
	if m == nil || m.count == 0 || m.groups == nil {
		return
	}
	it.groups = m.groups
	it.mask = m.mask
	// A different pseudo random start for every iteration: the map seed
	// mixed with a per-map counter (cheaper than the goroutine's random
	// state, which needs getg).
	// iterSeq never returns to 0 (resize frees old arrays only while it is 0).
	seq := atomicXadd32(&m.iterSeq, 1)
	if seq == 0 {
		atomicXadd32(&m.iterSeq, 1)
	}
	it.start = fmix64(uint64(m.seed) ^ uint64(seq)*0x9e3779b97f4a7c15)
	it.i = 0
	it.clearSeq = m.clearSeq
}

// mapiternext advances it to the next entry; it.key is nil at the end.
func mapiternext(it *hiter) {
	m := it.m
	if raceenabled && m != nil {
		raceReadAddr(unsafe.Pointer(m))
	}
	if m == nil || it.groups == nil {
		it.key = nil
		it.elem = nil
		return
	}
	total := (it.mask + 1) * groupSlots
	for it.i < total {
		j := (it.start + it.i) & (total - 1)
		it.i++
		grp := unsafe.Add(it.groups, (j>>3)*m.groupSize)
		s := j & 7
		c := *(*uint8)(unsafe.Add(grp, s))
		if c&ctrlEmpty != 0 {
			continue // empty or deleted
		}
		k := m.slotKey(grp, s)
		e := m.slotElem(grp, s)
		if it.groups != m.groups {
			// The table was rebuilt since the iteration started. Report
			// the entry only if it is still in the map, with its current
			// element.
			if !m.keyEqual(k, k) {
				// NaN keys cannot be looked up; they stay unless the
				// map was cleared.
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
	it.key = nil
	it.elem = nil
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
	for g := uintptr(0); g <= m.mask; g++ {
		grp := m.group(g)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			dst = append(dst, *(*string)(m.slotKey(grp, firstSlot(b))))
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
	i := uintptr(0)
	for g := uintptr(0); g <= m.mask; g++ {
		grp := m.group(g)
		for b := matchFull(*ctrlOf(grp)); b != 0; b &= b - 1 {
			s := firstSlot(b)
			dst = append(dst, *(*string)(m.slotKey(grp, s)))
			typedmemmove(m.elem, unsafe.Add(dv, i*m.elem.size), m.slotElem(grp, s))
			i++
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
