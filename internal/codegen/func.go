package codegen

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/mlir"
	"github.com/Gaurav-Gosain/marmot/internal/ssadefer"
	"github.com/Gaurav-Gosain/marmot/verify/ssacheck"
	"golang.org/x/tools/go/ssa"
)

// funcGen translates one SSA function.
type funcGen struct {
	m  *moduleGen
	fn *ssa.Function
	// fmaSides marks the operands of an add or subtract that are explicit
	// float conversions, and fmaRounded the values that a conversion
	// yields elsewhere: neither fuses into a multiply-add (findRounded).
	fmaSides   map[*ssa.BinOp][2]bool
	fmaRounded map[ssa.Value]bool
	// frameUsed counts the bytes of every slot of this frame (alloca), each
	// rounded up to 16, against the target's frame total (frameFull).
	frameUsed int64
	// goForLatch is the block that closes an iteration of the go for loop
	// when fn is a go for body (gofor.go); goForSeen is set once it is known.
	goForLatch *ssa.BasicBlock
	goForSeen  bool
	// InitSnapshot: the package init's guard and the instruction after which
	// it calls rt_snap_enter (snapshot.go).
	snapGuard      *ssa.Global
	snapInput      bool // an input function: rt_snap_input_end before each return
	snapEnterAfter ssa.Instruction
	tm             *typeMapper
	b              *bytes.Buffer // current output
	body           bytes.Buffer
	pro            bytes.Buffer      // allocas, emitted at the top of the entry block
	refPtr         map[string]string // loaded by-reference parameter -> its pointer (floatref.go)
	cold           bytes.Buffer      // panic paths, emitted after all blocks

	vals    map[ssa.Value]string
	nval    int
	nblk    int
	ctx     string // closure context parameter, "" if none
	curPos  token.Pos
	lastPos token.Pos // last valid curPos (locations)
	blkName map[*ssa.BasicBlock]string

	frame            string // _deferframe address, "" if none
	noinlineCalls    bool   // mark calls no_inline (defer thunks)
	curBlock         *ssa.BasicBlock
	statSym          string                          // the function's symbol, for MARMOT_SSASTATS (ssastats.go)
	nilDone          map[ssa.Value][]*ssa.BasicBlock // blocks where a value was nil checked (nilCheckOf)
	fvValue          map[ssa.Value]bool              // free variables captured by value
	open             *openDefers                     // open-coded defers, nil if not used
	stackOK          map[ssa.Value]bool
	bigTemps         []string                          // copies made by tempFor (MARMOT_PASSCHECK=bigval)
	bigReads         []*ssa.UnOp                       // big-value loads read in place (bigread.go; MARMOT_PASSCHECK=bigval)
	inPlace          map[ssa.Value]bool                // big values that point into memory read in place, with their big elements and fields
	frameDefers      []*ssa.Defer                      // defers whose record is in this frame (MARMOT_PASSCHECK=escape)
	concatBufs       map[*ssa.BinOp]string             // sums built in a frame buffer (concatbuf.go)
	frameBufs        []ssa.Value                       // conversions and makes with a frame buffer (stackconv.go)
	roConvs          []*ssa.Convert                    // []byte(s) conversions that alias the string (readOnlyBytes)
	region           string                            // region clone: the rt_region parameter
	ctorSlotOf       map[*ssa.Call]string              // the frame slot of each slot call (ctorslotptr.go)
	slotZeros        map[ssa.Instruction][]*ssa.Call   // slots zeroed before an instruction (ctorslotptr.go)
	ctorSlot         string                            // slot clone (ctorslot.go): the slot parameter
	resSlots         []string                          // slot clone (resultslot.go): the slot parameter of each big result
	bigSlots         []string                          // the frame slots of big results (resultslot.go)
	loopBig          []ssa.Value                       // values with big copies or results in the frame, checked in loops (MARMOT_PASSCHECK=bigval)
	ctorSites        map[ssa.Value]bool                // slot clone: the instructions that build the object in the slot
	regionCalls      map[ssa.Instruction]*regionPlan   // calls that use a region clone
	regionFree       map[ssa.Instruction][]*regionPlan // free these regions after the instruction
	frameCalls       map[ssa.Instruction]bool          // calls that allocate into the frame region
	frameArg         map[ssa.Instruction]int           // frame region calls: the argument that points into the frame (MARMOT_PASSCHECK=escape)
	frameSlot        string                            // holds the frame region (nil until first use)         // heap Allocs and closures that live in the frame
	reuseAppend      map[ssa.Instruction]bool          // appends whose old array can be freed on growth
	appendStack      map[ssa.Instruction]string        // appends with a frame buffer (appendstack.go)
	stackNow         string                            // the frame buffer of the append being emitted
	reuseNow         bool
	appendElems      map[*ssa.Slice][]ssa.Value            // append(s, a, b): elements by varargs slice
	litCopy          map[*ssa.Alloc]string                 // constant literal objects: their image (litcopy.go)
	curInstr         ssa.Instruction                       // the instruction being emitted (tempFor)
	addr0            map[string]bool                       // values that are addresses in address space 0 (gcptr.go)
	slot0            map[string]bool                       // the stack slots among them
	slotCast         map[string]string                     // stack slot -> its cast to a GC pointer
	stack0           map[string]bool                       // stack slots and addresses computed from them (wb.go)
	fresh            map[string]bool                       // objects allocated since the last call in this block, and their parts (wb.go)
	allocd           map[string]bool                       // values that are an allocation result, for the whole function (wb.go)
	wbFlag           string                                // the marking flag loaded since the last call in this block (wb.go)
	cardBase         string                                // the card table, loaded in the entry block (wb.go)
	cardSkip         bool                                  // the value being stored points at no heap object (wb.go)
	noCard           string                                // with cards: the rooted type of the value being stored, tagged on its store (go.nocard)
	callTag          string                                // an attribute for the next directCall (go.copytype of a slicecopy)
	cardDone         map[string]bool                       // small objects whose card was marked since the last call (wb.go)
	cardRoot         string                                // the small object the store being emitted writes into, or "" (wb.go)
	mapLits          map[*ssa.MapUpdate]*mapLit            // constant map literals: the loop at their last update (maplit.go)
	mapLitChecks     []ssacheck.MapLit                     // the folded map literals, for the checker (maplit.go)
	appendMake       map[*ssa.MakeSlice]bool               // append(s, make([]T, n)...): no temporary
	appendMakeChecks []ssacheck.AppendMake                 // the fused appends of make, for the checker (memory.go)
	skipInstr        map[ssa.Instruction]bool              // instructions folded into others
	forceUnsafe      bool                                  // the access goes through a locally punned pointer
	curArgs          []ssa.Value                           // SSA arguments of a call being expanded as an intrinsic
	gpuKernel        *gpuKernel                            // the kernel func being emitted in a -gpu build (gpukernel.go)
	unroll           map[*ssa.BasicBlock]int               // //marmot:unroll counts of the back-edge blocks (unroll.go)
	volatile         map[ssa.Value]bool                    // stack slots that live across setjmp
	sunk             map[ssa.Instruction]bool              // loads moved after calls (evalorder.go)
	sinkBefore       map[ssa.Instruction][]ssa.Instruction // emit these sunk loads before the instruction
	sunkDone         map[ssa.Instruction]bool
	wrapOld          string                         // recoverWrapEnter result (recoverwrap.go)
	deferThunk       bool                           // emitting a defer thunk: a builtin call here is the deferred call itself
	recoverTok       string                         // wasm: 1 when the function was called directly by a deferred call, else 2 (wasmRecoverToken)
	wrapClaim        string                         // wasm: in a compiler wrapper, i1 true when the deferred call invoked it (wasmClaim)
	selfSym          string                         // a defer thunk's or open defer runner's own symbol (wasm recover token)
	shared           bool                           // emitted with linkonce_odr linkage (a shared function), and so are its helpers
	helperSeq        *int                           // helpers made so far for this function and its helpers (helperSym)
	nItabCache       int                            // itab cache sites made so far for this function (itabcache.go)
	constOperands    bool                           // the binary op being emitted has two constant operands
	fuseLookup       map[*ssa.Lookup]*ssa.MapUpdate // map read-modify-write pairs (mapfuse.go)
	fuseSlot         map[*ssa.MapUpdate]string
	mapFuseChecks    []ssacheck.MapFuse // the fused pairs, for the checker (mapfuse.go)
	fmDone           bool               // fmText is computed (fastmathAttr)
	fmText           string             // the fast-math attribute of float operations, or ""
}

