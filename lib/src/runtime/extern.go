// The public runtime API that ordinary code uses. Compiled only by marmot.

package runtime

import (
	"internal/abi"
	"internal/goarch"
	"internal/goos"
	"unsafe"
)

// GOOS is the running program's operating system target.
const GOOS string = goos.GOOS

// GOARCH is the running program's architecture target.
const GOARCH string = goarch.GOARCH

// Compiler is the name of the compiler toolchain that built the binary.
const Compiler = "gc"

// buildVersion is the Go tree's version string at build time.
var buildVersion = "go1.27"

// Version returns the Go tree's version string.
func Version() string { return buildVersion }

// GOROOT returns the root of the Go tree, from $GOROOT if set.
func GOROOT() string {
	s := gogetenv("GOROOT")
	if s != "" {
		return s
	}
	return ""
}

var (
	argsCache []string
	envsCache []string
)

// cstring converts a NUL terminated C string.
func cstring(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	s, b := rawstring(n)
	memmove(unsafe.Pointer(unsafe.SliceData(b)), p, uintptr(n))
	return s
}

func goargs() []string {
	if argsCache == nil {
		n := int(rt_argc())
		argv := rt_argv()
		a := make([]string, n)
		for i := 0; i < n; i++ {
			a[i] = cstring(*(*unsafe.Pointer)(unsafe.Add(argv, uintptr(i)*ptrSize)))
		}
		argsCache = a
	}
	return argsCache
}

func goenvs() []string {
	if envsCache == nil {
		envp := rt_envp()
		n := 0
		for *(*unsafe.Pointer)(unsafe.Add(envp, uintptr(n)*ptrSize)) != nil {
			n++
		}
		e := make([]string, n)
		for i := 0; i < n; i++ {
			e[i] = cstring(*(*unsafe.Pointer)(unsafe.Add(envp, uintptr(i)*ptrSize)))
		}
		envsCache = e
	}
	return envsCache
}

func gogetenv(key string) string {
	for _, s := range goenvs() {
		if len(s) > len(key) && s[len(key)] == '=' && s[:len(key)] == key {
			return s[len(key)+1:]
		}
	}
	return ""
}

// LockOSThread wires the calling goroutine to its current OS thread:
// until as many UnlockOSThread calls undo it, the goroutine runs only on
// this thread and no other goroutine runs there. A goroutine that exits
// without undoing it ends the thread, as in gc.
func LockOSThread() { rt_lock_os_thread() }

// UnlockOSThread undoes an earlier call to LockOSThread. With none in
// force it does nothing.
func UnlockOSThread() { rt_unlock_os_thread() }

//go:linkname rt_lock_os_thread rt_lock_os_thread
func rt_lock_os_thread()

//go:linkname rt_unlock_os_thread rt_unlock_os_thread
func rt_unlock_os_thread()

// Breakpoint executes a breakpoint trap.
func Breakpoint() { throw("runtime.Breakpoint") }

// NumCgoCall returns the number of cgo calls made by the current process.
func NumCgoCall() int64 { return rt_num_cgo_call() }

//go:linkname rt_num_cgo_call rt_num_cgo_call
func rt_num_cgo_call() int64

// Stack traces. Callers walks the frame record chain; the backend's pc
// table (pcln.go) maps the pcs to functions, files and lines, and (table
// version 3) to the frames of calls that LLVM inlined.

// The pc table of the binary, loaded on first use.
var (
	pclnTab   pclnTable
	pclnState uint32 // 0: not loaded yet, 1: loaded, 2: the binary has none
)

func pclntab() *pclnTable {
	switch atomicLoad32(&pclnState) {
	case 1:
		return &pclnTab
	case 2:
		return nil
	}
	var data unsafe.Pointer
	var n int
	var base uintptr
	if rt_pcln(&data, &n, &base) != 0 {
		// Racing loaders store the same values.
		if pclnTab.init(data, uintptr(n), base) {
			atomicStore32(&pclnState, 1)
			return &pclnTab
		}
	}
	atomicStore32(&pclnState, 2)
	return nil
}

