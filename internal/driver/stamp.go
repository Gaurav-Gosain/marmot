package driver

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
	"github.com/Gaurav-Gosain/marmot/internal/loader"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"golang.org/x/tools/go/packages"
	"golang.org/x/tools/go/ssa"
)

// Up-to-date check for unchanged rebuilds. The stamp hashes everything a
// build reads except its source files: the marmot, backend and runtime
// core binaries, the flags, the environment and the go list that the load
// runs. The source files are in a manifest that the build writes from its
// own load (upfiles.go), so the files checked are the files compiled. When
// a previous build with the same stamp has a manifest whose files are all
// unchanged, its cached executable is copied and nothing else runs.

func fileSig(h interface{ Write([]byte) (int, error) }, path string) {
	if fi, err := os.Stat(path); err == nil {
		fmt.Fprintf(h, "%s %d %d\n", path, fi.Size(), fi.ModTime().UnixNano())
	} else {
		fmt.Fprintf(h, "%s missing\n", path)
	}
}

// fileSigRacy is fileSig, plus the contents of a file changed less than
// upRacy ago: an edit in the same clock tick as this read keeps the size
// and the modification time, and the cached module of the old text would
// be used.
func fileSigRacy(h interface{ Write([]byte) (int, error) }, path string) {
	fi, err := os.Stat(path)
	if err != nil {
		fmt.Fprintf(h, "%s missing\n", path)
		return
	}
	fmt.Fprintf(h, "%s %d %d\n", path, fi.Size(), fi.ModTime().UnixNano())
	if time.Since(fi.ModTime()) < upRacy {
		if s, err := upHash(path); err == nil {
			fmt.Fprintf(h, "contents %s\n", s)
		}
	}
}