// function emits fn. shared functions get linkonce_odr linkage.
func (m *moduleGen) function(fn *ssa.Function, shared bool) {
	sym := m.p.symbol(fn)
	if m.p.marmotDirs[fn] != nil && !m.checkMarmotDirectives(fn) {
		return
	}
	if m.p.wasmImportLines[fn] || m.p.wasmExports[fn] != (wasmExportDirective{}) {
		if !m.checkWasmDirectives(fn) {
			return
		}
		if we, ok := m.p.wasmExports[fn]; ok && m.p.opts.GOARCH == "wasm" && len(fn.Blocks) > 0 {
			defer m.wasmExportWrapper(fn, sym, we.name)
		}
	}
	if len(fn.Blocks) == 0 {
		// Body-less: an external symbol provided by another object (the C
		// runtime core, or assembly in the stock library), or on wasm a
		// //go:wasmimport, defined here as a wrapper of the import.
		if wi, ok := m.p.wasmImports[fn]; ok && m.p.opts.GOARCH == "wasm" {
			m.defined[sym] = true
			m.wasmImportWrapper(fn, sym, wi)
		}
		return
	}
	m.defined[sym] = true
	if m.p.pruneFacts {
		m.scanPruneFacts(fn)
	}
	f := &funcGen{
		m:         m,
		fn:        fn,
		tm:        m.tm,
		vals:      map[ssa.Value]string{},
		blkName:   map[*ssa.BasicBlock]string{},
		gpuKernel: m.p.gpuKernels[fn],
	}
	m.initBufs(f)
	defer func() {
		if r := recover(); r != nil {
			if m.recovered(r) {
				return
			}
			panic(fmt.Sprintf("%s: %v", fn, r))
		}
	}()
	f.gen(sym, shared)
}

// helperSym names the next helper (a defer thunk or an open defer runner) of
// the function f emits, and returns its linkage. The number counts the
// helpers of that one function in emission order, so every module that emits
// a shared function (a generic instance, a wrapper) names its helpers alike,
// and they share its linkonce_odr linkage: a copy of the function that the
// linker or the whole-program pass keeps refers to a name that every copy
// defines. A module-wide counter gave each copy its own internal helper
// names, which release builds could leave undefined
// (buffer.(*Unbounded[T]).Close[interface{}]$opendefer4 in grpc).
func (f *funcGen) helperSym(kind string) (sym, linkage string) {
	if f.helperSeq == nil {
		f.helperSeq = new(int)
	}
	*f.helperSeq++
	base := f.m.p.symbol(f.fn)
	if len(f.resSlots) > 0 || f.ctorSlot != "" {
		base = f.statSym // the slot clone has helpers of its own
	}
	sym = fmt.Sprintf("%s$%s%d", base, kind, *f.helperSeq)
	if f.shared {
		return sym, "linkonce_odr"
	}
	return sym, "internal"
}

func (f *funcGen) fail(pos token.Pos, format string, args ...any) {
	name := "compiler generated code"
	if f.fn != nil {
		name = f.fn.String()
		if !pos.IsValid() {
			pos = f.curPos
		}
		if !pos.IsValid() {
			pos = f.fn.Pos()
		}
	}
	panic(f.m.p.errorf(pos, "%s: "+format, append([]any{name}, args...)...))
}

