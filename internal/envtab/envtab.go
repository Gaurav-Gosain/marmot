// Package envtab lists every MARMOT_* and TIER0_* environment variable that
// marmot's product code reads, with its kind, its default and its area. A
// switch has a date by which it is flipped to the default or deleted, or the
// reason it has no date yet. TestTable fails when the code reads a name that
// the table does not list, when the table lists a name that nothing reads,
// and when a switch is past its date.
package envtab

// Kind is what a variable does.
type Kind int

const (
	// Switch selects between code paths: an experiment, an opt-in or
	// opt-out optimization, or an old path that is kept.
	Switch Kind = iota
	// Config is a user setting or a value that marmot passes to a child
	// process.
	Config
	// Debug turns on dumps, statistics, logs, remarks, checks that only
	// report, or a test hook.
	Debug
	// Limit sets a size, a count, a time limit, a thread count or a memory
	// limit.
	Limit
	// Path names a file, a directory or a tool.
	Path
)

// Var is one environment variable.
type Var struct {
	Name    string
	Kind    Kind
	Default string // the value or the behavior when the variable is not set
	Area    string // the part of marmot that reads it, which owns it
	// Due is the date (YYYY-MM-DD) by which a switch is flipped to the
	// default or deleted. Hold is the reason a switch has no date yet. A
	// switch has one of the two.
	Due, Hold string
	Note      string
}