// pcLookup describes the function holding pc.
func pcLookup(pc uintptr) (pcInfo, bool) {
	t := pclntab()
	if t == nil {
		return pcInfo{}, false
	}
	return t.lookup(pc)
}

// maxInlineDepth bounds the logical frames taken for one pc.
const maxInlineDepth = 32

// pcFrames stores the logical frames at pc (inlined calls first) in out.
func pcFrames(pc uintptr, out []pcInfo) int {
	t := pclntab()
	if t == nil {
		return 0
	}
	return t.frames(pc, out)
}

// Caller reports file and line number information about function
// invocations on the calling goroutine's stack. skip 0 is the caller of
// Caller.
//
//go:noinline
func Caller(skip int) (pc uintptr, file string, line int, ok bool) {
	if skip < 0 {
		return 0, "", 0, false
	}
	// skip counts logical frames as gc shows them (frames_marmot.go): walk
	// physical frames, expand the inlined calls of each, elide wrappers.
	var arr [128]uintptr
	rpc := arr[:]
	n := callers(getcallerfp(), 0, rpc)
	if n == len(rpc) && skip+16 > len(rpc) {
		// gc's Caller reaches any depth: a skip past a full array walks
		// again into a buffer that holds it. Only such a deep call
		// allocates.
		rpc = make([]uintptr, skip+16)
		n = callers(getcallerfp(), 0, rpc)
	}
	var c frameCursor
	for {
		f, p, _, more := c.next(rpc[:n])
		if !more {
			return 0, "", 0, false
		}
		if skip > 0 {
			skip--
			continue
		}
		if f.line == 0 && f.file == "" {
			return p, "", 0, false
		}
		// A frame inlined at p: a pc of its own (gc), so that FuncForPC
		// names this frame and not the innermost one.
		if t := pclntab(); t != nil && c.n > 1 {
			if h, ok := t.homePC(p-1, c.j-1); ok {
				return h, f.filePrefix + f.file, f.line, true
			}
			// No code of its own: a virtual pc (pcln.go), as gc's inline mark.
			if v, ok := t.virtualPC(p-1, c.j-1); ok {
				return v, f.filePrefix + f.file, f.line, true
			}
		}
		// Otherwise p is a return address. As gc's Caller (Frame.PC), return
		// the address before it, inside the call: the return address can be
		// the first byte of the next inlined call's code (-release), where
		// FuncForPC names that call's function.
		return p - 1, f.filePrefix + f.file, f.line, true
	}
}

// Callers fills pc with the return program counters of function
// invocations on the calling goroutine's stack, found by walking the
// frame record chain. skip 0 and 1 both start at the caller of Callers
// (marmot has no pc for Callers itself).
//
//go:noinline
func Callers(skip int, pc []uintptr) int {
	if skip > 0 {
		skip--
	}
	// skip counts logical frames with gc's elision, decoding only the
	// skipped frames; the rest are physical return addresses, less those
	// whose every logical frame is elided. When skip ends inside the inlined
	// frames of one address, that address comes first and the goroutine
	// records how many of its frames CallersFrames leaves out.
	// gc's Callers is not capped. A walk that fills the array, when pc and
	// skip can need more, walks again into a buffer that holds them: only
	// a stack deeper than the array allocates. The runtime's own walks
	// (the block and mutex profiles) ask for fewer frames than the array
	// holds and never allocate.
	var arr [128]uintptr
	buf := arr[:]
	k := callers(getcallerfp(), 0, buf)
	if need := len(pc) + skip + 16; k == len(buf) && need > len(buf) {
		buf = make([]uintptr, need)
		k = callers(getcallerfp(), 0, buf)
	}
	var c frameCursor
	for ; skip > 0; skip-- {
		if _, _, _, ok := c.next(buf[:k]); !ok {
			return 0
		}
	}
	g := getg()
	g.callersTrimPC, g.callersTrimN = 0, 0
	n := 0
	if c.j > 0 && c.j < c.n && n < len(pc) {
		pc[n] = c.pc
		n++
		g.callersTrimPC, g.callersTrimN = c.pc, int32(c.j)
		// The rest of this address's frames decide the callee of the next.
		for _, f := range c.fr[c.j:c.n] {
			c.innerPanic = panicEntry(&f, frameKindOf(&f))
		}
	}
	inner := c.innerPanic
	for _, p := range buf[c.i:k] {
		if n >= len(pc) {
			break
		}
		shown, out := physicalShown(p, inner)
		inner = out
		if shown {
			pc[n] = p
			n++
		}
	}
	return n
}