func (f *funcGen) gen(sym string, shared bool) {
	f.statSym = sym
	f.shared = shared
	fn := f.fn
	f.unroll = f.m.p.unrollCounts(fn)
	params, ret := f.m.signature(fn)
	params = append(params, f.slotParams()...)
	var head strings.Builder
	head.WriteString("  llvm.func ")
	if shared {
		head.WriteString("linkonce_odr ")
	}
	head.WriteString(mlir.Symbol(sym))
	head.WriteString("(")
	argNames := make([]string, len(params))
	for i, t := range params {
		argNames[i] = fmt.Sprintf("%%a%d", i)
		if i > 0 {
			head.WriteString(", ")
		}
		fmt.Fprintf(&head, "%s: %s", argNames[i], t)
		if i < len(fn.Params) && !isCSymbol(sym) {
			head.WriteString(f.m.refParamAttrs(fn.Params[i].Type()))
		}
	}
	head.WriteString(")")
	if ret != "" {
		head.WriteString(" -> " + ret)
	}
	attrs := []string{"no_unwind"}
	if (callsRecover(fn) || f.m.p.isRecoverWrapper(fn)) && f.m.p.pragmas[fn]&pragmaNoinline == 0 {
		attrs = append(attrs, "no_inline")
	}
	if a := f.m.funcAttrs(fn, sym, false); a != "" {
		attrs = append(attrs, a)
	}
	if s := f.m.initSection(fn, sym); s != "" {
		attrs = append(attrs, "section = "+mlir.Quote(s))
	}
	head.WriteString(" attributes {" + strings.Join(attrs, ", ") + "} {\n")

	for i, p := range fn.Params {
		f.vals[p] = argNames[i]
	}
	if f.region != "" {
		f.region = argNames[len(argNames)-1]
	}
	if f.ctorSlot != "" {
		f.ctorSlot = argNames[len(argNames)-1]
	}
	copy(f.resSlots, argNames[len(argNames)-len(f.resSlots):])
	if len(fn.FreeVars) > 0 {
		f.ctx = argNames[len(argNames)-1]
	}
	for i, b := range fn.Blocks {
		f.blkName[b] = fmt.Sprintf("^bb%d", i)
	}
	// Free variables: load from the closure object, after the code pointer.
	if f.ctx != "" {
		byv := f.m.p.byValueFreeVars(fn)
		fvt := make([]types.Type, len(fn.FreeVars))
		fields := []string{mlir.Ptr}
		for i, fv := range fn.FreeVars {
			fvt[i] = fv.Type()
			if byv[i] {
				fvt[i] = fv.Type().(*types.Pointer).Elem()
				if f.fvValue == nil {
					f.fvValue = map[ssa.Value]bool{}
				}
				f.fvValue[fv] = true
			}
			fields = append(fields, f.tm.memType(fvt[i]))
		}
		st := mlir.Struct(fields...)
		goFor := f.m.p.isGoForBody(fn)
		for i, fv := range fn.FreeVars {
			p := f.gep(f.ctx, st, 0, i+1)
			f.vals[fv] = f.load(p, fvt[i])
			if goFor && !byv[i] && (goForInvariant(fv) || f.m.p.goForScalar(fn, i)) {
				// Loaded once, before the go for loop (gofor.go).
				f.vals[fv] = f.load(f.vals[fv], fv.Type().(*types.Pointer).Elem())
				if f.fvValue == nil {
					f.fvValue = map[ssa.Value]bool{}
				}
				f.fvValue[fv] = true
			}
		}
	}

	if !isCSymbol(sym) {
		f.loadRefParams(fn, argNames)
	}

	if f.m.p.opts.GOARCH == "wasm" && callsRecover(fn) {
		f.recoverTok = f.wasmRecoverToken(sym)
	} else if f.m.p.opts.GOARCH == "wasm" && forwardsToRecover(fn) {
		f.wrapClaim = f.wasmClaim(sym)
	}

	f.frameUsed = f.callResultSlots(fn)
	f.findAppendElems()
	f.findAppendMake()
	if f.m.p.passcheck.On("escape") && len(f.appendMakeChecks) > 0 {
		n, bad := ssacheck.AppendMakes(f.appendMakeChecks)
		f.m.vc.AppendMake.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famAppendMake, "escape", "a fused append of make", bad)
		}
	}
	f.stackOK = f.m.p.stackAllocs(fn)
	if f.safe(famStack) {
		f.stackOK = map[ssa.Value]bool{}
	}
	if f.m.p.passcheck.On("escape") {
		n, bad := ssacheck.Escape(fn, f.stackOK, f.m.p.verifyEnv())
		if n < 0 {
			f.m.vc.EscapeSkipped.Add(1)
		} else {
			f.m.vc.Escape.Add(int64(n))
		}
		if tr := f.m.p.fb.testReject; (tr == "*" || tr != "" && fn.String() == tr) && !f.safe(famStack) {
			bad = append(bad, "MARMOT_TEST_PASSCHECK_REJECT")
		}
		if len(bad) > 0 {
			f.reject(famStack, "escape", "a stack decision", bad)
		}
		n, bad = ssacheck.ByValueCaptures(fn, f.m.p.verifyEnv())
		f.m.vc.ByValue.Add(int64(n))
		if len(bad) > 0 {
			f.reject(0, "escape", "a capture by value", bad)
		}
	}
	if !f.safe(famRegion) {
		f.findRegionCalls()
	}
	if f.m.p.passcheck.On("escape") && len(f.regionCalls) > 0 {
		var plans []ssacheck.RegionPlan
		for in, pl := range f.regionCalls {
			if c, ok := in.(*ssa.Call); ok {
				plans = append(plans, ssacheck.RegionPlan{Call: c, Last: pl.last})
			}
		}
		n, bad := ssacheck.RegionCalls(fn, plans, f.m.p.verifyEnv())
		f.m.vc.Region.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famRegion, "escape", "a region call", bad)
		}
	}
	if !f.safe(famFrameRegion) {
		f.findFrameRegionCalls()
	}
	if f.m.p.passcheck.On("escape") && len(f.frameCalls) > 0 {
		var calls []ssacheck.FrameCall
		for in := range f.frameCalls {
			if c, ok := in.(*ssa.Call); ok {
				calls = append(calls, ssacheck.FrameCall{Call: c, Arg: f.frameArg[in]})
			}
		}
		n, bad := ssacheck.FrameRegionCalls(fn, calls, f.stackOK, f.m.p.verifyEnv())
		f.m.vc.Region.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famFrameRegion, "escape", "a frame region call", bad)
		}
	}
	f.findSlotZeros()
	f.findReusableAppends()
	f.findAppendStack()
	if od := openDefersFor(fn); od != nil && os.Getenv("MARMOT_NO_OPENDEFER") == "" && !f.safe(famOpenDefer) {
		f.open = od
		f.setupOpenDefers()
	} else if needsFrame(fn) {
		f.volatile = volatileAllocs(fn, f.stackOK)
		f.setupFrame()
	}
	if f.m.p.isRecoverWrapper(fn) {
		f.wrapOld = f.recoverWrapEnter()
	}
	if !f.evalOrderOn() {
		f.computeSinks() // the older load sinking while the scheduler is off
	}
	f.findConstLits()
	f.sinkAllocs()
	f.findMapFusions()
	if f.m.p.passcheck.On("escape") && len(f.mapFuseChecks) > 0 {
		n, bad := ssacheck.MapFuses(f.mapFuseChecks, optMapFuse)
		f.m.vc.MapFuse.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famMapFuse, "escape", "a fused map update", bad)
		}
	}
	f.findRounded()
	f.snapInitSetup()
	// Phis are block arguments; name them all first because branches
	// may pass them before their block is emitted.
	for _, b := range fn.Blocks {
		for _, instr := range b.Instrs {
			if phi, ok := instr.(*ssa.Phi); ok {
				f.vals[phi] = f.newVal()
			}
		}
	}
	// Emit in dominator tree preorder so every value is defined before it
	// is used in the text.
	order := fn.DomPreorder()
	seen := map[*ssa.BasicBlock]bool{}
	for _, b := range order {
		seen[b] = true
	}
	for _, b := range fn.Blocks {
		if !seen[b] {
			order = append(order, b) // unreachable from entry (recover block)
		}
	}
	var ranges [][2]token.Pos
	sched := f.evalOrderOn()
	if sched {
		ranges = f.statementRanges()
	}
	for i, b := range order {
		instrs := b.Instrs
		var exit ssa.Instruction
		if i := ssadefer.Exit(b); i >= 0 {
			exit = instrs[i]
		}
		if sched {
			instrs = f.schedule(b, ranges, exit)
		}
		if i > 0 || len(b.Preds) > 0 {
			f.blockHeader(b, i == 0)
		}
		if b == fn.Recover && f.frame != "" {
			f.rtcall("deferreturn", f.frame)
		}
		if i == 0 && f.m.p.opts.InitSnapshot {
			f.snapEntry()
		}
		for _, instr := range instrs {
			if f.m.static != nil && f.m.static.skip[instr] || f.skipInstr[instr] || f.sunk[instr] {
				continue
			}
			f.curBlock = b
			f.emitSunk(instr)
			f.curPos = instr.Pos()
			if instr == exit {
				// As gc's exit code: deferred calls run at a return are at
				// the function's closing brace (frames, tracebacks).
				if p := f.bodyEnd(); p.IsValid() {
					f.curPos = p
				}
				if _, explicit := instr.(*ssa.RunDefers); !explicit {
					f.rtcall("deferreturn", f.frame)
					f.curPos = instr.Pos()
				}
			}
			if f.m.p.opts.InitSnapshot {
				f.snapBefore(instr)
			}
			if ssaStatsOn {
				v0, b0 := f.nval, f.nblk
				f.instr(instr)
				f.noteSSA(ssaKind(instr), f.nval-v0, f.nblk-b0)
			} else {
				f.instr(instr)
			}
			if f.m.p.opts.InitSnapshot {
				f.snapAfter(instr)
			}
			for _, pl := range f.regionFree[instr] {
				f.emit("llvm.call @rt_region_free(%s) : (%s) -> ()", f.gcv(pl.r), tP)
			}
		}
	}
	if f.m.p.passcheck.On("escape") {
		n, bad := ssacheck.DeferRecords(fn, f.frameDefers)
		f.m.vc.Defer.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famDeferRec, "escape", "a defer record", bad)
		}
		if f.open != nil && f.open.noRec {
			n, bad = ssacheck.DeferElide(fn, f.open.defers)
			f.m.vc.DeferElide.Add(int64(n))
			if len(bad) > 0 {
				f.reject(famOpenDefer, "escape", "a frame without a defer record", bad)
			}
		}
		n, bad = ssacheck.FrameBuffers(fn, f.frameBufs, f.m.p.verifyEnv())
		f.m.vc.Buf.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famFrameBuf, "escape", "a frame buffer", bad)
		}
		n, bad = ssacheck.ReadOnlyBytes(fn, f.roConvs, f.m.p.verifyEnv())
		f.m.vc.ROConv.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famROConv, "escape", "a []byte(s) view of a string", bad)
		}
	}
	if f.m.p.passcheck.On("noptr") && wasmGOOS(f.m.p.opts.GOOS) && fn.Pkg != nil && runtimePkg(fn.Pkg.Pkg.Path()) {
		n, bad := ssacheck.AddrInts(fn)
		f.m.vc.Noptr.Add(int64(n))
		if len(bad) > 0 {
			f.reject(0, "noptr", "an address in a runtime integer", bad)
		}
	}
	if f.m.p.passcheck.On("bigval") {
		var params []string
		for i, p := range fn.Params {
			if f.tm.isBig(p.Type()) {
				params = append(params, argNames[i])
			}
		}
		text := f.pro.String() + f.body.String() + f.cold.String()
		n, bad := ssacheck.BigVal(sym, text, f.bigTemps, append(params, f.bigSlots...))
		f.m.vc.Bigval.Add(int64(n))
		if len(bad) > 0 {
			f.reject(0, "bigval", "a big value copy", bad)
		}
		if bad := ssacheck.LoopBig(f.loopBig, f.tm.isBig); len(bad) > 0 {
			f.reject(famLoopBig, "bigval", "a big value of a loop in the frame", bad)
		}
		n, bad = ssacheck.BigRead(fn, f.bigReads, f.tm.isBig)
		f.m.vc.BigRead.Add(int64(n))
		if len(bad) > 0 {
			f.reject(famBigRead, "bigval", "a big value read in place", bad)
		}
	}
	out := &f.m.defs
	if f.gpuKernel != nil {
		out.WriteString(f.gpuKernel.gpuTable(head.String()))
	} else {
		out.WriteString(head.String())
	}
	// Prologue (allocas) first; the body starts with the free variable
	// loads, then (when block 0 has predecessors, which the entry block of
	// an MLIR region cannot have) the branch to block 0's header.
	f.flushBufs(out)
	end := ""
	if !f.wrapperNoLocs() {
		end = f.m.loc(fn.Pos())
	}
	out.WriteString("  }" + end + "\n")
}