// buildStamp returns the stamp of a build, or "" if it cannot be computed.
func (b *build) buildStamp(goos, goarch string) string {
	lcfg := loader.Config{
		Dir: b.cfg.Dir, Root: b.cfg.Root, Tags: b.loaderTags(), GOOS: b.srcGOOS(), GOARCH: goarch, Patterns: b.cfg.Patterns,
		ModFlag: b.cfg.ModFlag, Overlay: b.cfg.Overlay, HostPackages: b.hostPackages(), CC: llvmTool("clang"), CCFlags: b.cgoLoaderFlags(),
	}
	// -mcpu=native: the code depends on the machine that builds it, which
	// the stamp does not see, so such a build never reuses an executable.
	if cpu, _ := backendFlag("mcpu"); cpu == "native" {
		return ""
	}
	// A response file: its options are not in the stamp (run1 rejects it
	// before this; the check here keeps any other caller from reuse).
	if checkBackendFlags() != nil {
		return ""
	}
	vcsKey := func() string { return "" }
	switch {
	case b.vcsEarly != nil:
		vcsKey = b.vcsEarly // started at the top of run1 (startVCSKey)
	case buildInfoOn():
		vcsKey = b.stampVCSStart() // git status runs while the inputs are hashed (vcsfast.go)
	}
	// No go list: the go list signature covers the environment, the flags,
	// the patterns and the overlays; go.mod and the source files are in
	// the manifest.
	goroot, listSig, mods, err := loader.StampKey(lcfg)
	if err != nil {
		return ""
	}
	b.upMods = mods
	h := sha256.New()
	fmt.Fprintf(h, "list %s\n", listSig)
	// Every overlay by contents: the go list signature misses those that
	// setup keeps out of go list (files beneath GOMODCACHE).
	over := make([]string, 0, len(b.cfg.Overlay))
	for f := range b.cfg.Overlay {
		over = append(over, f)
	}
	sort.Strings(over)
	for _, f := range over {
		s := sha256.Sum256(b.cfg.Overlay[f])
		fmt.Fprintf(h, "%s overlay %x\n", f, s[:16])
	}
	// The C side of cgo packages: the compiler and the flags that are not
	// in the go list's environment.
	fileSig(h, llvmTool("clang"))
	fmt.Fprintf(h, "ccflags %q\n", b.cgoLoaderFlags())
	for _, k := range []string{"CC", "CXX", "PKG_CONFIG", "PKG_CONFIG_PATH", "PKG_CONFIG_LIBDIR", "PKG_CONFIG_SYSROOT_DIR"} {
		fmt.Fprintf(h, "%s=%s\n", k, os.Getenv(k))
	}
	fmt.Fprintf(h, "stamp v1\n%s\n%s/%s\n%s %s %s %s %v tier0=%v\n%v\n", goroot, goos, goarch, b.cfg.OptLevel, b.cfg.Emit, b.cfg.Dialect, b.cfg.GC, b.cfg.Release, b.tier0(), b.cfg.Tags)
	if exe, err := os.Executable(); err == nil {
		fileSig(h, exe)
	}
	fileSig(h, filepath.Join(b.cfg.Root, "build", "bin", "marmot-backend"))
	fileSig(h, filepath.Join(b.cfg.Root, "build", "bin", "marmot-pcln"))
	// The build info's version control state and settings (buildinfo.go):
	// a new commit changes no source file but must not reuse the old
	// executable.
	if buildInfoOn() {
		fmt.Fprintf(h, "%s buildvcs=%s trimpath=%v buildmode=%s\n", vcsKey(), b.buildVCS(), b.cfg.TrimPath, b.cfg.BuildMode)
	}
	for _, k := range []string{"CGO_ENABLED", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_LDFLAGS", "GOEXPERIMENT", "GOAMD64", "GOARM64"} {
		fmt.Fprintf(h, "%s=%s\n", k, os.Getenv(k))
	}
	if goos == "linux" && !b.cross() && !b.cfg.Static {
		fmt.Fprintln(h, linkerStamp())
	}
	fileSig(h, b.rtLib("librtcore.a"))
	fileSig(h, b.rtLib("rtcore.bc"))
	// Tier 1: the manifest has the round whose -O2 objects the executable
	// links (relink.go). A build without tier 1 shares no executable with
	// those.
	if b.tier1() {
		fmt.Fprintln(h, "tier1")
	}
	for _, k := range []string{"MARMOT_LIBSRC", "MARMOT_NO_BACKEND", "MARMOT_DIALECT", "MARMOT_KEEP_SYMBOLS", "MARMOT_LINKMAP", "MARMOT_WPO", "MARMOT_SPEC", "MARMOT_BACKEND_FLAGS", "MARMOT_PCLN_VERSION", "MARMOT_DWARF", "MARMOT_ESCAPE_ROUNDS", "GOAMD64"} {
		fmt.Fprintf(h, "%s=%s\n", k, os.Getenv(k))
	}
	// Only when set: stamps of builds that leave it alone stay as they were.
	if v := os.Getenv("MACOSX_DEPLOYMENT_TARGET"); v != "" { // each object records it
		fmt.Fprintf(h, "MACOSX_DEPLOYMENT_TARGET=%s\n", v)
	}
	if v := os.Getenv("MARMOT_BRANCH_ALIGN"); v != "" {
		fmt.Fprintf(h, "MARMOT_BRANCH_ALIGN=%s\n", v)
	}
	if v := os.Getenv("MARMOT_WASM_SIMD"); v != "" {
		fmt.Fprintf(h, "MARMOT_WASM_SIMD=%s\n", v)
	}
	if v := os.Getenv("MARMOT_LOOPNF_ALIGN"); v != "" {
		fmt.Fprintf(h, "MARMOT_LOOPNF_ALIGN=%s\n", v)
	}
	if wasmSmall(goarch) { // the runtime files differ; the line also marks the stamp
		fmt.Fprintf(h, "MARMOT_WASM_SMALL=1\n")
	}
	if v := os.Getenv("MARMOT_LAYOUT_PAD"); v != "" && v != "0" { // layoutpad.go: the link differs
		fmt.Fprintf(h, "MARMOT_LAYOUT_PAD=%s\n", v)
	}
	for _, k := range []string{"MARMOT_REPARSE_NOVERIFY", "MARMOT_REPARSE_NOFAST"} {
		if v := os.Getenv(k); v != "" && v != "0" {
			fmt.Fprintf(h, "%s=%s\n", k, v)
		}
	}
	writeNoFlags(h)
	b.writeXDefs(h)
	fmt.Fprintf(h, "pgo-gen=%v strip=%v static=%v %s trace=%s trimpath=%v buildmode=%s\n", b.cfg.PGOGen, b.cfg.Strip, b.cfg.Static, os.Getenv("MARMOT_STRIP"), b.cfg.Trace, b.cfg.TrimPath, b.cfg.BuildMode)
	if goos == "linux" { // the PIE arguments of the link this build makes (-no-pie, relrOK)
		fmt.Fprintf(h, "pie=%q\n", b.pieArgs(b.pieTarget()))
	}
	if b.cfg.GPU != "" { // only then: stamps of builds without -gpu stay as they were
		fmt.Fprintf(h, "gpu=%s\n", b.cfg.GPU)
		if b.gpuStrict() {
			fmt.Fprintf(h, "gpu-strict\n")
		}
		if p := b.gpuLibdevice(); p != "" { // only -gpu=fast builds
			fmt.Fprintf(h, "gpu-libdevice\n")
			fileSig(h, p)
		}
	}
	if b.cfg.PGO != "" {
		fileSig(h, b.cfg.PGO)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

func stampExe(root, stamp string) string {
	return filepath.Join(root, "build", "cache", "exe-"+stamp)
}

// upToDate copies the executable of a previous identical build to out, or
// to the default name of that build when out is "". It returns the path.
func (b *build) upToDate(stamp, out string) (string, bool) {
	if stamp == "" || b.cfg.NoCache || b.cfg.Emit != "exe" || b.cfg.Work || b.cross() {
		return "", false
	}
	cached := stampExe(b.cfg.Root, stamp)
	m, ok := readUpManifest(cached + ".files")
	if !ok || !fileExists(cached) {
		return "", false
	}
	if out == "" {
		out = m.Name
	}
	if why := m.changed(out); why != "" {
		b.logf("rebuild: %s", why) // not "up to date": tools read that text as a hit
		return "", false
	}
	// Tier 1: the runner touches its epoch file when it has cached new -O2
	// objects. The next executable links them (steady state: 57 MB instead
	// of 157 MB for tuios on linux/amd64).
	newer := b.epoch != "" && m.Epoch != b.epoch
	if newer && !b.canRelink() {
		b.logf("rebuild: background tier 1 has new objects")
		return "", false
	}
	touch(cached)
	touch(cached + ".files")
	// Check the copy, not the entry: another build may replace the entry
	// between a check and the copy. The manifest names the check of its
	// own executable, so an executable of another build with this stamp
	// (other files) is a miss too, as is a damaged entry: the build links
	// again and overwrites out.
	if copyExe(cached, out) != nil || !rootdir.MatchesCheckValue(out, m.Exe) {
		return "", false
	}
	if newer {
		b.startRelink()
	}
	return out, true
}

// saveStamp records out as the result of the build with this stamp. name is
// the output of this build when it is given none.
func (b *build) saveStamp(stamp, out, name string) {
	if stamp == "" || b.cfg.NoCache || b.cfg.Emit != "exe" || b.cross() {
		return
	}
	// A temporary name of this process's own: two builds copying to one
	// name could rename a half written executable into the cache.
	cached := stampExe(b.cfg.Root, stamp)
	tmp := fmt.Sprintf("%s.%d.tmp", cached, os.Getpid())
	if err := copyExe(out, tmp); err != nil {
		b.logf("executable cache: %v", err)
		_ = os.Remove(tmp) // best effort: the temp file of a failed copy
	} else if ck, err := rootdir.FileCheck(tmp); err != nil {
		b.logf("executable cache: %v", err)
		_ = os.Remove(tmp) // as above
	} else if err := os.Rename(tmp, cached); err != nil {
		b.logf("executable cache: %v", err)
		_ = os.Remove(tmp) // as above
	} else if err := rootdir.WriteCheck(cached, ck); err != nil {
		b.logf("executable cache: %v", err) // the entry reads as a miss
	} else if err := b.writeUpManifest(cached+".files", ck, name, out); err != nil {
		b.logf("executable cache: %v", err) // no manifest: the next build is a miss
	}
}

// copyExe copies an executable, as a clone where the file system has them
// (a 43 MB copy took 11 to 15 ms of every build on macOS, a clone 0.2 ms).
func copyExe(src, dst string) error {
	tmp := dst
	if !strings.HasSuffix(dst, ".tmp") {
		tmp = dst + ".marmot-tmp"
	}
	_ = os.Remove(tmp) // a leftover of a killed build; clonefile needs a new name
	if cloneFile(src, tmp) != nil {
		// Let the kernel copy between files when possible. In particular,
		// an executable cache hit need not allocate the executable on the heap.
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }() // read only
		out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, in)
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	if tmp == dst {
		return nil
	}
	return os.Rename(tmp, dst)
}

// packageKeys computes, per package, a key over everything its module
// depends on: its source files, its dependencies' keys, the whole-program
// facts codegen uses (codegen.Program.PackageKey), the flags and the
// marmot binary. "" means the package is not cacheable.
func (b *build) packageKeys(lp *loader.Program, cg *codegen.Program, pkgs []*ssa.Package) []string {
	byPath := map[string]*packages.Package{}
	for _, p := range lp.All {
		byPath[p.PkgPath] = p
	}
	out := make([]string, len(pkgs))
	for i, sp := range pkgs {
		p := byPath[sp.Pkg.Path()]
		if p == nil || sp.Pkg.Path() == "command-line-arguments" {
			continue // file arguments: the overlay import file is not on disk
		}
		if b.incr {
			if ip := lp.Incremental[p.PkgPath]; apiKeys && ip != nil && ip.ModBase != "" {
				out[i] = b.moduleKey(ip.ModBase)
			} else {
				out[i] = b.moduleKeyFromSource(p)
			}
			out[i] = b.userPartKey(p, out[i])
			continue
		}
		h := sha256.New()
		fmt.Fprintf(h, "%s\n%s\n", b.srcKey(p), cg.PackageKey(sp))
		out[i] = hex.EncodeToString(h.Sum(nil))[:32]
	}
	return out
}

// apiKeys selects the module keys of incremental builds: by default a
// module is keyed by its dependencies' API (moduleKey), so a body edit in
// a dependency rebuilds only that dependency's module. MARMOT_API_KEYS=0
// keys by their source instead (moduleKeyFromSource).
var apiKeys = os.Getenv("MARMOT_API_KEYS") != "0"

// moduleKey is the key of a package's module in an incremental build,
// where no whole-program facts enter a module: the flags and the marmot
// binary, and the loader's ModBase of the package (its files, its imports'
// API and facts, its generic dependencies' source). Separate compilation
// makes a module depend on nothing else (codegen's sameUnit).
func (b *build) moduleKey(base string) string {
	b.keyMu.Lock()
	b.initKeyBase()
	kb := b.keyBase
	b.keyMu.Unlock()
	h := sha256.New()
	fmt.Fprintf(h, "%s\nseparate v2 %s\n%s\n", kb, b.progFlags, base)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// moduleKeyFromSource keys p's module by the source of p and of all its
// dependencies, for a package the loader gave no ModBase.
func (b *build) moduleKeyFromSource(p *packages.Package) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\nseparate %s\n", b.srcKey(p), b.progFlags)
	return hex.EncodeToString(h.Sum(nil))[:32]
}

// srcKey hashes the source files of p and, through their keys, of its
// dependencies, with the flags and the marmot binary.
func (b *build) srcKey(p *packages.Package) string {
	b.keyMu.Lock()
	defer b.keyMu.Unlock()
	b.initKeyBase()
	return b.srcKeyLocked(p)
}

// initKeyBase sets keyBase, the hash of the flags and the marmot binary
// that every package key starts from. Called with keyMu held.
func (b *build) initKeyBase() {
	if b.keyMemo == nil {
		b.keyMemo = map[string]string{}
		exeSig := sha256.New()
		if exe, err := os.Executable(); err == nil {
			fileSig(exeSig, exe)
		}
		fmt.Fprintf(exeSig, "%s %s %s %s %v tier0=%v %s/%s trimpath=%v\n", b.cfg.OptLevel, b.cfg.Emit, b.cfg.Dialect, b.cfg.GC, b.cfg.Release, b.tier0(), b.goos, b.goarch, b.cfg.TrimPath)
		// A module from a stripped build lacks the fragment filename check.
		if b.pclnFrags() {
			fmt.Fprintln(exeSig, "pcln-frags")
		}
		if b.cfg.GPU != "" {
			fmt.Fprintf(exeSig, "gpu=%s\n", b.cfg.GPU)
			if b.gpuStrict() {
				fmt.Fprintf(exeSig, "gpu-strict\n")
			}
			if p := b.gpuLibdevice(); p != "" { // only -gpu=fast builds
				fmt.Fprintf(exeSig, "gpu-libdevice\n")
				fileSig(exeSig, p)
			}
		}
		if b.cfg.Race {
			// Only race builds add to the line, so other keys stay as they were.
			fmt.Fprintf(exeSig, "race\n")
		}
		for _, k := range []string{"MARMOT_LIBSRC", "MARMOT_DIALECT", "MARMOT_SPEC"} {
			fmt.Fprintf(exeSig, "%s=%s\n", k, os.Getenv(k))
		}
		writeNoFlags(exeSig)
		b.writeXDefs(exeSig)
		b.writeToolIDs(exeSig)
		b.keyBase = hex.EncodeToString(exeSig.Sum(nil))
	}
}

func (b *build) srcKeyLocked(p *packages.Package) string {
	if k, ok := b.keyMemo[p.PkgPath]; ok {
		return k
	}
	b.keyMemo[p.PkgPath] = "" // cycle guard
	h := sha256.New()
	fmt.Fprintf(h, "pkg v2 %s %s\n", b.keyBase, p.PkgPath)
	// GoFiles: the full loader does not request CompiledGoFiles.
	files := append(append([]string{}, p.GoFiles...), p.CompiledGoFiles...)
	files = append(files, p.EmbedFiles...)
	sort.Strings(files)
	for _, f := range files {
		if src, ok := b.cfg.Overlay[f]; ok {
			// Not on disk (or not as built): its contents, not its file.
			s := sha256.Sum256(src)
			fmt.Fprintf(h, "%s overlay %x\n", f, s[:16])
			continue
		}
		fileSigRacy(h, f)
	}
	deps := make([]string, 0, len(p.Imports))
	for path := range p.Imports {
		deps = append(deps, path)
	}
	sort.Strings(deps)
	for _, d := range deps {
		fmt.Fprintf(h, "dep %s %s\n", d, b.srcKeyLocked(p.Imports[d]))
	}
	k := hex.EncodeToString(h.Sum(nil))[:32]
	b.keyMemo[p.PkgPath] = k
	return k
}

// cachedModule returns a pin of the cached MLIR file of the package with
// key k (rootdir/pin.go): the backend reads the file later, by path, and
// another build may remove or replace the cache entry before that.
func (b *build) cachedModule(k string) (string, bool) {
	p := filepath.Join(b.cfg.Root, "build", "cache", "mlir", k+".mlir")
	if b.pins == nil || cacheChaos == "nopin" {
		// Without pins: the entry itself (cachedParts runs the chaos of
		// "nopin" after it has read the header).
		return p, rootdir.Use(b.cfg.Root, p) && rootdir.EntryOK(p)
	}
	q, ok := b.pins.Pin(p)
	// The pin holds the data the backend will read: check it against the
	// entry's check file. A damaged entry, or one that another build
	// replaced between the pin and the check, is a miss.
	return q, ok && rootdir.MatchesCheck(q, p+".ck")
}

// saveModule stores the MLIR text of the package with key k and returns
// its path. esc, when not "", is the hash of the escape tags of its
// imports (escHeader): it goes in the file, so that module and tags are
// replaced together.
func (b *build) saveModule(k, esc string, segs [][]byte) string {
	dir := filepath.Join(b.cfg.Root, "build", "cache", "mlir")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "" // as a failed write: the caller compiles without the cache
	}
	p := filepath.Join(dir, k+".mlir")
	var head []byte
	if esc != "" {
		head = []byte(escHeader + esc + "\n")
	}
	ck, err := writeModuleFileChecked(p, head, segs)
	if err != nil {
		return ""
	}
	// Without its check file the entry reads as a miss: a failed write
	// costs a compile, not a wrong build.
	_ = rootdir.WriteCheck(p, ck)
	return b.pinSavedModule(p, ck)
}