// Func represents a function in the running binary.
type Func struct {
	opaque struct{}
	entry  uintptr
	name   string
}

// FuncForPC returns a *Func describing the function at pc, or nil. If pc
// is in code inlined from other functions, it describes the innermost
// one, with the entry of the outermost (as gc). pc is often a return
// address (from Caller or Callers): when pc itself is outside inlined
// code but pc-1 (the call) is inside, the call decides.
func FuncForPC(pc uintptr) *Func {
	var fr [maxInlineDepth]pcInfo
	n := pcFrames(pc, fr[:])
	if n == 0 {
		return nil
	}
	if n == 1 && pc > fr[0].entry {
		var fr1 [maxInlineDepth]pcInfo
		if m := pcFrames(pc-1, fr1[:]); m > 1 && fr1[m-1].entry == fr[0].entry {
			fr, n = fr1, m
		}
	}
	inner := fr[0]
	if s := entryName(&inner); s != "" {
		return &Func{entry: fr[n-1].entry, name: s}
	}
	return &Func{entry: fr[n-1].entry, name: inner.namePrefix + inner.name}
}

// Name returns the name of the function.
func (f *Func) Name() string {
	if f == nil {
		return ""
	}
	return f.name
}

// Entry returns the entry address of the function.
func (f *Func) Entry() uintptr {
	if f == nil {
		return 0
	}
	return f.entry
}

// FileLine returns the file name and line number of pc.
func (f *Func) FileLine(pc uintptr) (file string, line int) {
	if t := pclntab(); t != nil {
		if _, _, virtual := t.realPC(pc); virtual {
			var fr [maxInlineDepth]pcInfo
			if pcFrames(pc, fr[:]) == 0 {
				return "?", 0
			}
			return fr[0].filePrefix + fr[0].file, fr[0].line
		}
	}
	info, ok := pcLookup(pc)
	if !ok {
		return "?", 0
	}
	return info.filePrefix + info.file, info.line
}

// Frame is the information returned by Frames for each call frame.
type Frame struct {
	PC        uintptr
	Func      *Func
	Function  string
	File      string
	Line      int
	startLine int
	Entry     uintptr
}

// Frames may be used to get function/file/line information for a slice of
// PC values returned by Callers.
type Frames struct {
	callers []uintptr
	cur     frameCursor
	started bool
	trim    int // logical frames of callers[0] Callers left out
	peek    Frame
	peeked  bool
}

// CallersFrames takes a slice of PCs returned by Callers.
func CallersFrames(callers []uintptr) *Frames {
	return &Frames{callers: callers}
}

// fill decodes the next frame to return into ci.peek.
func (ci *Frames) fill() bool {
	if !ci.started {
		ci.started = true
		if g := getg(); len(ci.callers) > 0 && g.callersTrimN > 0 && g.callersTrimPC == ci.callers[0] {
			ci.trim = int(g.callersTrimN)
		}
	}
	for {
		info, pc, last, ok := ci.cur.next(ci.callers)
		if !ok {
			return false
		}
		if ci.trim > 0 && ci.cur.i == 1 && ci.cur.j <= ci.trim {
			continue
		}
		// As gc, PC is the return address minus one: inside the call, so
		// that FuncForPC(PC) names this frame's code and not the next.
		f := Frame{
			PC:       pc - 1,
			Function: info.namePrefix + info.name,
			File:     info.filePrefix + info.file,
			Line:     info.line,
		}
		if last && info.entry != 0 {
			// The physical function; inlined frames have no entry (as in gc).
			f.Entry = info.entry
			f.Func = &Func{entry: info.entry, name: f.Function}
		}
		ci.peek, ci.peeked = f, true
		return true
	}
}