// blockHeader starts block b. For block 0 with predecessors the entry
// code branches to it first.
func (f *funcGen) blockHeader(b *ssa.BasicBlock, entry bool) {
	if entry {
		f.emit("llvm.br %s", f.blkName[b])
	}
	var args []string
	for _, instr := range b.Instrs {
		phi, ok := instr.(*ssa.Phi)
		if !ok {
			break
		}
		name := f.vals[phi]
		args = append(args, fmt.Sprintf("%s: %s", name, f.tm.valType(phi.Type())))
	}
	if len(args) > 0 {
		fmt.Fprintf(f.b, "  %s(%s):\n", f.blkName[b], strings.Join(args, ", "))
	} else {
		fmt.Fprintf(f.b, "  %s:\n", f.blkName[b])
	}
	f.fresh, f.wbFlag, f.cardDone = nil, "", nil
}

// ---- emission helpers ----

// mayCall reports whether an emitted op may call: an llvm.call, or a go dialect op, which the
// backend lowers to a runtime call (go.chan_recv blocks, go.new allocates) unless it is in
// goNoCall. The write barrier caches (fresh, wbFlag, cardDone) hold only until the next call:
// a call is where the GC phase may change (a goroutine parked in it lets a concurrent cycle
// start and clear the cards). goNoCall is an allow list, so a new op resets the caches.
func mayCall(format string) bool {
	if strings.HasPrefix(format, "llvm.call") || strings.HasPrefix(format, "llvm.invoke") {
		return true
	}
	op, ok := strings.CutPrefix(format, "go.")
	if !ok {
		return false
	}
	if i := strings.IndexAny(op, " %"); i >= 0 {
		op = op[:i]
	}
	return !goNoCall[op]
}

// goNoCall are the go dialect ops that never call: address and slice arithmetic, and the nil
// check, whose failure does not return.
var goNoCall = map[string]bool{"index": true, "slice": true, "nil_check": true}

func (f *funcGen) newVal() string {
	f.nval++
	return fmt.Sprintf("%%v%d", f.nval)
}

func (f *funcGen) newBlock() string {
	f.nblk++
	return fmt.Sprintf("^x%d", f.nblk)
}

func (f *funcGen) emit(format string, args ...any) {
	if optWB && mayCall(format) {
		f.fresh, f.wbFlag, f.cardDone = nil, "", nil
	}
	f.b.WriteString("    ")
	fmt.Fprintf(f.b, format, args...)
	f.b.WriteString(f.opLoc())
	f.b.WriteByte('\n')
}

// op emits "%v = text" and returns %v.
func (f *funcGen) op(format string, args ...any) string {
	if optWB && mayCall(format) {
		f.fresh, f.wbFlag, f.cardDone = nil, "", nil
	}
	v := f.newVal()
	f.b.WriteString("    ")
	f.b.WriteString(v)
	f.b.WriteString(" = ")
	fmt.Fprintf(f.b, format, args...)
	f.b.WriteString(f.opLoc())
	f.b.WriteByte('\n')
	return v
}

func (f *funcGen) constInt(v int64, t string) string {
	return f.op("llvm.mlir.constant(%s : %s) : %s", mlir.IntAttr(uint64(v), intBits(t)), t, t)
}

func (f *funcGen) zero(t string) string {
	return f.op("llvm.mlir.zero : %s", t)
}

func (f *funcGen) null() string { return f.zero(tP) }

func (f *funcGen) undef(t string) string { return f.op("llvm.mlir.undef : %s", t) }

func (f *funcGen) addressOf(sym string) string {
	return f.markAddr(f.op("llvm.mlir.addressof %s : !llvm.ptr", mlir.Symbol(sym)))
}

// gep computes &base.(st)[0].idx... with constant indices.
func (f *funcGen) gep(base, st string, idx ...int) string {
	var s []string
	for _, i := range idx {
		s = append(s, fmt.Sprint(i))
	}
	return f.derived(base, f.op("llvm.getelementptr inbounds %s[%s] : (%s) -> %s, %s", base, strings.Join(s, ", "), f.pty(base), f.pty(base), f.tm.typeRef(st)))
}

// gepDyn computes base + i*sizeof(elem) for a dynamic i64 index.
func (f *funcGen) gepDyn(base, elem, i string) string {
	return f.derived(base, f.op("llvm.getelementptr inbounds %s[%s] : (%s, i64) -> %s, %s", base, i, f.pty(base), f.pty(base), f.tm.typeRef(elem)))
}

// gepByte computes base + off bytes.
func (f *funcGen) gepByte(base string, off int64) string {
	if off == 0 {
		return base
	}
	return f.derived(base, f.op("llvm.getelementptr inbounds %s[%d] : (%s) -> %s, i8", base, off, f.pty(base), f.pty(base)))
}

