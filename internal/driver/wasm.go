package driver

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
	f := slices.Clone(asyncifyFlags)
	f[len(f)-1] += ",ctx_run_host"
	return f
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
	args := []string{"-o", raw}
	reactor := b.cfg.BuildMode == "c-shared" || b.cfg.BuildMode == "workers"
	if reactor {
		// A WASI reactor: _initialize (the runtime and the package
		// initializers) in place of _start.
		args = append(args, "--no-entry", "--export=_initialize")
	}
	args = append(args, objs...)
	args = append(args, rt)
	hostCallers := os.Getenv("MARMOT_WASM_HOSTCALLERS") == "1"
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
	oargs := append([]string{raw, "-o", out}, asyncifyFlagsFor(reactor || len(exports) > 0)...)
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
	if err := cleanWasm(out, b.cfg.Strip, wasmStripDWARF(b.cfg.BuildMode, b.cfg.Release), wasmKeep(reactor, exports)); err != nil {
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

// wasmStripDWARF reports whether the final module drops its DWARF sections.
// A Worker has no use for them (2.9 MB of an 8 MB hello), and -release drops
// them unless MARMOT_WASM_DWARF=1 (a third of a release hello). The names
// stay for tracebacks (-s drops them too), and the pc table is made from the
// source map before this step.
func wasmStripDWARF(buildMode string, release bool) bool {
	return buildMode == "workers" || release && os.Getenv("MARMOT_WASM_DWARF") != "1"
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
// the names section.
func cleanWasm(path string, strip, stripDWARF bool, keep []string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	data, err = wasmfile.Clean(data, wasmfile.Options{
		Keep:       keep,
		StripNames: strip,
		StripDWARF: stripDWARF,
		Producers:  [][2]string{{"marmot", "devel"}},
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