// Next returns a Frame and whether there are more frames.
func (ci *Frames) Next() (frame Frame, more bool) {
	if !ci.peeked && !ci.fill() {
		return Frame{}, false
	}
	frame = ci.peek
	ci.peeked = false
	return frame, ci.fill()
}

// Stack formats a stack trace of the calling goroutine into buf and
// returns the number of bytes written. all is ignored: marmot prints only
// the calling goroutine.
//
//go:noinline
func Stack(buf []byte, all bool) int {
	n := copy(buf, "goroutine "+itoa(getg().goid)+" [running]:\n")
	// Every frame of the goroutine, as gc walks it: a deep stack takes a
	// larger buffer than the array.
	var arr [128]uintptr
	pcs := arr[:]
	k := callers(getcallerfp(), 0, pcs)
	for k == len(pcs) {
		pcs = make([]uintptr, 2*len(pcs))
		k = callers(getcallerfp(), 0, pcs)
	}
	n += stackFrames(buf[n:], pcs[:k])
	var parent int64
	gopc := rt_gcreator(&parent)
	n += createdBy(buf[n:], gopc, parent)
	if all {
		// The others, with the world stopped while their frames are read.
		cnt := rt_gstacks(nil, 0)
		gs := make([]gstackRec, cnt+cnt/4+16)
		m := rt_gstacks(unsafe.Pointer(&gs[0]), len(gs))
		if m > len(gs) {
			m = len(gs)
		}
		for i := range gs[:m] {
			g := &gs[i]
			n += copy(buf[n:], "\ngoroutine "+itoa(g.id)+" ["+gstatusName(g.status&0xff, uint8(g.status>>8))+"]:\n")
			n += stackFrames(buf[n:], g.pc[:g.n])
			n += createdBy(buf[n:], g.gopc, g.parent)
		}
	}
	return n
}

// Tracebacks show at most this many innermost and outermost frames, as
// gc's tracebackInnerFrames and tracebackOuterFrames.
const (
	tracebackInnerFrames = 50
	tracebackOuterFrames = 50
)

// stackFrames writes the frames of pcs as Stack prints them, with gc's
// rules (frames_marmot.go, showFrame), and "file:line +0xOFF" as gc
// prints it: the offset of the return address in its physical function.
// Of more than tracebackInnerFrames+tracebackOuterFrames frames, the
// middle ones are one "...N frames elided..." line, as in gc.
func stackFrames(buf []byte, pcs []uintptr) int {
	total := 0
	var c frameCursor
	for first := true; ; {
		info, _, _, ok := c.next(pcs)
		if !ok {
			break
		}
		if _, show := showFrame(&info, first); show {
			first = false
			total++
		}
	}
	elide := total - tracebackInnerFrames - tracebackOuterFrames
	n := 0
	c = frameCursor{}
	first := true
	for i := 0; ; {
		info, pc, _, ok := c.next(pcs)
		if !ok {
			return n
		}
		name, show := showFrame(&info, first)
		if !show {
			continue
		}
		first = false
		i++
		if elide > 0 && i > tracebackInnerFrames && i <= tracebackInnerFrames+elide {
			if i == tracebackInnerFrames+1 {
				n += copy(buf[n:], "..."+itoa(int64(elide))+" frames elided...\n")
			}
			continue
		}
		s := name + "(...)\n\t" + info.filePrefix + info.file + ":" + itoa(int64(info.line))
		// The offset is from the start of the physical function, also for
		// an inlined frame, whose own record has no entry (as gc).
		if t := pclntab(); t != nil {
			if p, ok := t.lookup(pc - 1); ok && p.entry != 0 && pc > p.entry {
				s += " +0x" + hexString(uint64(pc-p.entry))
			}
		}
		n += copy(buf[n:], s+"\n")
	}
}