// load reads a Go value of type t from p and returns it in register form.
func (f *funcGen) load(p string, t types.Type, volatile ...bool) string {
	if f.tm.isBig(t) {
		tmp := f.tempFor(t)
		n := f.m.p.opts.Sizes.Sizeof(t)
		f.memmove(tmp, p, n, t)
		if f.m.cards() {
			// tmp may be a new heap object (a loop, a full frame): allocated
			// during a mark, it is not scanned again unless its cards are
			// dirty. verify/check -cards rejects the copy without them
			// (run/gc/map_grow_free).
			f.wbCopy(tmp, p, t, n)
		}
		return tmp
	}
	mt := f.tm.memType(t)
	vol := ""
	if len(volatile) > 0 && volatile[0] {
		vol = "volatile "
	}
	v := f.op("llvm.load %s%s {alignment = %d : i64%s} : %s -> %s", vol, p, f.m.p.opts.Sizes.Alignof(t), f.unsafeAttr(t), f.pty(p), mt)
	if isBool(t) {
		return f.op("llvm.trunc %s : i8 to i1", v)
	}
	return v
}

// store writes the register value v of type t to p.
func (f *funcGen) store(v, p string, t types.Type, volatile ...bool) {
	if f.tm.isBig(t) {
		f.wbCopy(p, v, t, f.m.p.opts.Sizes.Sizeof(t))
		f.memmove(p, v, f.m.p.opts.Sizes.Sizeof(t), t)
		return
	}
	f.wbStore(v, p, t)
	mt := f.tm.memType(t)
	if isBool(t) {
		v = f.op("llvm.zext %s : i1 to i8", v)
	}
	vol := ""
	if len(volatile) > 0 && volatile[0] {
		vol = "volatile "
	}
	if mt == tP {
		v = f.gcv(v)
	}
	attr := f.unsafeAttr(t)
	if f.noCard != "" {
		attr += fmt.Sprintf(", go.nocard = %q", f.noCard)
	}
	f.emit("llvm.store %s%s, %s {alignment = %d : i64%s} : %s, %s", vol, v, p, f.m.p.opts.Sizes.Alignof(t), attr, mt, f.pty(p))
}

// extract reads field i of an aggregate register value of LLVM type at,
// returning register form for Go type ft.
func (f *funcGen) extract(agg, at string, i int, ft types.Type) string {
	v := f.op("llvm.extractvalue %s[%d] : %s", agg, i, at)
	if ft != nil && isBool(ft) {
		return f.op("llvm.trunc %s : i8 to i1", v)
	}
	return v
}

func (f *funcGen) extractRaw(agg, at string, i int) string {
	return f.op("llvm.extractvalue %s[%d] : %s", agg, i, at)
}

// build makes an aggregate of LLVM type at from register values.
func (f *funcGen) build(at string, vs ...string) string {
	agg := f.undef(at)
	for i, v := range vs {
		agg = f.op("llvm.insertvalue %s, %s[%d] : %s", f.gcv(v), agg, i, at)
	}
	return agg
}

func (f *funcGen) makeString(ptr, n string) string { return f.build(tString, ptr, n) }

// alloca reserves stack space for a value of LLVM type t in the entry block.
func (f *funcGen) alloca(t string, align, size int64) string {
	f.frameUsed += frameSlot(size)
	v := f.newVal()
	one := f.newVal()
	fmt.Fprintf(&f.pro, "    %s = llvm.mlir.constant(1 : i64) : i64\n", one)
	fmt.Fprintf(&f.pro, "    %s = llvm.alloca %s x %s {alignment = %d : i64} : (i64) -> !llvm.ptr\n", v, one, t, align)
	if trackAddr {
		f.markAddr(v)
		if f.slot0 == nil {
			f.slot0, f.stack0 = map[string]bool{}, map[string]bool{}
		}
		f.slot0[v] = true
		f.stack0[v] = true
	}
	return v
}

// spill stores v of Go type t in a fresh stack slot and returns its address.
// The slot must only be read. Big values already live in memory.
func (f *funcGen) spill(v string, t types.Type) string {
	if f.tm.isBig(t) {
		return v
	}
	var p string
	if f.frameFull(f.m.p.opts.Sizes.Sizeof(t)) != "" {
		p = f.newObject(t)
	} else {
		p = f.alloca(f.tm.memType(t), f.m.p.opts.Sizes.Alignof(t), f.m.p.opts.Sizes.Sizeof(t))
	}
	f.store(v, p, t)
	return p
}

// branchCold emits a conditional branch: if cond is true, run the cold code
// written by fn (which must end in a terminator), else continue.
func (f *funcGen) branchCold(cond string, fn func()) {
	cold, cont := f.newBlock(), f.newBlock()
	f.emit("llvm.cond_br %s weights([1, 2000]), %s, %s", cond, cold, cont)
	saved := f.b
	f.b = &f.cold
	fmt.Fprintf(f.b, "  %s:\n", cold)
	fn()
	f.b = saved
	fmt.Fprintf(f.b, "  %s:\n", cont)
}

// ---- values ----

func (f *funcGen) value(v ssa.Value) string {
	if s, ok := f.vals[v]; ok {
		return s
	}
	switch v := v.(type) {
	case *ssa.Const:
		return f.constant(v.Value, v.Type())
	case *ssa.Global:
		if f.m.p.opts.Sizes.Sizeof(v.Type().(*types.Pointer).Elem()) == 0 {
			return f.addressOf(f.m.zeroBase()) // all zero sized variables share an address
		}
		return f.addressOf(f.m.globalRef(v))
	case *ssa.Function:
		return f.funcValue(v)
	case *ssa.Builtin:
		f.fail(v.Pos(), "builtin %s used as a value", v.Name())
	}
	f.fail(v.Pos(), "internal error: value %s (%T) used before definition", v.Name(), v)
	return ""
}

// constant materializes a Go constant of type t. c may be nil (zero value).
func (f *funcGen) constant(c constant.Value, t types.Type) string {
	vt := f.tm.valType(t)
	if c == nil {
		return f.zeroOf(t)
	}
	switch u := t.Underlying().(type) {
	case *types.Basic:
		switch {
		case u.Info()&types.IsBoolean != 0:
			return f.op("llvm.mlir.constant(%v) : i1", constant.BoolVal(c))
		case u.Info()&types.IsInteger != 0:
			var bits uint64
			c = constant.ToInt(c) // an integer value may arrive as a Float constant (1e2)
			if c.Kind() != constant.Int {
				f.fail(token.NoPos, "integer constant %v is not an integer", c)
			}
			if i, ok := constant.Int64Val(c); ok {
				bits = uint64(i)
			} else if ui, ok := constant.Uint64Val(c); ok {
				bits = ui
			} else {
				f.fail(token.NoPos, "integer constant %v overflows", c)
			}
			return f.op("llvm.mlir.constant(%s : %s) : %s", mlir.IntAttr(bits, intBits(vt)), vt, vt)
		case u.Info()&types.IsFloat != 0:
			fv, _ := constant.Float64Val(constant.ToFloat(c))
			return f.op("llvm.mlir.constant(%s : %s) : %s", mlir.FloatAttr(fv, vt), vt, vt)
		case u.Info()&types.IsComplex != 0:
			et := mlir.F64
			if u.Kind() == types.Complex64 {
				et = mlir.F32
			}
			re, _ := constant.Float64Val(constant.ToFloat(constant.Real(c)))
			im, _ := constant.Float64Val(constant.ToFloat(constant.Imag(c)))
			r := f.op("llvm.mlir.constant(%s : %s) : %s", mlir.FloatAttr(re, et), et, et)
			i := f.op("llvm.mlir.constant(%s : %s) : %s", mlir.FloatAttr(im, et), et, et)
			return f.build(vt, r, i)
		case u.Info()&types.IsString != 0:
			s := constant.StringVal(c)
			if s == "" {
				return f.zero(tString)
			}
			p := f.addressOf(f.m.stringData(s))
			return f.makeString(p, f.constInt(int64(len(s)), mlir.I64))
		case u.Kind() == types.UnsafePointer:
			// uintptr constant converted to unsafe.Pointer.
			i, _ := constant.Uint64Val(constant.ToInt(c))
			n := f.constInt(int64(i), mlir.I64)
			return f.op("llvm.inttoptr %s : i64 to %s", n, tP)
		}
	}
	f.fail(token.NoPos, "internal error: no lowering for constant %v of type %v", c, t)
	return ""
}