func (b *build) pinSavedModule(p, ck string) string {
	if b.pins == nil || cacheChaos == "nopin" {
		return p
	}
	// The backend reads the module later, by path, and another build may
	// remove or replace the new entry before that (TestCacheStress: a
	// build tried again and its backend could not open modules it had
	// just written).
	if q, ok := b.pins.Keep(p); ok {
		// A writer with different import escape tags can replace both p
		// and p.ck before Keep. Only our own check identifies our bytes.
		if rootdir.MatchesCheckValue(q, ck) {
			return q
		}
		_ = os.Remove(q) // free the basename for a later paired lookup
	}
	return ""
}

// writeNoFlags hashes every MARMOT_* environment variable that can change
// generated code: all of them except the few that only set paths, limits or
// run time behavior. A new switch is then part of every cache key without
// being listed here (a switch missing from a key once made cached objects
// built without it look like a passing run with it).
func writeNoFlags(w io.Writer) {
	var kv []string
	for _, e := range os.Environ() {
		k, _, _ := strings.Cut(e, "=")
		if strings.HasPrefix(k, "MARMOT_") && !noCodeEffect[k] && !strings.HasPrefix(k, "MARMOT_DEBUG_") {
			kv = append(kv, e)
		}
	}
	sort.Strings(kv)
	for _, e := range kv {
		fmt.Fprintln(w, e)
	}
}