// gstackRec is rt_gstack (sched.c). Both sides pin its size, 552 bytes on
// every target: a constant out of range fails the build when they differ.
type gstackRec struct {
	id     int64
	status int32
	n      int32
	slot   unsafe.Pointer // the goroutine's *g, or nil
	pc     [64]uintptr
	gopc   uintptr // the go statement's pc in the creator, or 0
	parent int64   // the creating goroutine's id
}

const _ = uint(552 - unsafe.Sizeof(gstackRec{}))
const _ = uint(unsafe.Sizeof(gstackRec{}) - 552)

// createdBy writes gc's "created by F in goroutine N" record of a goroutine
// whose go statement is at gopc (a return address) in goroutine parent:
// the function holding the statement and its file:line. Nothing when gopc
// is 0 (the main goroutine, runtime goroutines) or names a hidden frame.
func createdBy(buf []byte, gopc uintptr, parent int64) int {
	if gopc == 0 {
		return 0
	}
	var fr [maxInlineDepth]pcInfo
	k := pcFrames(gopc-1, fr[:])
	if k == 0 {
		return 0
	}
	outer, inner := fr[k-1], fr[0]
	name, show := showFrame(&outer, false)
	if !show {
		return 0
	}
	s := "created by " + name + " in goroutine " + itoa(parent) + "\n\t" +
		inner.filePrefix + inner.file + ":" + itoa(int64(inner.line))
	if outer.entry != 0 && gopc > outer.entry {
		s += " +0x" + hexString(uint64(gopc-outer.entry))
	}
	return copy(buf, s+"\n")
}

// hexString formats v in lower-case hexadecimal.
func hexString(v uint64) string {
	var b [16]byte
	i := len(b)
	for {
		i--
		b[i] = "0123456789abcdef"[v&15]
		v >>= 4
		if v == 0 {
			break
		}
	}
	return string(b[i:])
}

//go:linkname rt_gstacks rt_gstacks
//go:noescape
func rt_gstacks(out unsafe.Pointer, n int) int

// gstatusName is the bracketed state Stack prints for a goroutine.
func gstatusName(s int32, reason uint8) string {
	switch s {
	case 1:
		return "runnable"
	case 2:
		return "running"
	case 3:
		if int(reason) < len(waitReasonNames) {
			return waitReasonNames[reason]
		}
		return "waiting"
	case 4:
		return "syscall"
	}
	return "unknown"
}

// MemStats records statistics about the memory allocator.
type MemStats struct {
	Alloc         uint64
	TotalAlloc    uint64
	Sys           uint64
	Lookups       uint64
	Mallocs       uint64
	Frees         uint64
	HeapAlloc     uint64
	HeapSys       uint64
	HeapIdle      uint64
	HeapInuse     uint64
	HeapReleased  uint64
	HeapObjects   uint64
	StackInuse    uint64
	StackSys      uint64
	MSpanInuse    uint64
	MSpanSys      uint64
	MCacheInuse   uint64
	MCacheSys     uint64
	BuckHashSys   uint64
	GCSys         uint64
	OtherSys      uint64
	NextGC        uint64
	LastGC        uint64
	PauseTotalNs  uint64
	PauseNs       [256]uint64
	PauseEnd      [256]uint64
	NumGC         uint32
	NumForcedGC   uint32
	GCCPUFraction float64
	EnableGC      bool
	DebugGC       bool
	BySize        [61]struct {
		Size    uint32
		Mallocs uint64
		Frees   uint64
	}
}

// ReadMemStats populates m with memory allocator statistics.
func ReadMemStats(m *MemStats) {
	var s rtMemstats
	rt_gc_stats(&s)
	*m = MemStats{}
	m.Alloc = s.heapAlloc
	m.HeapAlloc = s.heapAlloc
	m.TotalAlloc = s.totalAlloc
	m.Sys = s.heapSys
	m.HeapSys = s.heapSys
	// In use: the bytes of spans that hold objects, their free slots
	// included, as gc's. Idle: obtained from the OS and in no such span,
	// returned or not.
	m.HeapInuse = s.heapInuse
	if s.heapSys > s.heapInuse {
		m.HeapIdle = s.heapSys - s.heapInuse
	}
	m.HeapReleased = s.heapReleased
	m.NumForcedGC = uint32(s.numForcedGC)
	m.Mallocs = s.mallocs
	m.Frees = s.frees
	m.HeapObjects = s.mallocs - s.frees
	m.NumGC = uint32(s.numGC)
	m.PauseTotalNs = s.pauseTotalNs
	m.NextGC = s.heapGoal
	m.EnableGC = true
}