// funcValue returns a func value (pointer to a closure object) for a
// function used as a value: a constant closure with no free variables whose
// code is a wrapper taking the hidden closure parameter.
func (f *funcGen) funcValue(fn *ssa.Function) string {
	sym := f.m.funcValueSym(fn)
	return f.addressOf(sym)
}

// ---- instructions ----

func (f *funcGen) instr(instr ssa.Instruction) {
	prev := f.curInstr
	f.curInstr = instr
	defer func() { f.curInstr = prev }()
	f.zeroSlots(instr)
	switch v := instr.(type) {
	case *ssa.DebugRef:
	case *ssa.Phi:
		// Block argument, bound in blockHeader.
	case *ssa.Jump:
		f.emit("llvm.br %s%s", f.succ(v.Block(), 0), f.loopAttr(v.Block()))
	case *ssa.If:
		c := f.value(v.Cond)
		f.emit("llvm.cond_br %s, %s, %s%s", c, f.succ(v.Block(), 0), f.succ(v.Block(), 1), f.loopAttr(v.Block()))
	case *ssa.Return:
		f.ret(v)
	case *ssa.Panic:
		x := f.value(v.X)
		if f.goOps() {
			f.emit("go.panic %s", x)
			break
		}
		f.rtcall("gopanic", x)
		f.emit("llvm.unreachable")
	case *ssa.Alloc:
		f.alloc(v)
	case *ssa.BinOp:
		if f.stackConcat(v) {
			break
		}
		// gc folds constant complex products at compile time, unfused.
		_, cx := v.X.(*ssa.Const)
		_, cy := v.Y.(*ssa.Const)
		f.constOperands = cx && cy
		f.vals[v] = f.binop(v.Op, v.X, v.Y, v.X.Type(), v)
		f.constOperands = false
	case *ssa.UnOp:
		f.vals[v] = f.unop(v)
	case *ssa.Call:
		if f.stackOK[v] {
			if c := f.m.p.ctorCall(v); c != nil {
				f.vals[v] = f.inlineCtor(v, c)
				break
			}
		}
		r := f.call(v.Common(), v)
		if r != "" {
			f.vals[v] = r
		}
	case *ssa.Store:
		if f.m.p.opts.Race && f.fn != nil && raceSelfStore(v) {
			break
		}
		addr := f.value(v.Addr)
		if needsNilCheck(v.Addr) {
			f.nilCheckOf(v.Addr, addr)
		}
		f.forceUnsafe = f.m.p.localPun[v.Addr]
		f.cardSkip = f.m.cards() && (staticValue(v.Val) || rootedType(v.Val.Type()))
		if f.m.cards() && rootedType(v.Val.Type()) {
			f.noCard = v.Val.Type().String() // checked by verify/check -cards
		}
		if f.m.cards() {
			if r := f.smallRoot(v.Addr); r != nil {
				f.cardRoot = f.value(r)
			}
		}
		f.store(f.value(v.Val), addr, v.Val.Type(), f.volatile[v.Addr])
		f.forceUnsafe, f.cardSkip, f.cardRoot, f.noCard = false, false, "", ""
	case *ssa.Extract:
		tt := f.tm.valType(v.Tuple.Type())
		f.vals[v] = f.extractRaw(f.value(v.Tuple), tt, v.Index)
	case *ssa.FieldAddr:
		f.fieldAddr(v)
	case *ssa.Field:
		st := v.X.Type().Underlying().(*types.Struct)
		ft := st.Field(v.Field).Type()
		if f.tm.isBig(v.X.Type()) {
			p := f.gep(f.value(v.X), f.tm.memType(v.X.Type()), 0, v.Field)
			if f.inPlace[v.X] && f.tm.isBig(ft) {
				f.markInPlace(v) // a part of memory read in place (bigread.go)
				f.vals[v] = p
			} else {
				f.vals[v] = f.load(p, ft)
			}
		} else {
			f.vals[v] = f.extract(f.value(v.X), f.tm.memType(v.X.Type()), v.Field, ft)
		}
	case *ssa.IndexAddr:
		f.indexAddr(v)
	case *ssa.Index:
		f.index(v)
	case *ssa.Slice:
		f.slice(v)
	case *ssa.Convert:
		if bs, ok := v.Type().Underlying().(*types.Slice); ok && isString(v.X.Type()) && !isRuneElem(bs.Elem()) && !f.safe(famROConv) && f.m.p.readOnlyBytes(v) {
			x := f.value(v.X)
			n := f.extractRaw(x, tString, 1)
			f.vals[v] = f.build(tSlice, f.extractRaw(x, tString, 0), n, n) // no copy
			f.roConvs = append(f.roConvs, v)
			break
		}
		if bs, ok := v.X.Type().Underlying().(*types.Slice); ok && isString(v.Type()) && !isRuneElem(bs.Elem()) && tempString(v) {
			x := f.value(v.X)
			f.vals[v] = f.makeString(f.extractRaw(x, tSlice, 0), f.extractRaw(x, tSlice, 1)) // no copy
			break
		}
		ok, why := f.stackConvert(v)
		if ok {
			f.reportAlloc(v, "convert", convType(v), "stack")
			break
		}
		if isString(v.X.Type()) != isString(v.Type()) && (isString(v.X.Type()) || isString(v.Type())) {
			f.reportAllocWhy(v, "convert", convType(v), "heap", why)
		}
		f.vals[v] = f.convert(f.value(v.X), v.X.Type(), v.Type())
	case *ssa.ChangeType:
		f.vals[v] = f.value(v.X)
	case *ssa.MakeClosure:
		f.makeClosure(v)
	case *ssa.SliceToArrayPointer:
		f.sliceToArrayPointer(v)
	case *ssa.MakeSlice:
		f.makeSlice(v)
	case *ssa.MakeInterface:
		f.makeInterface(v)
	case *ssa.TypeAssert:
		f.typeAssert(v)
	case *ssa.ChangeInterface:
		f.changeInterface(v)
	case *ssa.Defer:
		if f.open != nil {
			f.openDefer(v)
		} else {
			f.deferStmt(v)
		}
	case *ssa.RunDefers:
		if f.open != nil {
			f.openRunDefers()
		} else {
			f.rtcall("deferreturn", f.frame)
		}
	case *ssa.Go:
		f.goStmt(v)
	case *ssa.MakeChan:
		f.reportAlloc(v, "make-chan", nil, "heap")
		et := v.Type().Underlying().(*types.Chan).Elem()
		size := f.toInt64(f.value(v.Size), v.Size.Type())
		if f.goOps() {
			f.vals[v] = f.op("go.make_chan %s, %s", mlir.Symbol(f.m.typeDescSym(et)), size)
		} else {
			f.vals[v] = f.rtcall("makechan", f.typeDesc(et), size)
		}
	case *ssa.Send:
		f.send(v)
	case *ssa.Select:
		f.selectStmt(v)
	case *ssa.MakeMap:
		f.makeMap(v)
	case *ssa.Lookup:
		f.lookup(v)
	case *ssa.MapUpdate:
		f.mapUpdate(v)
	case *ssa.Range:
		f.rangeStmt(v)
	case *ssa.Next:
		f.next(v)
	default:
		f.fail(instr.Pos(), "internal error: no lowering for instruction %T: %v", instr, instr)
	}
}

