package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// wasmTool finds a wasm tool: $env, beside marmot's clang, Homebrew's lld
// (wasm-ld), or PATH.
func wasmTool(name, env string) string {
	if p := os.Getenv(env); p != "" {
		return p
	}
	for _, p := range []string{llvmTool(name), "/opt/homebrew/opt/lld@22/bin/" + name, "/usr/local/opt/lld@22/bin/" + name} {
		if fileExists(p) {
			return p
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

// asyncifyFlags is wasm-opt's Asyncify pass as the runtime expects it
// (runtime/core/Makefile ASYNCIFY_FLAGS): goroutines switch by unwinding
// through asyncify.start_unwind, and ctx_run, which drives the switch, is
// left out of the rewrite. Asyncify runs before any optimization.
var asyncifyFlags = []string{"--asyncify", "--pass-arg=asyncify-imports@asyncify.start_unwind", "--pass-arg=asyncify-removelist@ctx_run"}

// asyncifyFlagsFor is asyncifyFlags for a program that the host enters
// through exports (//go:wasmexport, -buildmode=c-shared): ctx_run_host,
// the loop that runs Go for an exported call, is the base of the switches
// too and stays out of the rewrite.
func asyncifyFlagsFor(exports bool) []string {
	if !exports {
		return asyncifyFlags
	}
	return asyncifyRemove(asyncifyFlags, "ctx_run_host")
}

// asyncifyRemove is flags (asyncifyFlags or asyncifyFlagsFor) with name
// kept out of the rewrite too.
func asyncifyRemove(flags []string, name string) []string {
	f := slices.Clone(flags)
	f[len(f)-1] += "," + name
	return f
}

// stackOverflowLinked reports whether the link map of a module lists
// rt_stack_overflow, the call of the stack limit checks (the backend's
// WasmStackCheck.cpp). Asyncify must not rewrite it: it runs below the
// stack limit and leaves that stack before anything else, and treating it
// as a function that may switch would rewrite every function with a check.
// A program without checks does not link it, and the pass warns about a
// name that matches no function.
func stackOverflowLinked(linkMap string) bool {
	b, err := os.ReadFile(linkMap)
	return err == nil && regexp.MustCompile(`(?m)\srt_stack_overflow$`).Match(b)
}

// wasmKeep lists the exports that stay in the module: the entry
// (_initialize for a reactor, else _start), the memory and the
// //go:wasmexport names.
func wasmKeep(reactor bool, exports []string) []string {
	entry := "_start"
	if reactor {
		entry = "_initialize"
	}
	return append([]string{entry, "memory"}, exports...)
}

// linkWasm links a wasip1/wasm program: wasm-ld (the runtime has _start),
// then wasm-opt's Asyncify, then wasm-opt's optimizer at -O 2 (-O2) and in
// -release (-Oz). Names stay in the module except with -s.
func (b *build) linkWasm(objs []string, rt, out string) error {
	ld := wasmTool("wasm-ld", "MARMOT_WASMLD")
	opt := wasmTool("wasm-opt", "MARMOT_WASMOPT")
	switch {
	case ld == "":
		return fmt.Errorf("-target wasip1/wasm needs wasm-ld (LLVM's lld: brew install lld@22, or set MARMOT_WASMLD)")
	case opt == "":
		return fmt.Errorf("-target wasip1/wasm needs wasm-opt (binaryen: brew install binaryen, or set MARMOT_WASMOPT)")
	}
	raw := filepath.Join(b.work, "link.wasm")
	linkMap := filepath.Join(b.work, "link.map")
	args := []string{"-o", raw, "--Map=" + linkMap}
	reactor := reactorMode(b.cfg.BuildMode)
	if reactor {
		// A WASI reactor: _initialize (the runtime and the package
		// initializers) in place of _start.
		args = append(args, "--no-entry", "--export=_initialize")
	}
	objs, err := b.pruneMethods(objs)
	if err != nil {
		return err
	}
	args = append(args, objs...)
	args = append(args, rt)
	// A js/wasm test binary always gets them: package testing needs
	// runtime.Callers, and its host (lib/wasm/wasm_exec_node.js) serves them.
	hostCallers := os.Getenv("MARMOT_WASM_HOSTCALLERS") == "1" || b.jsTestCallers()
	// MARMOT_WASM_FRAMES: the module keeps a frame chain (the backend's
	// WasmFrames.cpp) and wasm-frames.o serves frames and the pc table from
	// it on any host, in place of the host's imports.
	if wasmFrames() {
		hostCallers = false
		fr := b.rtLib("wasm-frames.o")
		if !fileExists(fr) {
			return fmt.Errorf("MARMOT_WASM_FRAMES needs %s (the runtime build for wasip1/wasm)", fr)
		}
		// The goroutine switch keeps each goroutine's frame stack top
		// (wasm-frames.o defines the wrappers). The runtime archive defines
		// both functions in every mode (-release modules hold runtime
		// bodies only for inlining), so --wrap reaches every call.
		args = append(args, fr, "--wrap=rt_ctx_switch", "--wrap=rt_ctx_init_wasm")
	}
	if hostCallers {
		// The host's stack and pc table imports (marmot.callers,
		// marmot.pcln) for tracebacks: only hosts that provide them (the
		// playground) ask for this.
		cl := b.rtLib("wasm-callers.o")
		if !fileExists(cl) {
			return fmt.Errorf("MARMOT_WASM_HOSTCALLERS=1 needs %s (the runtime build for wasip1/wasm)", cl)
		}
		args = append(args, cl)
	}
	if err := b.run(ld, args...); err != nil {
		return err
	}
	if err := b.linkTypeLinks(ld, args, objs, linkMap); err != nil {
		return err
	}
	if err := writeRodataBounds(raw); err != nil {
		return err
	}
	exports, err := linkedExports(raw)
	if err != nil {
		return err
	}
	// The pc table comes from the final module (wasm-opt leaves the DWARF
	// stale): functions from its code and name sections, lines through
	// source maps. marmot-pcln writes a map of the linked module from its
	// DWARF, wasm-opt carries it through its passes, and marmot-pcln reads
	// the lines of the final code from the map wasm-opt writes.
	pcln := hostCallers && !b.cfg.Strip && fileExists(b.pclnTool())
	var inMap, outMap string
	if pcln {
		inMap, outMap = filepath.Join(b.work, "link.map"), filepath.Join(b.work, "final.map")
		if err := b.run(b.pclnTool(), "-emit-source-map", inMap, raw); err != nil {
			b.logf("pcln: %v (table without lines)", err)
			inMap, outMap = "", ""
		}
	}
	aflags := asyncifyFlagsFor(reactor || len(exports) > 0)
	if stackOverflowLinked(linkMap) {
		aflags = asyncifyRemove(aflags, "rt_stack_overflow")
	}
	oargs := append([]string{raw, "-o", out}, aflags...)
	switch {
	case b.cfg.Release:
		oargs = append(oargs, "-Oz")
	case b.cfg.OptLevel != "" && b.cfg.OptLevel != "0":
		oargs = append(oargs, "-O2")
	}
	if os.Getenv("MARMOT_WASM_EXNREF") != "0" {
		// The standard exception handling (exnref): wasmtime, wazero and
		// the WASI runtimes take only it, node and workerd take both.
		// MARMOT_WASM_EXNREF=0 keeps the legacy try instructions for older
		// hosts. The backend and Asyncify work on the legacy form, so the
		// translation comes last, and -Oz again in -release (it saves a
		// little more on the new form).
		oargs = append(oargs, "--enable-reference-types", "--enable-exception-handling", "--translate-to-exnref")
		if b.cfg.Release {
			oargs = append(oargs, "-Oz")
		}
	}
	oargs = append(oargs, "-g") // names stay until clean, which -s strips
	if inMap != "" {
		oargs = append(oargs, "--input-source-map", inMap, "--output-source-map", outMap)
	}
	if err := b.run(opt, oargs...); err != nil {
		return err
	}
	var tbl []byte
	if pcln {
		p := filepath.Join(b.work, "pcln.bin")
		if err := b.run(b.pclnTool(), wasmPclnArgs(b.pclnArgs(p), outMap, out)...); err != nil {
			b.logf("pcln: %v (no table)", err)
		} else if tbl, err = os.ReadFile(p); err != nil {
			return err
		}
	}
	if err := cleanWasm(out, b.cfg.Strip, wasmStripDWARF(b.cfg.BuildMode), b.cfg.Release, wasmKeep(reactor, exports)); err != nil {
		return err
	}
	if tbl == nil {
		return nil
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return err
	}
	if data, err = wasmfile.AppendPcln(data, tbl); err != nil {
		return fmt.Errorf("%s: %v", out, err)
	}
	return os.WriteFile(out, data, 0o755)
}

// writeRodataBounds writes the bounds of .rodata into the runtime's record
// (os_wasi.c rt_wasmlayout) in the module wasm-ld wrote, so the collector
// does not scan constant data for heap addresses. It runs before wasm-opt,
// which may split data segments and drop their names but keeps their bytes.
func writeRodataBounds(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	ok, err := wasmfile.RodataBounds(data)
	if err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	if !ok {
		return nil
	}
	return os.WriteFile(path, data, 0o644)
}

// wasmStripDWARF reports whether the final module drops its DWARF sections.
// Every mode drops them: gc writes none for wasm, and they were 1.9 MB of the
// 6.7 MB -O 2 Bubble Tea module. MARMOT_WASM_DWARF=1 keeps them for a wasm
// debugger, except in a Worker or a page, which have no use for them. The
// names stay for tracebacks (-s drops them too), and the pc table is made from
// the source map before this step.
func wasmStripDWARF(buildMode string) bool {
	return buildMode == "workers" || buildMode == "web" || os.Getenv("MARMOT_WASM_DWARF") != "1"
}

// wasmSmall reports whether a wasm build trades runtime output for size
// (MARMOT_WASM_SMALL=1, build tag marmot_small): fatal panics print the
// plain trace without its frames, with no human or JSON report, and print,
// println and panic values print floats in gc's fixed form up to Go 1.25
// (+1.500000e+000). The runtime files under the tag are
// panicreport_small.go, traceback_small.go and printfloat_small.go.
func wasmSmall(goarch string) bool {
	return goarch == "wasm" && os.Getenv("MARMOT_WASM_SMALL") == "1"
}

// linkedExports lists the functions that wasm-ld exported from the module at
// path besides the entry: the //go:wasmexport wrappers, which carry their
// export names (wasm-export-name). The linked module is the one list that
// also holds the exports of packages compiled in an earlier build and taken
// from the cache, whose functions have no SSA bodies in this one.
func linkedExports(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	ss, err := wasmfile.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %v", path, err)
	}
	var names []string
	for _, s := range ss {
		if s.ID != wasmfile.SecExport {
			continue
		}
		es, err := wasmfile.Exports(s.Data)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", path, err)
		}
		for _, e := range es {
			if e.Kind == 0 && e.Name != "_start" && e.Name != "_initialize" {
				names = append(names, e.Name)
			}
		}
	}
	slices.Sort(names)
	return names, nil
}

// wasmPclnArgs is the marmot-pcln command line for the table of the final
// module, with the lines of its source map when there is one.
func wasmPclnArgs(tableArgs []string, srcMap, module string) []string {
	a := []string{"-wasm-final"}
	if srcMap != "" {
		a = append(a, "-source-map", srcMap)
	}
	return append(append(a, tableArgs...), module)
}

// cleanWasm rewrites the linked module: only the names in keep stay
// exported (Asyncify exports its own control functions, which the runtime
// calls inside the module), a producers section names marmot, and -s drops
// the names section. -release drops only the data segment names: the link
// has read them already (writeRodataBounds), and the function names stay for
// traps and profiles.
func cleanWasm(path string, strip, stripDWARF, stripDataNames bool, keep []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data, err = wasmfile.Clean(data, wasmfile.Options{
		Keep:           keep,
		StripNames:     strip,
		StripDWARF:     stripDWARF,
		StripDataNames: stripDataNames,
		Producers:      [][2]string{{"marmot", "devel"}},
		Features:       wasmfile.RuntimeFeatures,
	})
	if err != nil {
		return fmt.Errorf("%s: %v", path, err)
	}
	return os.WriteFile(path, data, 0o755)
}

// buildWat implements -emit wat: the program linked as for -emit exe, then
// printed as WebAssembly text (binaryen's wasm-dis), for /play and reading.
func buildWat(cfg Config) (string, error) {
	if _, arch, _ := strings.Cut(cfg.Target, "/"); arch != "wasm" {
		return "", fmt.Errorf("-emit wat needs -target wasip1/wasm")
	}
	dis := wasmTool("wasm-dis", "MARMOT_WASMDIS")
	if dis == "" {
		return "", fmt.Errorf("-emit wat needs wasm-dis (binaryen: brew install binaryen, or set MARMOT_WASMDIS)")
	}
	tmp, err := os.MkdirTemp("", "marmot-wat-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	out := cfg.Output
	cfg.Emit, cfg.Output = "exe", filepath.Join(tmp, "prog.wasm")
	wasm, err := Build(cfg)
	if err != nil {
		return "", err
	}
	if out == "" {
		out = strings.TrimSuffix(filepath.Base(cfg.Dir), "/") + ".wat"
		if cfg.Dir == "" || cfg.Dir == "." {
			wd, _ := os.Getwd()
			out = filepath.Base(wd) + ".wat"
		}
	}
	if b, err := exec.Command(dis, wasm, "-o", out).CombinedOutput(); err != nil {
		return "", fmt.Errorf("wasm-dis: %v: %s", err, b)
	}
	return out, nil
}

// partModules numbers the module of each object: the groups the backend
// split a module into (listed in OUT.parts, OUT first; expandParts) share
// the number of OUT, and every other object has its own. Only one group of
// a module keeps the module's facts (wasmfile.PruneMethods).
func partModules(objs []string) []int {
	mod := make([]int, len(objs))
	at := map[string]int{}
	for i, o := range objs {
		mod[i] = i
		at[o] = i
	}
	for i, o := range objs {
		data, err := os.ReadFile(o + ".parts")
		if err != nil {
			continue
		}
		for l := range strings.SplitSeq(string(data), "\n") {
			if j, ok := at[strings.TrimSpace(l)]; ok {
				mod[j] = i
			}
		}
	}
	return mod
}

// pruneMethods cuts, with MARMOT_PRUNE_METHODS=1, the method table and
// itab entries of methods that no object calls through an interface
// (wasmfile.PruneMethods), so wasm-ld drops their code as in a
// whole-program build. It returns the objects to link: rewritten copies
// under the build's work directory, or objs unchanged when the switch is
// off, an object is not a plain object file, or the pass cannot decide
// (verbose builds say why).
func (b *build) pruneMethods(objs []string) ([]string, error) {
	if os.Getenv("MARMOT_PRUNE_METHODS") != "1" {
		return objs, nil
	}
	data := make([][]byte, len(objs))
	for i, o := range objs {
		if filepath.Ext(o) != ".o" {
			b.logf("prune methods: skipped: %s is not an object file", filepath.Base(o))
			return objs, nil
		}
		d, err := os.ReadFile(o)
		if err != nil {
			return nil, err
		}
		data[i] = d
	}
	out, st, err := wasmfile.PruneMethods(data, partModules(objs))
	if err != nil {
		return nil, err
	}
	if st.Skip != "" {
		if st.Obj >= 0 {
			st.Skip = filepath.Base(objs[st.Obj]) + ": " + st.Skip
		}
		b.logf("prune methods: skipped: %s", st.Skip)
		return objs, nil
	}
	b.logf("prune methods: %d entries cut, %d methods without a table entry", st.Entries, st.DeadFuncs)
	dir := filepath.Join(b.work, "prune")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	res := slices.Clone(objs)
	for i := range out {
		if len(out[i]) > 0 && len(data[i]) > 0 && &out[i][0] == &data[i][0] {
			continue // unchanged
		}
		p := filepath.Join(dir, fmt.Sprintf("%d.o", i))
		if err := os.WriteFile(p, out[i], 0o644); err != nil {
			return nil, err
		}
		res[i] = p
	}
	return res, nil
}

// linkTypeLinks gives reflect its type link table on wasm. ELF and Mach-O
// links keep a marmot_tlinks entry only while its descriptor is live
// (SHF_LINK_ORDER, live_support); wasm-ld has no such rule and drops every
// entry, so SliceOf and the like built new descriptors, not identical to
// the static ones. When the first link kept rt_typelinks (reflect looks
// types up), this takes the entries that codegen wrote into the objects,
// keeps those whose descriptor the first link kept (the link map), writes
// them as a retained marmot_tlinks segment (wasmfile.TypeLinkObject), and
// links again with it. So no code or data stays alive that the first link
// dropped.
func (b *build) linkTypeLinks(ld string, args, objs []string, linkMap string) error {
	syms, err := typeLinkSyms(linkMap, objs)
	if err != nil || len(syms) == 0 {
		return err
	}
	obj := filepath.Join(b.work, "tlinks.o")
	if err := os.WriteFile(obj, wasmfile.TypeLinkObject(syms), 0o644); err != nil {
		return err
	}
	return b.run(ld, append(slices.Clip(args), obj)...)
}

// typeLinkSyms returns, sorted, the type link entries of objs whose
// descriptors are live in the wasm-ld link map, or none when rt_typelinks
// is not live.
func typeLinkSyms(linkMap string, objs []string) ([]string, error) {
	live, err := liveSyms(linkMap)
	if err != nil || !live["rt_typelinks"] {
		return nil, err
	}
	seen := map[string]bool{}
	var syms []string
	for _, o := range objs {
		data, err := os.ReadFile(o)
		if err != nil {
			return nil, err
		}
		ts, err := wasmfile.TypeLinkTargets(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", o, err)
		}
		for _, s := range ts {
			if live[s] && !seen[s] {
				seen[s] = true
				syms = append(syms, s)
			}
		}
	}
	slices.Sort(syms)
	return syms, nil
}

// liveSyms reads a wasm-ld link map: the symbols in the output. Symbol
// lines have no input file ("file:(section)"); the name, which may hold
// spaces, follows the Addr, Off and Size columns.
func liveSyms(linkMap string) (map[string]bool, error) {
	data, err := os.ReadFile(linkMap)
	if err != nil {
		return nil, err
	}
	live := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		if len(strings.Fields(line)) < 4 || strings.Contains(line, ":(") {
			continue
		}
		rest := line
		for range 3 {
			rest = strings.TrimLeft(rest, " \t")
			rest = rest[strings.IndexAny(rest+" ", " \t"):]
		}
		live[strings.TrimSpace(rest)] = true
	}
	return live, nil
}