// Finalizers and cleanups.
//
// Each object with a finalizer or cleanups has one entry in finTable and
// one rt_gc_set_finalizer registration, whose callback runs them. Keys are
// stored inverted (^address): the table's memory is scanned
// conservatively, and an inverted address does not keep the object alive.

type finEntry struct {
	fn       any            // finalizer func value, nil if none
	argIface bool           // the finalizer takes an interface parameter
	argInter *interfacetype // that parameter's type when it has methods
	typ      *_type         // type of the object pointer
	cleanups []cleanupEntry
}

type cleanupEntry struct {
	id uint64
	fn func()
}

var (
	finLock       mutex
	finTable      map[uintptr]*finEntry
	cleanupNextID uint64
)

// finEntryFor returns the entry for obj, creating it on first use. The
// caller registers it with finRegister. finLock must be held.
func finEntryFor(obj unsafe.Pointer) *finEntry {
	if finTable == nil {
		finTable = make(map[uintptr]*finEntry)
	}
	key := ^uintptr(obj)
	e := finTable[key]
	if e == nil {
		e = &finEntry{}
		finTable[key] = e
	}
	return e
}

// finRegister makes the collector's registration for obj match e: a
// finalizer keeps what obj points to alive until it runs; cleanups alone
// do not, so cleanups on objects in a cycle run (as in gc). An entry with
// neither is dropped. finLock must be held.
func finRegister(obj unsafe.Pointer, e *finEntry) {
	fn := cfuncPC(abi.FuncPCABI0(runFinalizer))
	switch {
	case e.fn != nil:
		rt_gc_set_finalizer(obj, fn)
	case len(e.cleanups) != 0:
		rt_gc_set_cleanup(obj, fn)
	default:
		rt_gc_set_finalizer(obj, nil)
		delete(finTable, ^uintptr(obj))
	}
}

// SetFinalizer sets the finalizer associated with obj to finalizer, which
// is called once in a separate goroutine when obj becomes unreachable.
// A nil finalizer clears it.
func SetFinalizer(obj any, finalizer any) {
	e := efaceOf(&obj)
	if e.typ == nil {
		throw("runtime.SetFinalizer: first argument is nil")
	}
	if e.typ.kind != kindPointer {
		throw("runtime.SetFinalizer: first argument is " + e.typ.str + ", not pointer")
	}
	if e.data == nil {
		throw("nil elem type!")
	}
	f := efaceOf(&finalizer)
	argIface := false
	var argInter *interfacetype
	if f.typ != nil {
		if f.typ.kind != kindFunc {
			throw("runtime.SetFinalizer: second argument is " + f.typ.str + ", not a function")
		}
		// As gc: the object must be assignable to the parameter.
		ft := (*functype)(unsafe.Pointer(f.typ))
		ok := false
		if ft.inCount == 1 {
			switch fint := ft.param(0); {
			case fint == e.typ:
				ok = true
			case fint.kind == kindPointer:
				// Both pointers to the same element type, one of them unnamed.
				ok = (fint.tflag&tflagNamed == 0 || e.typ.tflag&tflagNamed == 0) &&
					(*ptrtype)(unsafe.Pointer(fint)).elem == (*ptrtype)(unsafe.Pointer(e.typ)).elem
			case fint.kind == kindInterface:
				argIface = true
				it := (*interfacetype)(unsafe.Pointer(fint))
				if it.mcount == 0 {
					ok = true
				} else if assertE2I2(it, e.typ) != nil {
					ok = true
					argInter = it
				}
			}
		}
		if !ok {
			throw("runtime.SetFinalizer: cannot pass " + e.typ.str + " to finalizer " + f.typ.str)
		}
	}
	lock(&finLock)
	if raceenabled {
		raceSkip(1) // the finTable bookkeeping makes no race annotations
	}
	if f.typ == nil {
		// gc removes the finalizer; the object's registration goes too
		// unless it has cleanups.
		if ent := finTable[^uintptr(e.data)]; ent != nil {
			ent.fn = nil
			finRegister(e.data, ent)
		}
		if raceenabled {
			raceSkip(-1)
		}
		unlock(&finLock)
		return
	}
	ent := finEntryFor(e.data)
	if ent.fn != nil {
		unlock(&finLock)
		throw("runtime.SetFinalizer: finalizer already set")
	}
	ent.fn = finalizer
	ent.argIface = argIface
	ent.argInter = argInter
	ent.typ = e.typ
	finRegister(e.data, ent)
	if raceenabled {
		raceSkip(-1)
	}
	unlock(&finLock)
}