// succ returns the branch target text for successor i of b, with the
// block arguments for the successor's phis.
func (f *funcGen) succ(b *ssa.BasicBlock, i int) string {
	s := b.Succs[i]
	predIdx := -1
	for j, p := range s.Preds {
		if p == b {
			predIdx = j
			break
		}
	}
	var args, types []string
	for _, instr := range s.Instrs {
		phi, ok := instr.(*ssa.Phi)
		if !ok {
			break
		}
		args = append(args, f.gcv(f.value(phi.Edges[predIdx])))
		types = append(types, f.tm.valType(phi.Type()))
	}
	if len(args) == 0 {
		return f.blkName[s]
	}
	return fmt.Sprintf("%s(%s : %s)", f.blkName[s], strings.Join(args, ", "), strings.Join(types, ", "))
}

func (f *funcGen) ret(r *ssa.Return) {
	f.freeFrameRegion()
	if f.wrapOld != "" {
		f.rtcall("recoverWrapExit", f.wrapOld)
	}
	switch len(r.Results) {
	case 0:
		f.emit("llvm.return")
	case 1:
		v := f.returnBig(f.value(r.Results[0]), 0)
		f.emit("llvm.return %s : %s", f.gcv(v), f.tm.valType(r.Results[0].Type()))
	default:
		rt := f.tm.valType(f.fn.Signature.Results())
		vs := make([]string, len(r.Results))
		for i, x := range r.Results {
			vs[i] = f.returnBig(f.value(x), i)
		}
		agg := f.build(rt, vs...)
		f.emit("llvm.return %s : %s", agg, rt)
	}
}

func needsNilCheck(addr ssa.Value) bool {
	switch addr.(type) {
	case *ssa.Alloc, *ssa.FieldAddr, *ssa.IndexAddr, *ssa.Global:
		return false
	}
	return true
}

// nilCheckOf is nilCheck of SSA value v (emitted as p), skipped when an
// earlier check of v dominates this point: the code here runs only if v
// was not nil there (a nil v panicked, and a recovered panic does not
// resume in this function). MARMOT_NILDOM=1 for now (the default once
// measured).
func (f *funcGen) nilCheckOf(v ssa.Value, p string) {
	if nonNilConversion(v) {
		return
	}
	cur := f.curBlock
	if nilDomOn && cur != nil {
		for _, b := range f.nilDone[v] {
			if b == cur || b.Dominates(cur) {
				return
			}
		}
	}
	f.nilCheck(p)
	if nilDomOn && cur != nil {
		if f.nilDone == nil {
			f.nilDone = map[ssa.Value][]*ssa.BasicBlock{}
		}
		f.nilDone[v] = append(f.nilDone[v], cur)
	}
}

var nilDomOn = os.Getenv("MARMOT_NILDOM") == "1"

func (f *funcGen) nilCheck(p string) {
	if f.goOps() {
		// go.nil_check takes an address space 0 pointer; with GC pointers
		// (MARMOT_GCPTR=1) the value is cast for the test only.
		if f.pty(p) == mlir.GCPtr {
			p = f.op("llvm.addrspacecast %s : !llvm.ptr<1> to !llvm.ptr", p)
		}
		f.emit("go.nil_check %s", p)
		return
	}
	n := f.null()
	c := f.op("llvm.icmp \"eq\" %s, %s : %s", f.gcv(p), n, tP)
	f.branchCold(c, func() {
		f.rtcall("panicnil")
		f.emit("llvm.unreachable")
	})
}

// maxAllocSize is the runtime maxAlloc for goarch (lib/src/runtime/maxalloc*.go):
// 1<<32 on wasm, whose linear memory holds at most 4 GiB, 1<<47 elsewhere.
func maxAllocSize(goarch string) int64 {
	if goarch == "wasm" {
		return 1 << 32
	}
	return 1 << 47
}

func (f *funcGen) alloc(v *ssa.Alloc) {
	f.allocObj(v)
	if sym, ok := f.litCopy[v]; ok {
		et := v.Type().(*types.Pointer).Elem()
		f.memmove(f.vals[v], f.addressOf(sym), f.m.p.opts.Sizes.Sizeof(et), et)
	}
}

// allocObj allocates the (zeroed) object of v.
func (f *funcGen) allocObj(v *ssa.Alloc) {
	et := v.Type().(*types.Pointer).Elem()
	if v.Comment == "makeslice" && f.m.p.opts.Sizes.Sizeof(et) > maxAllocSize(f.m.p.opts.GOARCH) {
		// make([]T, n) with a constant n that x/tools turned into an array
		// too large to allocate: gc panics (recoverable) in makeslice.
		f.rtcall("panicmakeslicelen")
		f.vals[v] = f.null()
		return
	}
	if f.ctorSlot != "" && f.ctorSites[v] {
		// The caller's slot (ctorslot.go), zeroed here too: a collection
		// between the caller's zeroing and this point sees no stale words.
		f.reportAlloc(v, allocKind(v), et, "slot")
		f.zeroObjAt(f.ctorSlot, et)
		f.vals[v] = f.ctorSlot
		return
	}
	if sym, ok := f.m.static.runtimeObj(v); ok {
		if v.Heap {
			f.reportAlloc(v, allocKind(v), et, "static")
		}
		f.vals[v] = f.addressOf(sym)
		return
	}
	if v.Heap && !f.stackOK[v] && f.region != "" {
		f.reportAlloc(v, allocKind(v), et, "region")
		size := f.m.p.opts.Sizes.Sizeof(et)
		if size == 0 {
			f.vals[v] = f.addressOf(f.m.zeroBase())
			return
		}
		f.vals[v] = f.op("llvm.call @rt_region_alloc(%s, %s) : (%s, i64) -> %s", f.gcv(f.region), f.constInt(size, mlir.I64), tP, tP)
		return
	}
	if v.Heap && !f.stackOK[v] {
		f.reportAlloc(v, allocKind(v), et, "heap")
		f.vals[v] = f.newObject(et)
		return
	}
	mt := f.tm.memType(et)
	if f.m.p.opts.Sizes.Sizeof(et) > f.m.p.maxStackVar() {
		f.reportAlloc(v, allocKind(v), et, "heap")
		f.vals[v] = f.newObject(et)
		return
	}
	if why := f.frameFull(f.m.p.opts.Sizes.Sizeof(et)); why != "" {
		f.reportAllocWhy(v, allocKind(v), et, "heap", why)
		f.vals[v] = f.newObject(et)
		return
	}
	if v.Heap {
		f.reportAlloc(v, allocKind(v), et, "stack")
	}
	p := f.alloca(mt, f.m.p.opts.Sizes.Alignof(et), f.m.p.opts.Sizes.Sizeof(et))
	if f.tm.isBig(et) && !f.volatile[v] {
		f.memset(p, f.m.p.opts.Sizes.Sizeof(et))
		f.vals[v] = p
		return
	}
	z := f.zero(mt)
	vol := ""
	if f.volatile[v] {
		vol = "volatile "
	}
	f.emit("llvm.store %s%s, %s {alignment = %d : i64} : %s, %s", vol, z, p, f.m.p.opts.Sizes.Alignof(et), mt, f.pty(p))
	f.vals[v] = p
}