// Table is every variable, switches first.
var Table = []Var{
	{Name: "MARMOT_ALLOCSINK", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "allocation sinking"},
	{Name: "MARMOT_APPENDSTACK", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-01-31", Note: "=1 gives append sites a stack buffer; flip needs a verify checker root for append frame buffers and a release perfcmp"},
	{Name: "MARMOT_BYVALUE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "closures capture settled variables by value (checked: verify/ssacheck byvalue)"},
	// Compare initializers with linkname and finalizers in the floor tests.
	{Name: "MARMOT_DEADINIT", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "drops initializers of package variables nothing reads; =0 turns it off"},
	{Name: "MARMOT_ESC_CAPTURE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "a value stored into a variable that closures capture escapes only if a load of it or a capturing closure does"},
	{Name: "MARMOT_ESC_FIXPOINT", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "escape summaries take the least fixed point over recursion"},
	{Name: "MARMOT_ESC_NOESCAPEARGS", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "a value stored into a frame variable whose address goes only to body-less //go:noescape functions escapes only if a load from it does; MARMOT_GOASM=1 turns it on"},
	{Name: "MARMOT_ESC_LOCALSTORE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "a value stored into a frame variable escapes only if a value loaded from it does"},
	{Name: "MARMOT_EVALORDER", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-02-28", Note: "=1 schedules evaluation order (evalsched.go); flip needs conform all modes and a perfcmp of the evaluation scheduler"},
	{Name: "MARMOT_FRAME_REGIONS", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "frame regions (region-parametric callees)"},
	{Name: "MARMOT_GCPTR", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-03-31", Note: "=1 emits GC pointers (addrspace) for the backend strategy; flip needs a statepoint GC strategy in the runtime"},
	{Name: "MARMOT_GCVARS_LIVE", Kind: Debug, Default: "off", Area: "codegen", Note: "=1 restores live_support on Mach-O gcvars records"},
	{Name: "MARMOT_KEEP_RECURSION", Kind: Config, Default: "on", Area: "codegen", Note: "keeps a frame per level of self recursion in -release and -O 2, as gc; off on wasm (js, wasip1); =0 lets LLVM turn it into a loop, =1 forces it"},
	{Name: "MARMOT_CLOSURE_SIGS", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-01-15", Note: "=1 the method closure follows func parameter and result types only when reflect In, Out, MakeFunc or Call is reachable"},
	{Name: "MARMOT_INIT_SNAPSHOT", Kind: Switch, Default: "off", Area: "driver", Hold: "opt-in until real programs keep most of their init (recorded inputs, per-package rerun)", Note: "=1 stores the heap that package inits build in the executable"},
	{Name: "MARMOT_LIFETIME", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "=all turns on every lifetime switch"},
	{Name: "MARMOT_LOOPTEMP", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "big-value copies in a loop go to a frame slot"},
	{Name: "MARMOT_MAPLIT_ALL", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "map literals with constant keys fold every constant entry, and init loads of static package variables are static values (checked: verify/ssacheck staticload.go); =0 turns it off"},
	{Name: "MARMOT_MAPFUSE", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "v := m[k]; ...; m[k] = w as one mapassign (m[k] op= x is one mapassign in every build, as in gc)"},
	{Name: "MARMOT_NILDOM", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-01-31", Note: "=1 drops nil checks dominated by an earlier check; flip needs a checker that the dominating check covers each dropped one"},
	{Name: "MARMOT_NOESCAPEFN", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "trust internal/abi.NoEscape as gc does (TestNoEscapeCallers lists marmot's own callers); =0 turns it off"},
	{Name: "MARMOT_NO_ESCAPE", Kind: Debug, Default: "off", Area: "codegen", Note: "turns off stack allocation (every Alloc on the heap)"},
	{Name: "MARMOT_NO_EVALORDER", Kind: Debug, Default: "off", Area: "codegen", Note: "turns off evaluation-order sinking (evalorder.go)"},
	{Name: "MARMOT_NO_HELPER_PART", Kind: Debug, Default: "off", Area: "codegen", Note: "=1 turns off the shared helper part of split packages"},
	{Name: "MARMOT_NO_LOCS", Kind: Config, Default: "off", Area: "codegen", Note: "=1 turns off source locations (also skips the pc table)"},
	{Name: "MARMOT_NO_MAPFUSE", Kind: Debug, Default: "off", Area: "codegen", Note: "turns off map fusion, also of m[k] op= x (a nil map then panics at the lookup)"},
	{Name: "MARMOT_NO_OPENDEFER", Kind: Debug, Default: "off", Area: "codegen", Note: "turns off open-coded defers"},
	{Name: "MARMOT_NO_REUSE", Kind: Debug, Default: "off", Area: "codegen", Note: "turns off append reuse (redundant with MARMOT_REUSE unset)"},
	{Name: "MARMOT_REGIONS", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "region inference (region clones)"},
	{Name: "MARMOT_REUSE", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "in-place reuse: rt_free of the old array on append growth"},
	{Name: "MARMOT_ROCONV", Kind: Switch, Default: "off", Area: "codegen", Hold: "storage optimization: opt-in until verify has a checker root for it", Note: "[]byte(s) to a read-only callee aliases the string"},
	{Name: "MARMOT_STACKBOX", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "interface boxes on the stack when the value does not escape"},
	{Name: "MARMOT_STACKCONV", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "frame buffers for string(b), []byte(s) and small make"},
	{Name: "MARMOT_WB", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-03-31", Note: "write barrier: 1 flag, cards, cardflag, cardstub; flip needs concurrent marking in the runtime"},
	// Compare evaluation order and overflow panics with the temporary slice.
	{Name: "MARMOT_APPENDMAKE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "append(s, make([]T, n)...) without the temporary"},
	// Isolate pointer slots in finalizer tests by disabling all constructor slots.
	{Name: "MARMOT_CTORSLOT", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "constructor results built in a caller frame slot"},
	{Name: "MARMOT_CTORSLOT_PTR", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "constructor results with pointers built in a caller frame slot, zeroed where the object is dead"},
	{Name: "MARMOT_CONCATBUF", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "frame buffers for string sums that do not escape"},
	{Name: "MARMOT_RESULTSLOT", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "results over 256 bytes written into the caller's frame"},
	// Check delayed loads from constructor slots after 31913929.
	{Name: "MARMOT_BIGREAD", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "a big value load that nothing can write while the value is live reads in place, without a copy"},
	// Keep the floor tests for panic analysis with explicit defer records.
	{Name: "MARMOT_DEFERELIDE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "open-coded defers without the _defer record when nothing may panic"},
	// Compare indirect calls after the change to the method index.
	{Name: "MARMOT_DEVIRT1", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-01-31", Note: "one-dynamic-type interface calls use the method summaries"},
	// Isolate the new tuple rules in 2058a7e6.
	{Name: "MARMOT_ESCAPE_EXT", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "escape rules added 2026-11-12 (results, variadic, append, ...)"},
	// Compare recursive calls after the fixed point change in 97ce6df7.
	{Name: "MARMOT_ESCAPE_SUMMARY", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "heap to stack through callee and closure escape summaries"},
	// Check generic edits against builds without imported summaries.
	{Name: "MARMOT_XPKG_ESCAPE", Kind: Switch, Default: "on", Area: "codegen", Due: "2027-02-28", Note: "escape summaries of callees in other packages"},
	{Name: "MARMOT_SPEC", Kind: Config, Default: "release: default set; dev: none", Area: "codegen", Note: "source specializations: 0, 1/all or a comma list (internal/specialize)"},
	{Name: "MARMOT_GOLIST", Kind: Config, Default: "off (go list)", Area: "loader", Note: "=gobuild lists packages with go/build instead of go list"},
	// Compare fresh go env results after edits to GOENV.
	{Name: "MARMOT_FASTSTART", Kind: Switch, Default: "on", Area: "loader", Due: "2027-01-31", Note: "memoizes go env results; =0 turns it off"},
	// Test both link paths on builds with optional link tools.
	{Name: "MARMOT_CLANG_FREE", Kind: Switch, Default: "off", Area: "driver", Due: "2027-02-28", Note: "=1 links, assembles and asks clang's driver through marmot-backend (MARMOT_LINK_TOOLS build) instead of the clang program"},
	{Name: "MARMOT_INSTANCE_PART", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "Set to 0 to keep imported generic functions in the main module for x86-64 development executables. Named files always stay together."},
	{Name: "MARMOT_USER_PART", Kind: Switch, Default: "off", Area: "driver", Due: "2027-01-31", Note: "Set to 1 to cache helpers separately in small packages of the main module. Requires the instance part."},
	{Name: "MARMOT_HOME_INSTANCES", Kind: Switch, Default: "off", Area: "driver", Due: "2027-01-31", Note: "-release: each large shared function once, in an instances module; flip needs a release size and build time perfcmp"},
	{Name: "MARMOT_LINK_VIA_CLANG", Kind: Config, Default: "off", Area: "driver", Note: "links through clang instead of the cached ld command"},
	{Name: "MARMOT_LOC_COLS", Kind: Config, Default: "off", Area: "driver", Note: "=1 keeps location columns in optimized builds"},
	{Name: "MARMOT_GOLSP", Kind: Switch, Default: "off", Area: "cmd", Due: "2027-02-01", Note: "=1 serves .go files with marmot's own language server (internal/golsp) instead of gopls"},
	{Name: "MARMOT_MGO", Kind: Config, Default: "off", Area: "driver", Note: "=1 builds .mgo files (go list overlay of lowered Go)"},
	{Name: "MARMOT_NO_BACKEND", Kind: Debug, Default: "off", Area: "driver", Note: "acts as if build/bin/marmot-backend is missing"},
	{Name: "MARMOT_NO_STREAM", Kind: Debug, Default: "off", Area: "driver", Note: "turns off streaming of jobs to the backend"},
	{Name: "MARMOT_NO_TYPEALIAS", Kind: Debug, Default: "off", Area: "driver", Note: "writes MLIR text without struct type aliases"},
	{Name: "MARMOT_PCLN_DSYM", Kind: Config, Default: "off", Area: "driver", Note: "macOS: dsymutil path instead of pc table fragments"},
	{Name: "MARMOT_PCLN_FRAGS", Kind: Config, Default: "off", Area: "driver", Note: "ELF: pc table from fragments, the macOS path (tests)"},
	{Name: "MARMOT_STRIP", Kind: Config, Default: "off", Area: "driver", Note: "skips the pc table (as -s)"},
	{Name: "MARMOT_TRACE_V2", Kind: Config, Default: "off", Area: "driver", Note: "=1 links the execution tracer (runtime tag marmot_tracev2)"},
	{Name: "MARMOT_MSAMPLE", Kind: Switch, Default: "off", Area: "driver", Due: "2027-01-15", Note: "=1 samples the heap profile in the allocation fast paths (build/lib/msample)"},
	{Name: "MARMOT_MAPDIR", Kind: Switch, Default: "off", Area: "driver", Due: "2027-01-31", Note: "=1 builds maps as a directory of tables of at most 1024 slots (lib/src/runtime/map_dir.go)"},
	// Check generic edits in 9ad935bd against source keys.
	{Name: "MARMOT_API_KEYS", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "incremental modules keyed by dependency API; =0 keys by source"},
	{Name: "MARMOT_BRANCH_ALIGN", Kind: Switch, Default: "on (amd64 non-dev)", Area: "driver", Hold: "default on: =0 is the kill switch", Note: "JCC erratum branch alignment; =0 off"},
	// Compare module info and GODEBUG defaults without a stamp.
	{Name: "MARMOT_BUILDINFO", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "stamps build info; =0 links without it"},
	{Name: "MARMOT_INITSECT", Kind: Switch, Default: "on (off for ios)", Area: "driver", Hold: "default on: =0 is the kill switch", Note: "package init code in its own text section"},
	{Name: "MARMOT_GOASM", Kind: Switch, Default: "off", Area: "loader", Due: "2027-01-15", Note: "=1 assembles and links Go assembly (.s) of module packages the importer takes (internal/goasm)"},
	{Name: "MARMOT_NOPIE", Kind: Switch, Default: "on (-no-pie)", Area: "driver", Hold: "default on: =0 is the kill switch", Note: "=0 links exe build mode without -no-pie"},
	{Name: "MARMOT_SPLIT_ADAPT", Kind: Switch, Default: "on (-wpo)", Area: "driver", Hold: "default on: =0 is the kill switch", Note: "split threshold follows program size; =0 off"},
	// Check invalidation after changes to ignore files against git status.
	{Name: "MARMOT_VCS_CACHE", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "the stamp reuses git status while the worktree is unchanged; =0 runs git status every build"},
	// Compare packed and symbolic references with the old reader.
	{Name: "MARMOT_VCS_FAST", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "fast git reader for the up-to-date stamp; =0 old path"},
	{Name: "MARMOT_LAYOUT_PAD", Kind: Debug, Default: "0", Area: "driver", Note: "pad of N bytes linked before the program text (layout measurements)"},
	{Name: "MARMOT_LD", Kind: Config, Default: "lld", Area: "driver", Note: "native Linux linker: lld, bfd (clang's default) or mold"},
	{Name: "MARMOT_LDFLAGS", Kind: Config, Area: "driver", Note: "extra linker flags (measurements)"},
	{Name: "MARMOT_PCLN_VERSION", Kind: Config, Default: "3", Area: "driver", Note: "pc table version passed to marmot-pcln"},
	{Name: "MARMOT_WPO", Kind: Config, Default: "-release exe", Area: "driver", Note: "whole-program backend mode: 1 on, 0 off"},
	{Name: "MARMOT_EXPLORE", Kind: Config, Default: "off", Area: "runtime-go", Note: "schedule exploration: random:SEED or pct:SEED:DEPTH (set by marmot test)"},
	{Name: "MARMOT_ASYNCPREEMPT", Kind: Switch, Default: "off", Area: "runtime-c", Hold: "asynchronous preemption, on by default in gc: finish it and flip it", Note: "=1 signal-based async preemption"},
	{Name: "MARMOT_GC_CONC", Kind: Switch, Default: "off", Area: "runtime-c", Hold: "concurrent marking, the way to gc parity: finish it and flip it", Note: "=1 concurrent marking (needs MARMOT_WB=cards)"},
	{Name: "MARMOT_GPU_FORCE", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 skips the GPU cost model (test switch)"},
	{Name: "MARMOT_GPU_WAIT", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 waits for GPU setup instead of running early loops on CPU (test switch)"},
	{Name: "MARMOT_SYSMON_EAGER", Kind: Switch, Default: "on for linux", Area: "runtime-c", Due: "2027-01-31", Note: "sysmon sleeps as soon as it has nothing to watch; =0 off, =1 on. darwin needs idle CPU and wake latency measured"},
	{Name: "MARMOT_GC_GAP", Kind: Switch, Default: "on", Area: "runtime-c", Due: "2027-02-28", Note: "a heap near its goal collects once the program was idle for 2 ms; =0 off"},
	// Separate adaptive pacing from the new idle collections.
	{Name: "MARMOT_GC_ADAPT", Kind: Switch, Default: "on", Area: "runtime-c", Due: "2027-02-28", Note: "adaptive GC pacing; =0 off"},
	{Name: "MARMOT_GPU", Kind: Config, Default: "on with -gpu", Area: "runtime-c", Note: "=0 keeps loops on the CPU; =1 offload for any caller"},
	{Name: "MARMOT_MADV_REUSE", Kind: Switch, Default: "on", Area: "runtime-c", Hold: "default on: =0 is the kill switch", Note: "macOS madvise reuse; =0 off"},
	// Check the first race report separately from later reports.
	{Name: "MARMOT_RACE_NOSTOP", Kind: Switch, Default: "on", Area: "runtime-c", Due: "2027-01-31", Note: "race mode does not stop at the first report; =0 stops"},
	{Name: "MARMOT_GPU_COPY", Kind: Config, Default: "staged", Area: "runtime-c", Note: "=direct copies pageable memory directly"},
	// Check captured scalars and writeback on hardware.
	{Name: "MARMOT_GPU_RESIDENT", Kind: Switch, Default: "off", Area: "backend", Due: "2027-02-28", Note: "=1 keeps go for data on the GPU across the passes of a loop (residency regions); go for bodies load captured scalars once"},
	{Name: "MARMOT_GPU_EXACT", Kind: Switch, Default: "off", Area: "driver", Due: "2027-02-28", Note: "=1: gpu.Sin and gpu.Cos give the CPU device's bits on Metal, Vulkan and WebGPU (package kmath's integer code)"},
	{Name: "MARMOT_GPU_VULKAN", Kind: Switch, Default: "off", Area: "driver", Due: "2027-02-28", Note: "=1 on linux: package gpu kernels run on the GPU with Vulkan (not with -gpu, which keeps CUDA)"},
	{Name: "MARMOT_GPU_METAL", Kind: Switch, Default: "on", Area: "driver", Due: "2027-01-31", Note: "=0 on darwin: package gpu kernels run on the CPU device instead of Metal"},
	// Compare rounding with the CPU before allowing fusion by default.
	{Name: "MARMOT_GPU_FMA", Kind: Switch, Default: "off", Area: "backend", Due: "2027-02-28", Note: "=1 lets -gpu kernels fuse a*b+c into fma (results may differ from the CPU in the last bits)"},
	// Check the calling convention for float arrays on both architectures.
	{Name: "MARMOT_VECFORM", Kind: Switch, Default: "off", Area: "backend", Due: "2027-02-28", Note: "=1 passes small float arrays as vectors between internal functions"},
	{Name: "MARMOT_BOXSCALAR", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "boxes scalars via staticuint64s/convT* in GoToLLVM, without an allocation for 0 to 255; =0 allocates every box"},
	{Name: "MARMOT_CARDSTUB_CALL", Kind: Switch, Default: "off", Area: "backend", Due: "2027-03-31", Note: "=1 every card stub site calls rt_cardt_<reg>; follows MARMOT_WB: card stubs matter only with write barriers on"},
	{Name: "MARMOT_LOOPNF_ALIGN", Kind: Switch, Default: "off", Area: "backend", Due: "2027-01-31", Note: "=N aligns loop tops after jmp/ret/trap; flip needs a perfcmp with -layout-jitter: gains so far are within layout noise"},
	{Name: "MARMOT_LOOPS_GPU", Kind: Config, Default: "off", Area: "backend", Note: "opt plugin only: GPU loop option"},
	{Name: "MARMOT_LOOPS_NOPAR", Kind: Config, Default: "off", Area: "backend", Note: "opt plugin only: turns off parallel loops"},
	{Name: "MARMOT_LOOPS_VERSION", Kind: Switch, Default: "off", Area: "backend", Due: "2027-01-31", Note: "=1 rule V loop versioning without -par; flip needs rule V gates without -par (conform and a loop perfcmp)"},
	{Name: "MARMOT_ONE_OWNER", Kind: Switch, Default: "on for Linux release builds", Area: "backend", Due: "2027-01-31", Note: "Emit each eligible repeated function once. GPU builds, PC table fragments and stack maps disable this option. Set 0 to disable it."},
	{Name: "MARMOT_ESCAPE_GRAPH", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "Reuse parameter dependencies across escape rounds. Set 0 to disable the graph. Set check to compare summaries with the original analysis."},
	{Name: "MARMOT_REPARSE_BC", Kind: Switch, Default: "off", Area: "backend", Due: "2027-01-31", Note: "reparses read bytecode of the first parse; =check compares; flip needs release identity over the world modules with =check"},
	{Name: "MARMOT_REPARSE_NOVERIFY", Kind: Switch, Default: "off", Area: "backend", Due: "2027-01-31", Note: "reparses skip verify; flip needs release identity over the world modules and the reparse checks in a gate"},
	// Keep the park-clear comparison of live roots across a park.
	{Name: "MARMOT_PARKCLEAR", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "ParkClear pass; =0 off"},
	// Compare ELF function tables in pcln-frag-elf.
	{Name: "MARMOT_PCLN_SYMFUNCS", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "ELF pc table fragments take functions from the symbol table"},
	// Keep the key-based control in TestSplitKey.
	{Name: "MARMOT_SPLIT_NAMEHASH", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "names a module without external definitions by its definitions; =0 by key"},
	// Keep check mode to compare summaries with and without hashes.
	{Name: "MARMOT_WPO_NOHASH", Kind: Switch, Default: "on", Area: "backend", Due: "2027-01-31", Note: "-release summaries without body hashes; =0 off, =check compares"},
	{Name: "MARMOT_BACKEND_FLAGS", Kind: Config, Area: "backend", Note: "extra marmot-backend flags; in the object key"},
	{Name: "MARMOT_STACKMAPS_LLVM", Kind: Switch, Default: "off", Area: "backend", Due: "2027-03-31", Note: "=1 stack maps for LLVM frames on linux/amd64, linux/arm64 and darwin/arm64 (pc table v4); flip needs darwin/amd64, and conform gcstress with MARMOT_STACKMAPS_CHECK=poison on each"},
	{Name: "MARMOT_STACKMAPS_LLVM_CANDS", Kind: Switch, Default: "on", Area: "backend", Due: "2027-03-31", Note: "=0 with MARMOT_STACKMAPS_LLVM=1: no stack object candidates (pc table v4 maps only); for comparisons"},
	{Name: "MARMOT_STACKMAPS", Kind: Switch, Default: "off", Area: "tier0", Due: "2027-03-31", Note: "=1 stack maps for tier0 frames (pc table v4); flip needs pc table v4 in the runtime unwinder"},
	{Name: "MARMOT_TIER0_EDGEFALL", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "=0 keeps extra jumps when edge arguments already occupy their destinations on x86-64"},
	{Name: "MARMOT_TIER0_EDGESTUB", Kind: Switch, Default: "off", Area: "tier0", Due: "2027-01-31", Note: "=1 moves branch edge moves out of line; flip needs a tier0 dev perfcmp on x86-64 and arm64"},
	{Name: "MARMOT_TIER0_INLCONST", Kind: Switch, Default: "off", Area: "tier0", Due: "2027-01-31", Note: "=1 constants do not count toward the inline limit; flip needs a tier0 dev perfcmp on x86-64 and arm64"},
	{Name: "MARMOT_TIER0_LOOPALIGN", Kind: Switch, Default: "off", Area: "tier0", Due: "2027-01-31", Note: "=N aligns rotated loop bodies (8..64); flip needs a perfcmp with -layout-jitter on x86-64 and arm64"},
	{Name: "MARMOT_TIER0_LOOPINV", Kind: Switch, Default: "off", Area: "tier0", Due: "2027-01-31", Note: "=1 removes the entry jump of a rotated loop; flip needs a tier0 dev perfcmp on x86-64 and arm64"},
	{Name: "MARMOT_TIER0_NORA", Kind: Debug, Default: "off", Area: "tier0", Note: "turns off the register allocator"},
	{Name: "MARMOT_TIER0_CMP32", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "=0 disables direct 32-bit comparisons on x86-64"},
	// Compare spills across calls in the tier 0 tests.
	{Name: "MARMOT_TIER0_CALLSAVE", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "values over calls in caller-saved registers"},
	// Keep hardware division as the reference for constant divisors.
	{Name: "MARMOT_TIER0_DIVCONST", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "division by a constant without div (x86-64)"},
	// Compare retained and removed nil checks in the tier 0 tests.
	{Name: "MARMOT_TIER0_DOMCHECKS", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "dominated nil checks go straight to the non-nil side"},
	// Compare leaf calls with the inlined code in the tier 0 tests.
	{Name: "MARMOT_TIER0_INLINE", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "leaf inlining"},
	// Compare register pressure with and without r10 in the tier 0 tests.
	{Name: "MARMOT_TIER0_LEAFREGS", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "r10 as a fifth caller-saved register (x86-64)"},
	{Name: "MARMOT_TIER0_FOLDLOAD", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "folds loads into integer and floating-point arithmetic on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_CMPBYTE", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "compares bytes in memory for equality on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_MEMADD", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "adds an integer directly to memory on one source line on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_FRAMECOPY", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "copies large pointer-free values from the frame on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_STRINGEQ", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "compares strings of equal length with runtime.memequal in x86-64 development builds (0 disables it)"},
	{Name: "MARMOT_TIER0_SCALED", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "folds constant offsets and three-word strides into addresses on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_FIELDS", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "forwards frame fields and reuses repeated integer reads on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_INTCMP", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "folds integer self-comparisons and selects integer limits on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_DECFLAGS", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "uses the zero flag from a decrement on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_LOOPBOUNDS", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "removes bounds checks for bounded loop indices on x86-64 (0 disables it)"},
	{Name: "MARMOT_TIER0_MIR", Kind: Switch, Default: "on", Area: "tier0", Hold: "the old emitters are the fallback for functions that MIR does not cover", Note: "functions go through MIR; =0 older emitters"},
	{Name: "MARMOT_TIER0_ROTATE", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Hold: "default on for x86-64: =0 is the kill switch; arm64 stays off until a tier0 perfcmp on arm64", Note: "bottom-tested loops; 1 on, 0 off"},
	// Check integer register reuse separately from TIEFP and TIEBACK.
	{Name: "MARMOT_TIER0_TIE", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "two-address results in the first operand register"},
	{Name: "MARMOT_TIER0_TIEBACK", Kind: Switch, Default: "on x86-64, off arm64", Area: "tier0", Due: "2027-01-31", Note: "integer updates on loop back edges reuse the parameter's register; 1 on, 0 off; flip on arm64 needs the tier0 tests and conform dev on arm64"},
	{Name: "MARMOT_TIER0_TIEFP", Kind: Switch, Default: "on", Area: "tier0", Due: "2027-01-31", Note: "=0 disables floating-point register reuse for the first input on x86-64 when TIE is on"},
	// Check wasm reflection against whole-program method pruning.
	{Name: "MARMOT_PRUNE_METHODS", Kind: Switch, Default: "off", Area: "wasm", Due: "2027-01-31", Note: "=1 records method pruning facts in each module of a separate build"},
	{Name: "MARMOT_WASM_DWARF", Kind: Config, Default: "off", Area: "wasm", Note: "=1 keeps DWARF in wasm modules (not workers or web)"},
	{Name: "MARMOT_WASM_WHOLE", Kind: Switch, Default: "off", Area: "wasm", Due: "2027-01-31", Note: "=1 builds wasm dev and -O 2 with the whole program front end (method pruning). Flip needs: dev rebuilds reuse cached packages (today none), conform wasip1 and the /play bundle green with it on"},
	// Compare function names and line numbers on different wasm hosts.
	{Name: "MARMOT_WASM_FRAMES", Kind: Switch, Default: "off", Area: "wasm", Due: "2027-02-28", Note: "=1 a frame chain in the module (frames and lines on any host); =fn names only"},
	{Name: "MARMOT_WASM_HOSTCALLERS", Kind: Config, Default: "off", Area: "wasm", Note: "=1 links the host-callers runtime build"},
	{Name: "MARMOT_WASM_SMALL", Kind: Config, Default: "off", Area: "wasm", Note: "=1 small runtime: no panic report, short traces"},
	// Measure the size cost of precise panic lines.
	{Name: "MARMOT_PANICSITE", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-02-28", Note: "=1 each failed check calls its panic function from a call of its own, so the panic reports the line of the check (codegen and GoToLLVM)"},
	// Stress shared assertion sites under concurrent calls.
	{Name: "MARMOT_ITABCACHE", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-02-28", Note: "=1 assertions to non-empty interfaces check a per-site itab cache inline (codegen and GoToLLVM)"},
	// Check wrappers across the wasm and native calling conventions.
	{Name: "MARMOT_FLOATREF", Kind: Switch, Default: "off", Area: "codegen", Due: "2027-02-28", Note: "=1 wasm, =all every target: float aggregate params over 32 bytes by reference"},
	// Keep scalar output for hosts without simd128.
	{Name: "MARMOT_WASM_SIMD", Kind: Switch, Default: "off", Area: "wasm", Due: "2027-02-28", Note: "=1 uses simd128 (128-bit SIMD) in wasm code"},
	// Test older engines that require legacy exception instructions.
	{Name: "MARMOT_WASM_EXNREF", Kind: Switch, Default: "on", Area: "wasm", Due: "2027-02-28", Note: "standard exnref exception handling; =0 off"},
	{Name: "MARMOT_FRONTEND", Kind: Config, Default: "off", Area: "play", Note: "=1 with -emit mlir: browser playground front-end-only build"},
	{Name: "MARMOT_ALLOC_REPORT", Kind: Config, Area: "driver", Note: "FILE for allocation decisions (JSON lines)"},
	{Name: "MARMOT_DWARF", Kind: Config, Default: "off", Area: "driver", Note: "Linux: DWARF line tables; 1 (zlib), raw, nosub"},
	{Name: "MARMOT_INCREMENTAL", Kind: Config, Default: "on", Area: "driver", Note: "=0 turns off the incremental front end"},
	{Name: "MARMOT_KEEP_SYMBOLS", Kind: Config, Default: "off", Area: "driver", Note: "keeps the whole symbol table"},
	{Name: "MARMOT_MIXED", Kind: Config, Default: "off", Area: "driver", Note: "=1 skips the backend/runtime source stamp check"},
	{Name: "MARMOT_STATIC_NOCGO", Kind: Config, Default: "off", Area: "driver", Note: "=1 with CGO_ENABLED=0: static musl executable"},
	{Name: "MARMOT_STD_AUTO", Kind: Config, Default: "off", Area: "driver", Note: "=1 background install-std once per toolchain"},
	{Name: "MARMOT_SYSROOT", Kind: Config, Default: "marmot sysroot", Area: "driver", Note: "sysroot for cross cgo and links"},
	{Name: "MARMOT_TIER0", Kind: Config, Default: "on (dev)", Area: "driver", Note: "=0 dev builds use LLVM instead of tier0"},
	{Name: "MARMOT_RELINK", Kind: Config, Default: "off", Area: "driver", Note: "set by marmot for its background link after tier 1: the executable goes only to the cache"},
	{Name: "MARMOT_TIER1", Kind: Config, Default: "on", Area: "driver", Note: "background -O2 recompiles; 0 off, sync waits"},
	{Name: "MARMOT_DIALECT", Kind: Config, Default: "llvm dev, go -release", Area: "cmd", Note: "default of -dialect; undocumented"},
	{Name: "MARMOT_OUTPUT", Kind: Config, Default: "auto", Area: "cmd", Note: "json, human or plain diagnostics and panic reports"},
	{Name: "MARMOT_RELEASE", Kind: Config, Default: "off", Area: "cmd", Note: "=1 makes -release the default"},
	{Name: "MARMOT_THEME", Kind: Config, Default: "auto (COLORFGBG, else dark)", Area: "cmd", Note: "light or dark CLI theme (internal/fang); undocumented"},
	{Name: "MARMOT_VERSION", Kind: Config, Area: "cmd", Note: "version passed from marmot to marmot-check"},
	{Name: "MARMOT_INPUT", Kind: Config, Area: "verify", Note: "input index for a verify search child (set by parent)"},
	{Name: "MARMOT_SEARCH", Kind: Config, Area: "verify", Note: "function index for a verify search child (set by parent)"},
	{Name: "MARMOT_VERIFY_SMT", Kind: Config, Default: "off", Area: "verify", Note: "=on lets z3 try what the first engine cannot decide"},
	{Name: "MARMOT_TRACE", Kind: Config, Default: "off", Area: "runtime-c", Note: "=wakeups=FILE writes the wakeup trace; =v2=PATH (MARMOT_TRACE_V2=1 builds) writes the execution trace from the start, PATH/ gives trace.N per process"},
	{Name: "MARMOT_CACHE_MAX_MB", Kind: Config, Default: "4096", Area: "backend", Note: "build cache size cap in MB"},
	{Name: "MARMOT_FAST_PARSE", Kind: Config, Default: "on", Area: "backend", Note: "=0 general MLIR parser instead of the fast reader"},
	{Name: "MARMOT_VERIFY", Kind: Config, Default: "off (dev)", Area: "backend", Note: "=1 verifies every module in dev builds"},
	{Name: "MARMOT_APPENDSTACK_DEBUG", Kind: Debug, Default: "off", Area: "codegen", Note: "=1 lists append-stack sites"},
	{Name: "MARMOT_CHECK_TAGS", Kind: Debug, Default: "off", Area: "codegen", Note: "=1 checks escape tags"},
	{Name: "MARMOT_SCHED_SEED", Kind: Debug, Default: "off", Area: "driver", Note: "a nonzero seed shuffles the module generation order and delays each start (tests/determinism); the output must not change"},
	{Name: "MARMOT_CHECK_ESC_TAGS", Kind: Debug, Default: "off", Area: "driver", Note: "=1 loads every package from source and compares the escape answers of a dev build with the whole program"},
	{Name: "MARMOT_DEBUG_EVALORDER", Kind: Debug, Default: "off", Area: "codegen", Note: "prints evaluation-order sinks"},
	{Name: "MARMOT_DEBUG_REGIONS", Kind: Debug, Default: "off", Area: "codegen", Note: "prints frame-region candidates"},
	{Name: "MARMOT_WASMCAST", Kind: Debug, Default: "off", Area: "wasm", Note: "=1 lists conversions whose pointer types agree in size with gc and not on wasm"},
	{Name: "MARMOT_SPEC_DEBUG", Kind: Debug, Default: "off", Area: "codegen", Note: "shows why a specialization rewrite dropped"},
	{Name: "MARMOT_SPEC_DUMP", Kind: Debug, Default: "off", Area: "codegen", Note: "=DIR dumps specialized sources"},
	{Name: "MARMOT_SSASTATS", Kind: Debug, Default: "off", Area: "codegen", Note: "=FILE SSA instruction and MLIR size stats"},
	{Name: "MARMOT_TEST_ALARMS", Kind: Debug, Default: "off", Area: "workers", Note: "Worker var: worker.mjs logs each Durable Object alarm that calls Go (tests/workers/ssh)"},
	{Name: "MARMOT_CHECK_LINKS", Kind: Debug, Default: "off", Area: "driver", Note: "=1 checks link order records of symbol copies; fails the build"},
	{Name: "MARMOT_DEBUG_TAGS", Kind: Debug, Default: "off", Area: "driver", Note: "=FILE logs escape tag loading"},
	{Name: "MARMOT_LINKMAP", Kind: Debug, Default: "off", Area: "driver", Note: "=FILE darwin linker map"},
	{Name: "MARMOT_TEST_CACHE_CHAOS", Kind: Debug, Default: "off", Area: "driver", Note: "test hook: removes cache entries after lookup (TestCacheStress); trim: trims the cache before and after the C compile (TestCgoCacheTrim)"},
	{Name: "MARMOT_TEST_INCREMENTAL_MISS", Kind: Debug, Default: "0", Area: "driver", Note: "test hook: first N tries fail as a cache miss"},
	{Name: "MARMOT_CPUPROFILE", Kind: Debug, Default: "off", Area: "cmd", Note: "=FILE CPU profile of marmot"},
	{Name: "MARMOT_MEMPROFILE", Kind: Debug, Default: "off", Area: "cmd", Note: "=FILE allocation profile of marmot"},
	{Name: "MARMOT_MEMPROFILE_PEAK", Kind: Debug, Default: "off", Area: "cmd", Note: "=FILE heap profile of marmot at its largest live heap"},
	{Name: "MARMOT_LSP_HEAP", Kind: Debug, Default: "off", Area: "cmd", Note: "=FILE the language server daemon writes heap profiles FILE.1, FILE.2, ... on SIGUSR1"},
	{Name: "MARMOT_CHECK_CPUPROFILE", Kind: Debug, Default: "off", Area: "verify", Note: "=FILE CPU profile of marmot check"},
	{Name: "MARMOT_CHECK_MEMPROFILE", Kind: Debug, Default: "off", Area: "verify", Note: "=FILE memory profile of marmot check"},
	{Name: "MARMOT_PASSCHECK", Kind: Debug, Default: "-release: escape,noptr,bigval; dev: none", Area: "verify", Note: "per-compile checkers (verify/ssacheck); a reject compiles the function without the decision and warns (MARMOT_PASSCHECK_STRICT=1 fails); dev stays off: on 12 programs the -release set costs +18% CPU (2026-12-19)"},
	{Name: "MARMOT_PASSCHECK_LOG", Kind: Debug, Default: "off", Area: "verify", Note: "=FILE appends decisions checked per module"},
	{Name: "MARMOT_PASSCHECK_STRICT", Kind: Debug, Default: "off", Area: "verify", Note: "=1: a rejected decision fails the build; off, the function is compiled without it and the build warns (test runs set it)"},
	{Name: "MARMOT_TEST_PASSCHECK_REJECT", Kind: Debug, Default: "off", Area: "verify", Note: "=FUNC (or * for all): the stack decision check of FUNC rejects, to test the checker fallback"},
	{Name: "MARMOT_TIER0_DECIDE_REPORT", Kind: Debug, Default: "off", Area: "verify", Note: "=FILE appends tier0's decided branches with their MIR, for verify/check -tier0decide"},
	{Name: "MARMOT_VERIFY_DEBUG", Kind: Debug, Default: "off", Area: "verify", Note: "=FUNC traces verification of one function"},
	{Name: "MARMOT_VERIFY_KEEP", Kind: Debug, Default: "off", Area: "verify", Note: "keeps the verify search temp dir"},
	{Name: "MARMOT_VERIFY_SLOW", Kind: Debug, Default: "off", Area: "verify", Note: "reports functions slower than 50 ms"},
	{Name: "MARMOT_EXPLORE_DEBUG", Kind: Debug, Default: "off", Area: "runtime-go", Note: "prints exploration decision counts"},
	{Name: "MARMOT_DEADLOCK_DEBUG", Kind: Debug, Default: "off", Area: "runtime-c", Note: "starts the scheduling-progress watchdog"},
	{Name: "MARMOT_DUMP_AFTER", Kind: Debug, Default: "off", Area: "runtime-c", Note: "watchdog dumps goroutines after N s"},
	{Name: "MARMOT_GC_VERIFY", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 verifies the heap after marking"},
	{Name: "MARMOT_GCSTRESS", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=N forces a GC every N allocations"},
	{Name: "MARMOT_GCTRACE", Kind: Debug, Default: "off", Area: "runtime-c", Note: "GC trace: 1 per cycle, 2 heap by size class, 3 more"},
	{Name: "MARMOT_GPU_VULKAN_DEVICE", Kind: Config, Default: "first discrete GPU", Area: "runtime-c", Note: "=N runs Vulkan kernels on physical device N in the loader's order"},
	{Name: "MARMOT_GPU_FAULT", Kind: Debug, Default: "off", Area: "runtime-c", Note: "GPU fault injection for tests (nolib, nodevice, badptx, oom, kernel, watchdog, noflush; badmsl: Metal rejects the MSL; badspirv: Vulkan rejects the SPIR-V; cpudriver: a CPU driver such as SwiftShader can be the Vulkan device)"},
	{Name: "MARMOT_GPUTRACE", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 one line per expensive GPU step"},
	{Name: "MARMOT_X86_LEVEL", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=N caps the x86-64 level that picks function copies; =1 runs the baseline copies"},
	{Name: "MARMOT_POISON", Kind: Debug, Default: "off", Area: "runtime-c", Note: "poison-on-free with quarantine (write-after-free detection)"},
	{Name: "MARMOT_PREEMPT_STATS", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 preemption counters at exit"},
	{Name: "MARMOT_STACKMAPS_CHECK", Kind: Debug, Default: "off", Area: "runtime-c", Note: "=1 checks stack maps; =poison overwrites the words the maps leave out instead"},
	{Name: "MARMOT_DEBUG_WATCHDOG_REPORT", Kind: Debug, Default: "off", Area: "backend", Note: "on a time limit, print every job window's CPU and the page faults"},
	{Name: "MARMOT_DEBUG_WATCHDOG_SLEEP", Kind: Debug, Default: "off", Area: "backend", Note: "test hook: job sleeps (NAME:MS, NAME the input base name or *)"},
	{Name: "MARMOT_DEBUG_WATCHDOG_SYS", Kind: Debug, Default: "off", Area: "backend", Note: "test hook: job uses system CPU in page faults (NAME:MS, NAME the input base name or *)"},
	{Name: "MARMOT_DEBUG_WATCHDOG_SPIN", Kind: Debug, Default: "off", Area: "backend", Note: "test hook: job spins (NAME:MS, NAME the input base name or *)"},
	{Name: "MARMOT_GPU_FAST", Kind: Config, Default: "off", Area: "driver", Note: "=1 same as -gpu=fast: kernel math runs libdevice from the CUDA toolkit in -gpu builds"},
	{Name: "MARMOT_GPU_STRICT", Kind: Config, Default: "off", Area: "driver", Note: "=1 makes a kernel func that cannot compile to PTX a build error in -gpu builds"},
	{Name: "MARMOT_GPU_REMARKS", Kind: Debug, Default: "off", Area: "backend", Note: "prints why a loop did not become a kernel"},
	{Name: "MARMOT_BCE_REPORT", Kind: Debug, Default: "off", Area: "backend", Note: "=FILE appends the go-bce report of each compiled module"},
	{Name: "MARMOT_IRSTATS", Kind: Debug, Default: "off", Area: "backend", Note: "=FILE per-pass IR stats"},
	{Name: "MARMOT_IRSTATS_FNS", Kind: Debug, Default: "off", Area: "backend", Note: "function filter for MARMOT_IRSTATS"},
	{Name: "MARMOT_LOOPS_DEBUG", Kind: Debug, Default: "off", Area: "backend", Note: "loop pass debug lines"},
	{Name: "MARMOT_LOOPS_REMARKS", Kind: Debug, Default: "off", Area: "backend", Note: "opt plugin only: loop remarks"},
	{Name: "MARMOT_MEMLOG", Kind: Debug, Default: "off", Area: "backend", Note: "memory and copy counts log"},
	{Name: "MARMOT_PARSE_CHECK", Kind: Debug, Default: "off", Area: "backend", Note: "checks the fast reader against the MLIR parser"},
	{Name: "MARMOT_SPLIT_DUMP", Kind: Debug, Default: "off", Area: "backend", Note: "=DIR dumps split groups"},
	{Name: "MARMOT_TIER0_MIR_BISECT", Kind: Debug, Default: "0-4096", Area: "tier0", Note: "=LO-HI limits MIR to a name-hash range (bisect)"},
	{Name: "MARMOT_TIER0_ALLOCCHECK", Kind: Debug, Default: "off", Area: "tier0", Note: "=1 checks register allocation and stops on the first error"},
	{Name: "MARMOT_TIER0_MOVECHECK", Kind: Debug, Default: "off", Area: "tier0", Note: "=1 checks parallel moves and stops on the first error"},
	{Name: "TIER0_MIR_DUMP", Kind: Debug, Default: "off", Area: "tier0", Note: "prints the MIR of each function"},
	{Name: "TIER0_MIR_STATS", Kind: Debug, Default: "off", Area: "tier0", Note: "prints how many functions MIR covers"},
	{Name: "TIER0_MIR_TIME", Kind: Debug, Default: "off", Area: "tier0", Note: "prints the time of each MIR phase (arm64)"},
	{Name: "TIER0_MIR_WHY", Kind: Debug, Default: "off", Area: "tier0", Note: "prints why a function did not take MIR"},
	{Name: "TIER0_OPSTATS", Kind: Debug, Default: "off", Area: "tier0", Note: "prints operation counts of the tier 0 emitters"},
	{Name: "MARMOT_MAX_JOBS", Kind: Limit, Default: "cores", Area: "driver", Note: "caps parallel jobs (driver and backend)"},
	{Name: "MARMOT_PART_INSTRS", Kind: Limit, Default: "40000", Area: "driver", Note: "part size in SSA instructions"},
	{Name: "MARMOT_SLOTS", Kind: Limit, Default: "0", Area: "driver", Note: "build slots shared across marmot processes"},
	{Name: "MARMOT_SPLIT", Kind: Limit, Default: "20000", Area: "driver", Note: "size of a module split for parallel compile; 0 turns it off"},
	{Name: "MARMOT_TOOL_TIMEOUT", Kind: Limit, Default: "10m (none for marmot-backend)", Area: "driver", Note: "timeout of external tool runs (Go duration)"},
	{Name: "MARMOT_TRACE_PERIOD", Kind: Limit, Default: "1000 ms", Area: "runtime-go", Note: "execution tracer generation length"},
	{Name: "MARMOT_DEADLOCK_SECS", Kind: Limit, Default: "10", Area: "runtime-c", Note: "watchdog period"},
	{Name: "MARMOT_GCPROCS", Kind: Limit, Default: "cores/2, 1..4", Area: "runtime-c", Note: "GC helper workers"},
	{Name: "MARMOT_GCSPIN", Kind: Limit, Default: "4000", Area: "runtime-c", Note: "GC worker idle spins before sleeping"},
	{Name: "MARMOT_MAINSTACKSIZE", Kind: Limit, Default: "8 MiB (1 GiB reservation build)", Area: "runtime-c", Note: "main goroutine stack size"},
	{Name: "MARMOT_STACKSIZE", Kind: Limit, Default: "64 KiB (-target workers 256 KiB; 64 MiB reservation build)", Area: "runtime-c", Note: "goroutine stack size"},
	{Name: "MARMOT_MAX_BODY", Kind: Limit, Default: "1 MiB", Area: "wasm", Note: "-target workers: largest request body (a Worker variable); a larger one gets status 413"},
	{Name: "MARMOT_ADMIT_MB", Kind: Limit, Default: "memory budget", Area: "backend", Note: "admission budget of parse/compile jobs"},
	{Name: "MARMOT_ESCAPE_ROUNDS", Kind: Limit, Default: "16", Area: "backend", Note: "caps whole-program escape rounds"},
	{Name: "MARMOT_MAX_MEM_MB", Kind: Limit, Default: "1/4 RAM, 3072..8192", Area: "backend", Note: "backend memory limit"},
	{Name: "MARMOT_MAX_SECONDS", Kind: Limit, Default: "300 (scaled)", Area: "backend", Note: "backend CPU time limit; 0 none"},
	{Name: "MARMOT_PARSE_THREADS", Kind: Limit, Default: "4", Area: "backend", Note: "caps parse threads per module"},
	{Name: "MARMOT_REPARSE_BC_MB", Kind: Limit, Default: "1/4 budget", Area: "backend", Note: "cap of kept bytecode"},
	{Name: "MARMOT_TIER0_THREADS", Kind: Limit, Default: "job threads", Area: "tier0", Note: "forces N tier0 threads (tests)"},
	{Name: "TIER0_THREADS", Kind: Limit, Default: "1", Area: "tier0", Note: "threads of the tier0-run tool"},
	{Name: "MARMOT_GOCACHE", Kind: Path, Default: "build/cache", Area: "loader", Note: "Go build cache for go commands marmot runs"},
	{Name: "MARMOT_LIBSRC", Kind: Path, Default: "<root>/lib/src", Area: "loader", Note: "runtime and std overlay sources"},
	{Name: "MARMOT_MERGED_GOROOT", Kind: Path, Area: "loader", Note: "prebuilt merged GOROOT (play)"},
	{Name: "MARMOT_INSTALLSTD_FACTS", Kind: Path, Area: "driver", Note: "facts file written by install-std builds"},
	{Name: "MARMOT_ROOT", Kind: Path, Default: "found from executable", Area: "driver", Note: "marmot root"},
	{Name: "MARMOT_WASM_EXEC", Kind: Path, Default: "<root>/lib/wasm/wasm_exec.js", Area: "cmd", Note: "marmot env prints it: the wasm_exec.js for js/wasm programs; not read from the environment"},
	{Name: "MARMOT_SLOTS_DIR", Kind: Path, Default: "/tmp/marmot-slots", Area: "driver", Note: "directory of build slot locks"},
	{Name: "MARMOT_CHECK", Kind: Path, Default: "next to marmot", Area: "cmd", Note: "marmot-check tool"},
	{Name: "MARMOT_GOPLS", Kind: Path, Default: "gopls", Area: "cmd", Note: "gopls command for marmot lsp"},
	{Name: "MARMOT_BIN", Kind: Path, Default: "next to marmot-check", Area: "verify", Note: "marmot command for marmot-check"},
	{Name: "MARMOT_VERIFY_SMT_CACHE", Kind: Path, Default: "<user cache>/marmot/verify-smt", Area: "verify", Note: "SMT result cache dir"},
	{Name: "MARMOT_GPU_CACHE", Kind: Path, Default: "~/.cache/marmot/gpu", Area: "runtime-c", Note: "cubin cache dir; 0 disables"},
	{Name: "MARMOT_WASMDIS", Kind: Path, Default: "wasm-dis", Area: "wasm", Note: "wasm-dis tool (-emit wat)"},
	{Name: "MARMOT_WASMLD", Kind: Path, Default: "wasm-ld", Area: "wasm", Note: "wasm-ld tool"},
	{Name: "MARMOT_WASMOPT", Kind: Path, Default: "wasm-opt", Area: "wasm", Note: "wasm-opt tool"},
	{Name: "MARMOT_SNAPSHOT_RUN", Kind: Config, Area: "driver", Note: "the driver passes it to the init snapshot runner: FILE for the dump"},
	{Name: "MARMOT_SNAPSHOT_CUT", Kind: Config, Area: "driver", Note: "the driver passes it to the init snapshot runner: the package to stop before"},
	{Name: "MARMOT_SNAPSHOT_TRACEFILE", Kind: Config, Area: "runtime", Note: "the driver passes it to the init snapshot runner: FILE for the trace lines"},
	{Name: "MARMOT_SNAPSHOT_TRACE", Kind: Debug, Area: "driver", Note: "set: logs each package's snapshot status and writable targets"},
	{Name: "MARMOT_SNAPSHOT_KEEP", Kind: Debug, Area: "driver", Note: "=1 keeps the first and second link (OUT.b0, OUT.b1)"},
	{Name: "MARMOT_SNAPSHOT_CUTPKG", Kind: Debug, Area: "runtime", Note: "PKG: the runner cuts the snapshot before this package (test hook)"},
	{Name: "MARMOT_SNAPSHOT_SURVEY", Kind: Debug, Area: "runtime", Note: "FILE: the runner lists every snapshot blocker per package and keeps no snapshot"},
	{Name: "MARMOT_SNAPSHOT_GRAPH", Kind: Debug, Area: "runtime", Note: "FILE: with MARMOT_SNAPSHOT_SURVEY, the runner writes which package inits read or write the state of which others (linux/amd64)"},
}