// finRunning is the number of runFinalizer calls in progress and finRuns
// the number started, for blockUntilEmptyFinalizerQueue.
var finRunning, finRuns uint64

// blockUntilEmptyFinalizerQueue waits until no finalizer or cleanup is
// running and none has started for a quiet period, or until timeout
// nanoseconds pass, and reports whether the queue drained. The C core's
// queue is not visible, so a finalizer queued but not started within the
// quiet period is missed. Used by tests (sync, unique, runtime).
func blockUntilEmptyFinalizerQueue(timeout int64) bool {
	const quiet = 2e6 // ns
	start := nanotime()
	runs := atomicLoad64(&finRuns)
	since := start
	for {
		now := nanotime()
		if r := atomicLoad64(&finRuns); r != runs || atomicLoad64(&finRunning) != 0 {
			runs, since = r, now
		} else if now-since >= quiet {
			return true
		}
		if now-start >= timeout {
			return false
		}
		rt_sleep(100e3)
	}
}

//go:linkname unique_runtime_blockUntilEmptyCleanupQueue unique.runtime_blockUntilEmptyCleanupQueue
func unique_runtime_blockUntilEmptyCleanupQueue(timeout int64) bool {
	return blockUntilEmptyFinalizerQueue(timeout)
}

//go:linkname sync_test_runtime_blockUntilEmptyCleanupQueue sync_test.runtime_blockUntilEmptyCleanupQueue
func sync_test_runtime_blockUntilEmptyCleanupQueue(timeout int64) bool {
	return blockUntilEmptyFinalizerQueue(timeout)
}

// haveHighResSleep reports that time.Sleep has about 1 ms resolution or
// better (read by the time package tests).
var haveHighResSleep = true

// runFinalizer is called by the collector, on a runtime goroutine, for an
// object that became unreachable.
func runFinalizer(obj unsafe.Pointer) {
	atomicXadd64(&finRuns, 1)
	atomicXadd64(&finRunning, 1)
	defer atomicXadd64(&finRunning, -1)
	lock(&finLock)
	if raceenabled {
		raceSkip(1) // the finTable bookkeeping makes no race annotations
	}
	key := ^uintptr(obj)
	ent := finTable[key]
	delete(finTable, key)
	if raceenabled {
		raceSkip(-1)
	}
	unlock(&finLock)
	if ent == nil {
		return
	}
	if raceenabled {
		raceFingo()
	}
	if ent.fn == nil {
		for _, c := range ent.cleanups {
			c.fn()
		}
		return
	}
	fn := ent.fn
	ent.fn = nil
	if len(ent.cleanups) != 0 {
		// As gc: the finalizer runs first, and the cleanups wait until the
		// object is unreachable again (the finalizer may store it).
		lock(&finLock)
		finTable[key] = ent
		finRegister(obj, ent)
		unlock(&finLock)
	}
	// The finalizer is func(*T), func(any) or func(I) for an interface I
	// with methods; results are ignored.
	fv := efaceOf(&fn).data
	if ent.argInter != nil {
		var arg iface
		arg.tab = assertE2I(ent.argInter, ent.typ)
		arg.data = obj
		f := *(*func(iface))(unsafe.Pointer(&fv))
		f(arg)
		return
	}
	if ent.argIface {
		var arg any
		ae := efaceOf(&arg)
		ae.typ = ent.typ
		ae.data = obj
		f := *(*func(any))(unsafe.Pointer(&fv))
		f(arg)
		return
	}
	f := *(*func(unsafe.Pointer))(unsafe.Pointer(&fv))
	f(obj)
}