// newObject allocates a zeroed heap object of type t.
func (f *funcGen) newObject(t types.Type) string {
	if f.goOps() {
		return f.op("go.new %s, %s", mlir.Symbol(f.m.typeDescSym(t)), f.tm.memType(t))
	}
	v := f.rtcall("newobject", f.typeDesc(t))
	f.markFresh(v)
	return v
}

// unsafeAttr returns ", go.unsafe" for accesses of punned types.
func (f *funcGen) unsafeAttr(t types.Type) string {
	if f.forceUnsafe || f.m.p.isPunned(t) {
		return ", go.unsafe"
	}
	return ""
}

// envPointer reports whether v is a free variable of an anonymous function:
// the address of a captured variable, never nil.
func (f *funcGen) envPointer(v ssa.Value) bool {
	fv, ok := v.(*ssa.FreeVar)
	return ok && f.fn != nil && f.fn.Synthetic == "" && f.fn.Parent() != nil && fv.Parent() == f.fn
}

// goOps reports whether to emit go dialect ops.
// goOps: a kernel func of a -gpu build takes the llvm sequences, whose
// panics carry the markers of the GPU version (gpukernel.go).
func (f *funcGen) goOps() bool { return f.m.p.opts.GoDialect && f.gpuKernel == nil }

func (f *funcGen) fieldAddr(v *ssa.FieldAddr) {
	x := f.value(v.X)
	// An allocation, a global or the address of a field or element (whose
	// base was checked) is never nil.
	if needsNilCheck(v.X) && !f.envPointer(v.X) {
		f.nilCheckOf(v.X, x)
	}
	st := v.X.Type().Underlying().(*types.Pointer).Elem()
	f.vals[v] = f.gep(x, f.tm.memType(st), 0, v.Field)
}

func (f *funcGen) unop(v *ssa.UnOp) string {
	x := f.value(v.X)
	t := v.X.Type()
	vt := f.tm.valType(t)
	switch v.Op {
	case token.NOT:
		one := f.op("llvm.mlir.constant(true) : i1")
		return f.op("llvm.xor %s, %s : i1", x, one)
	case token.SUB:
		switch {
		case isInteger(t):
			z := f.constInt(0, vt)
			return f.op("llvm.sub %s, %s : %s", z, x, vt)
		case isFloat(t):
			return f.op("llvm.fneg %s : %s", x, vt)
		case isComplex(t):
			et := complexElem(vt)
			re := f.op("llvm.fneg %s : %s", f.extractRaw(x, vt, 0), et)
			im := f.op("llvm.fneg %s : %s", f.extractRaw(x, vt, 1), et)
			return f.build(vt, re, im)
		}
	case token.XOR:
		m1 := f.constInt(-1, vt)
		return f.op("llvm.xor %s, %s : %s", x, m1, vt)
	case token.MUL:
		if f.fvValue[v.X] {
			return x // captured by value
		}
		if needsNilCheck(v.X) && !f.envPointer(v.X) {
			f.nilCheckOf(v.X, x)
		}
		if f.tm.isBig(v.Type()) && !f.safe(famBigRead) && f.readInPlace(v) {
			// Nothing writes *v.X while the value is live (bigread.go).
			if f.m.p.passcheck.On("bigval") {
				f.bigReads = append(f.bigReads, v)
			}
			f.markInPlace(v)
			return x
		}
		f.forceUnsafe = f.m.p.localPun[v.X]
		r := f.load(x, v.Type(), f.volatile[v.X])
		f.forceUnsafe = false
		return r
	case token.ARROW:
		return f.recv(v)
	}
	f.fail(v.Pos(), "internal error: no lowering for unary op %s on %v", v.Op, t)
	return ""
}

func complexElem(vt string) string {
	if strings.Contains(vt, "f32") {
		return mlir.F32
	}
	return mlir.F64
}

// rtcall calls runtime.name with register values and returns the result
// ("" for no result).
func (f *funcGen) rtcall(name string, args ...string) string {
	if f.gpuKernel != nil && (strings.HasPrefix(name, "panic") || name == "gopanic") {
		f.gpuCheck()
	}
	fn := f.m.p.runtimeFunc(name)
	if fn == nil {
		f.fail(token.NoPos, "runtime function %s is missing from lib/src/runtime", name)
	}
	skip := f.m.p.opts.Race && raceMapCall[name] && raceRuntimeFunc(f.fn)
	if skip {
		f.rtcall("raceSkip", f.constInt(1, mlir.I32))
	}
	r := f.directCall(fn, args)
	if skip {
		f.rtcall("raceSkip", f.constInt(-1, mlir.I32))
	}
	if optWB && allocResult[name] {
		// Its result was allocated during the call: like newobject's, a
		// store of it needs no card (wb.go).
		f.markFresh(r)
	}
	return r
}

// allocResult names the runtime calls whose result (pointer, string or
// slice) points at memory the call allocated.
var allocResult = map[string]bool{
	"newobject": true, "makeslice": true, "makemap": true, "makemap_small": true, "makechan": true,
	"growslice": true, "convT16": true, "convT32": true, "convT64": true, "convTstring": true, "convTslice": true,
	"concatstring2": true, "concatstring3": true, "concatstring4": true, "concatstring5": true, "concatstrings": true,
	"slicebytetostring": true, "slicerunetostring": true, "intstring": true, "stringtoslicebyte": true, "stringtoslicerune": true,
}

// directCall calls fn with the given register arguments.
func (f *funcGen) directCall(fn *ssa.Function, args []string) string {
	sym := f.m.funcRef(fn)
	params, ret := f.m.signature(fn)
	if len(params) != len(args) {
		f.fail(token.NoPos, "internal error: call to %s with %d args, want %d", sym, len(args), len(params))
	}
	if !isCSymbol(sym) {
		args = f.refArgs(sigParamTypes(fn.Signature), slices.Clone(args), 0)
	}
	sig := fmt.Sprintf("(%s) -> %s", strings.Join(params, ", "), retOrVoid(ret))
	args = f.gcArgs(args)
	f.fresh = nil
	var as []string
	if f.noinlineCalls {
		as = append(as, "no_inline")
	}
	if f.callTag != "" {
		as = append(as, f.callTag)
	}
	attr := attrDict(strings.Join(as, ", "))
	if ret == "" {
		f.emit("llvm.call %s(%s)%s : %s", mlir.Symbol(sym), strings.Join(args, ", "), attr, sig)
		return ""
	}
	return f.op("llvm.call %s(%s)%s : %s", mlir.Symbol(sym), strings.Join(args, ", "), attr, sig)
}

func retOrVoid(r string) string {
	if r == "" {
		return "()"
	}
	return r
}

// bodyEnd is the position of the closing brace of f's body (gc's
// Endlineno), or NoPos for a function without syntax.
func (f *funcGen) bodyEnd() token.Pos {
	switch s := f.fn.Syntax().(type) {
	case *ast.FuncDecl:
		if s.Body != nil {
			return s.Body.Rbrace
		}
	case *ast.FuncLit:
		return s.Body.Rbrace
	}
	return token.NoPos
}