//go:generate go run genenv.go

// noCodeEffect are MARMOT_* variables that do not change generated code.
// The backend's MARMOT_ENV_NOKEY switches are added from the generated
// backendNoKey (TestNoCodeEffectBackendSwitches checks both lists).
var noCodeEffect = map[string]bool{
	"MARMOT_ROOT": true, "MARMOT_MAX_JOBS": true, "MARMOT_CACHE_MAX_MB": true,
	"MARMOT_GOCACHE": true, "MARMOT_TOOL_TIMEOUT": true, "MARMOT_MAX_MEM_MB": true,
	"MARMOT_MAX_SECONDS": true, "MARMOT_SPEC_DUMP": true, "MARMOT_SPEC_DEBUG": true,
	"MARMOT_GPU": true, "MARMOT_GPUTRACE": true, "MARMOT_GPU_CACHE": true,
	"MARMOT_GPU_WAIT": true, "MARMOT_GPU_FORCE": true, "MARMOT_GPU_FAULT": true,
	// Background tier 1 only picks which of two equivalent objects links;
	// builds with it on or off share the cache.
	"MARMOT_TIER1": true,
	// Profiles of the compiler itself, how it reports, and how it shares
	// the machine.
	"MARMOT_CPUPROFILE": true, "MARMOT_MEMPROFILE": true, "MARMOT_MEMPROFILE_PEAK": true,
	"MARMOT_CHECK_CPUPROFILE": true, "MARMOT_CHECK_MEMPROFILE": true,
	"MARMOT_OUTPUT": true, "MARMOT_SLOTS": true, "MARMOT_SLOTS_DIR": true,
	// How the up-to-date stamp reads the commit (vcsfast.go): the stamp
	// itself differs, the code does not.
	"MARMOT_VCS_FAST": true,
	// A pad linked before the program's text (layoutpad.go): the link
	// differs and the stamp has it, the compiled packages do not.
	"MARMOT_LAYOUT_PAD": true,
	// The per-compile checkers (verify/ssacheck) only read. A reject fails
	// the build, or compiles the function without the decision; a package
	// with such a fallback is not left in the MLIR cache and the executable
	// is not cached (spillParts).
	"MARMOT_PASSCHECK": true, "MARMOT_PASSCHECK_LOG": true,
	// Only the link step reads it (pcln.go); the executable stamp has it.
	"MARMOT_DWARF": true,
	// install-std's facts file (stdfacts.go): the build only writes it.
	// Keyed, the all-std program's modules got keys no program computes.
	StdFactsEnv: true,
	// Automatic background install-std (stdauto.go): no generated code
	// reads it.
	"MARMOT_STD_AUTO": true,
	// A check before the link (linkorder.go): it changes no object.
	"MARMOT_CHECK_LINKS": true,
	// A test switch that fails build tries (incremental.go). The last try
	// gives the same code.
	"MARMOT_TEST_INCREMENTAL_MISS": true,
	// TestCacheStress's chaos (cachechaos.go): it removes cache entries
	// after their lookup and changes no object. Keyed, its builds never hit
	// the entries of the plain build, and the test exercised nothing.
	"MARMOT_TEST_CACHE_CHAOS": true,
}

func init() {
	for _, k := range backendNoKey {
		noCodeEffect[k] = true
	}
}