// Cleanup is a handle to a cleanup call for a specific object.
type Cleanup struct {
	id  uint64
	key uintptr // ^address of the object
}

// AddCleanup attaches a cleanup function to ptr: some time after ptr
// becomes unreachable, the runtime calls cleanup(arg) on a separate
// goroutine. cleanup and arg must not reference ptr, or it never becomes
// unreachable.
func AddCleanup[T, S any](ptr *T, cleanup func(S), arg S) Cleanup {
	if ptr == nil {
		throw("runtime.AddCleanup: ptr is nil")
	}
	p := unsafe.Pointer(ptr)
	fn := func() { cleanup(arg) }
	lock(&finLock)
	if raceenabled {
		raceSkip(1) // the finTable bookkeeping makes no race annotations
	}
	cleanupNextID++
	id := cleanupNextID
	ent := finEntryFor(p)
	ent.cleanups = append(ent.cleanups, cleanupEntry{id: id, fn: fn})
	finRegister(p, ent)
	if raceenabled {
		raceSkip(-1)
	}
	unlock(&finLock)
	return Cleanup{id: id, key: ^uintptr(p)}
}

// Stop cancels the cleanup call.
func (c Cleanup) Stop() {
	if c.id == 0 {
		return
	}
	lock(&finLock)
	if raceenabled {
		raceSkip(1) // the finTable bookkeeping makes no race annotations
	}
	if ent := finTable[c.key]; ent != nil {
		for i, ce := range ent.cleanups {
			if ce.id == c.id {
				ent.cleanups = append(ent.cleanups[:i], ent.cleanups[i+1:]...)
				break
			}
		}
		finRegister(unsafe.Pointer(^c.key), ent)
	}
	if raceenabled {
		raceSkip(-1)
	}
	unlock(&finLock)
}

// A Pinner is a set of Go objects each pinned to a fixed location in
// memory. marmot's collector never moves objects, so pinning is a no-op.
type Pinner struct {
	refs []unsafe.Pointer
}

// Pin pins a Go object. The pins are recorded for cgo's pointer check.
func (p *Pinner) Pin(pointer any) {
	ptr := efaceOf(&pointer).data
	p.refs = append(p.refs, ptr)
	pinAdd(ptr, 1)
}

// Unpin unpins all pinned objects of the Pinner.
func (p *Pinner) Unpin() {
	for _, ptr := range p.refs {
		pinAdd(ptr, -1)
	}
	p.refs = nil
}

// runtimeMain stands for gc's runtime.main where marmot has no frame of its
// own (-release inlines marmot_main into gstart): Caller returns a pc in it
// for that frame, so FuncForPC names it runtime.main (frameKindOf). It is
// never called.
//
//go:noinline
func runtimeMain() {
	for {
		Gosched()
	}
}

var runtimeMainEntry uintptr

// runtimeMainPC returns a pc inside runtimeMain.
func runtimeMainPC() uintptr {
	if runtimeMainEntry == 0 {
		f := runtimeMain
		pc := **(**uintptr)(unsafe.Pointer(&f))
		// A func value may point at a wrapper ($fv): use the function itself
		// when the table knows it.
		if t := pclntab(); t != nil {
			if info, ok := t.lookup(pc); ok && info.name != "runtimeMain" {
				pc = 0
			}
		}
		runtimeMainEntry = pc
	}
	if runtimeMainEntry == 0 {
		return 0
	}
	return runtimeMainEntry + 1
}
