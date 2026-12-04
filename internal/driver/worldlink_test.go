package driver

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestWorldLinknames checks how marmot serves every standard library symbol
// the world corpus pulls with //go:linkname (tests/world/linknames.txt,
// written by tests/gen/linkscan). A missing one failed only at link time,
// one project at a time (reflect2's reflect.mapiterinit in the Prometheus
// client). tests/world/linknames_status.txt holds the reviewed statuses;
// see checkLinknameStatus for the probe and the statuses.
func TestWorldLinknames(t *testing.T) {
	checkLinknameStatus(t, "world", nil, nil)
}

// TestStdLinknames checks how marmot serves every symbol gc's standard
// library makes linkable on linux/amd64 (tests/std/linknames.txt, written by
// tests/gen/linkgen): its hall of shame (one-argument pushes, two-argument
// pushes with a body, linknamed variables), less the names cmd/link blocks.
// Any module may pull these, so each one marmot lacks is a link failure
// waiting for the module that pulls it. tests/std/linknames_status.txt holds
// the reviewed statuses; its missing lines are the work queue, and the
// rewrite refuses to add one (see checkLinknameStatus).
func TestStdLinknames(t *testing.T) {
	// Packages that reach the internal packages of the list, which a probe
	// cannot import itself.
	checkLinknameStatus(t, "std", stdLeftMissing, []string{"crypto/tls", "fmt", "net/http", "os", "os/exec", "os/signal", "reflect", "runtime/coverage", "runtime/debug", "runtime/metrics", "runtime/pprof", "runtime/trace", "sync", "syscall", "testing", "time"})
}

// checkLinknameStatus probes the targets of tests/DIR/linknames.txt (one
// per line: the symbol, then free text; text that starts with "var" marks a
// variable) and compares how marmot serves each with
// tests/DIR/linknames_status.txt. A probe program blank-imports the
// targets' packages and the extra ones, and pulls each target twice, with
// two signatures no definition has, so the linkname check reports every
// target, and the report says which way it is served:
//
//	native     marmot's function of that name (signature checked at each pull)
//	gccompat   a gc-compatible version (runtime/gccompat.go)
//	layout     refused: a runtime struct in gc's layout, runtime.getg, or
//	           an offset into gc's type descriptors (codegen gcOnlyTargets)
//	missing    no report: marmot does not define it (an undefined target is
//	           not an error), or its package is not in the program
//
// A variable (whose list text starts with "var") is pulled as a variable of
// two types no definition has, and the variable check reports it the same way.
//
// The test fails on any difference (a target newly served natively must be
// looked at: the rule cannot see a buffer typed unsafe.Pointer).
// MARMOT_UPDATE_GOLDEN=1 rewrites the file, but not when it would list more
// missing targets than before, unless MARMOT_ALLOW_NEW_MISSING=1: the
// missing list may only shrink.
func checkLinknameStatus(t *testing.T, dir string, leftMissing map[string]string, extra []string) {
	if testing.Short() {
		t.Skip("loads a program")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	base := filepath.Join("..", "..", "tests", dir)
	data, err := os.ReadFile(filepath.Join(base, "linknames.txt"))
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{}
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		sym, rest, _ := strings.Cut(line, " ")
		targets[sym] = rest
	}
	syms := slices.Sorted(maps.Keys(targets))
	imports := map[string]bool{}
	for _, p := range extra {
		imports[p] = true
	}
	for _, s := range syms {
		// The package: up to the first dot after the last slash (a method
		// symbol, reflect.(*rtype).ptrTo, names package reflect).
		slash := strings.LastIndex(s, "/")
		pkg := s[:slash+1+strings.Index(s[slash+1:], ".")]
		if !strings.Contains(pkg, "internal") && !strings.HasPrefix(pkg, "vendor/") && pkg != "main" {
			imports[pkg] = true
		}
	}
	status := map[string]string{}
	re := regexp.MustCompile(`//go:linkname [fv]\d+ (\S+): (.*)`)
	for i, pair := range [][2]string{{"()", "[7]complex128"}, {"(a, b, c, d, e, f, g, h, i, j, k [3]complex128) [5]string", "[11]string"}} {
		sig, vtyp := pair[0], pair[1]
		var b strings.Builder
		b.WriteString("package main\n\nimport (\n\t_ \"unsafe\"\n")
		for _, p := range slices.Sorted(maps.Keys(imports)) {
			fmt.Fprintf(&b, "\t_ %q\n", p)
		}
		b.WriteString(")\n\n")
		for j, s := range syms {
			if strings.HasPrefix(targets[s], "var") {
				fmt.Fprintf(&b, "//go:linkname v%d %s\nvar v%d %s\n\n", j, s, j, vtyp)
			} else {
				fmt.Fprintf(&b, "//go:linkname f%d %s\nfunc f%d%s\n\n", j, s, j, sig)
			}
		}
		b.WriteString("var keep = []any{")
		for j, s := range syms {
			if strings.HasPrefix(targets[s], "var") {
				fmt.Fprintf(&b, "&v%d, ", j)
			} else {
				fmt.Fprintf(&b, "f%d, ", j)
			}
		}
		b.WriteString("}\n\nfunc main() { println(len(keep)) }\n")
		src := t.TempDir()
		files := map[string]string{"go.mod": "module example.com/linkprobe\n\ngo 1.24\n", "main.go": b.String()}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("TMPDIR", t.TempDir())
		cfg := Config{Root: root, Dir: src, Output: filepath.Join(src, "p"), OptLevel: "0", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{"."}, Stderr: os.Stderr, NoCache: true}
		_, err := Build(cfg)
		if err == nil {
			t.Fatalf("probe %d built; every pull should be reported", i)
		}
		for _, m := range re.FindAllStringSubmatch(err.Error(), -1) {
			var st string
			switch msg := m[2]; {
			case strings.Contains(msg, "gc-compatible") && strings.Contains(msg, "matches none"):
				st = "gccompat"
			case strings.Contains(msg, "in gc's layout") || strings.Contains(msg, "is not gc's g") || strings.Contains(msg, "gc's type descriptors"):
				st = "layout"
			case strings.Contains(msg, "does not match the definition"):
				st = "native"
			default:
				continue
			}
			if old, ok := status[m[1]]; !ok || old == "native" {
				status[m[1]] = st
			}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# How marmot serves each target of tests/%s/linknames.txt (Test%sLinknames): symbol, status, then the list's text.\n", dir, strings.ToUpper(dir[:1])+dir[1:])
	missing := 0
	for _, s := range syms {
		st := status[s]
		if st == "" {
			st = "missing"
			missing++
		}
		fmt.Fprintf(&b, "%s %s %s\n", s, st, targets[s])
	}
	if leftMissing != nil {
		for _, s := range syms {
			_, listed := leftMissing[s]
			switch missingNow := status[s] == ""; {
			case missingNow && !listed:
				t.Errorf("%s is missing and has no reason in stdLeftMissing: define it, or add it with the reason", s)
			case !missingNow && listed:
				t.Errorf("%s is served now (%s): remove it from stdLeftMissing", s, status[s])
			}
		}
		for s := range leftMissing {
			if _, ok := targets[s]; !ok {
				t.Errorf("stdLeftMissing lists %s, which tests/std/linknames.txt does not", s)
			}
		}
	}
	path := filepath.Join(base, "linknames_status.txt")
	want, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if os.Getenv("MARMOT_UPDATE_GOLDEN") == "1" {
		if was := strings.Count(string(want), " missing "); err == nil && missing > was && os.Getenv("MARMOT_ALLOW_NEW_MISSING") != "1" {
			t.Fatalf("%s: %d missing targets, %d before: the missing list may only shrink (MARMOT_ALLOW_NEW_MISSING=1 overrides)", path, missing, was)
		}
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if got := b.String(); got != string(want) {
		gl, wl := strings.Split(got, "\n"), strings.Split(string(want), "\n")
		for _, l := range gl {
			if !slices.Contains(wl, l) {
				t.Errorf("now:  %s", l)
			}
		}
		for _, l := range wl {
			if !slices.Contains(gl, l) {
				t.Errorf("was:  %s", l)
			}
		}
		t.Errorf("%s differs; review, then rewrite it with MARMOT_UPDATE_GOLDEN=1", path)
	}
}

// Reasons for the targets of tests/std/linknames.txt that marmot leaves
// undefined (lead, 2026-12-04). TestStdLinknames fails on a missing target
// without a reason here, and on a listed one that is served.
const (
	whyStd       = "gc's standard library pulls it for itself, marmot's version of that package does not, and gc names no module outside std that pulls it"
	whyLibfuzzer = "a libFuzzer hook of gc's -d=libfuzzer builds; marmot has no libFuzzer mode"
	whyMoreStack = "gc's split-stack entry and its -d=maymorestack debug hooks; marmot has no split stacks"
	whySonic     = "bytedance/sonic's JIT loader reads gc's heap spans, moduledata and write barrier state; marmot cannot run sonic's JIT (docs/support-matrix.md)"
	whyGvisor    = "gvisor's own sync parks goroutines with gc's g and wait reasons; not supported"
	whyPurego    = "ebitengine/purego: its fakecgo, which the loader empties, and runtime_cgocall, which the loader rewrites to rt_purego_syscall (internal/loader/purego.go)"
	whyGetm      = "fortio pulls it next to kortschak/goroutine, which reads gc's g layout (runtime.getg is refused)"
	whyArm       = "GOARM settings of 32-bit arm, which marmot does not target"
	whyWindows   = "a Windows-only hook (golang.zx2c4.com/wireguard/windows); marmot does not target Windows"
	whyPlugin    = "plugin loading registers gc's moduledata; marmot has no -buildmode=plugin"
	whyOffsets   = "it makes offsets into gc's type descriptors, which marmot's descriptors do not have"
)

var stdLeftMissing = map[string]string{
	"crypto/internal/boring.runtime_arg0":  whyStd,
	"internal/reflectlite.chanlen":         whyStd,
	"internal/reflectlite.ifaceE2I":        whyStd,
	"internal/reflectlite.maplen":          whyStd,
	"internal/reflectlite.resolveNameOff":  whyStd,
	"internal/reflectlite.resolveTypeOff":  whyStd,
	"internal/reflectlite.typedmemmove":    whyStd,
	"internal/reflectlite.unsafe_New":      whyStd,
	"internal/runtime/atomic.casPointer":   whyStd,
	"internal/runtime/atomic.storePointer": whyStd,
	"internal/syscall/unix.gostring":       whyStd,
	"plugin.lastmoduleinit":                whyPlugin,
	"reflect.addReflectOff":                whyOffsets,
	"reflect.chancap":                      whyStd,
	"reflect.chanclose":                    whyStd,
	"reflect.chanlen":                      whyStd,
	"reflect.chanrecv":                     whyStd,
	"reflect.chansend0":                    whyStd,
	"reflect.gcbits":                       whyStd,
	"reflect.makechan":                     whyStd,
	"reflect.mapclear":                     whyStd,
	"reflect.mapdelete":                    whyStd,
	"reflect.mapdelete_faststr":            whyStd,
	"reflect.memclrNoHeapPointers":         whyStd,
	"reflect.memmove":                      whyStd,
	"reflect.rselect":                      whyStd,
	"reflect.typedarrayclear":              whyStd,
	"reflect.typedmemclrpartial":           whyStd,
	"reflect.typehash":                     whyStd,
	"reflect.unsafeslice":                  whyStd,
	"reflect.verifyNotInHeapPtr":           whyStd,
	"runtime._cgo_setenv":                  whyPurego,
	"runtime._cgo_unsetenv":                whyPurego,
	"runtime.cgocall":                      whyPurego,
	"runtime.checkptrBase":                 whySonic,
	"runtime.entersyscallblock":            whyGvisor,
	"runtime.findObject":                   whySonic,
	"runtime.getm":                         whyGetm,
	"runtime.goarm":                        whyArm,
	"runtime.goarmsoftfp":                  whyArm,
	"runtime.gopark":                       whyGvisor,
	"runtime.gostring":                     whyStd,
	"runtime.goyield":                      whyGvisor,
	"runtime.heapObjectsCanMove":           whyStd,
	"runtime.iscgo":                        whyPurego,
	"runtime.lastmoduledatap":              whySonic,
	"runtime.libfuzzerHookEqualFold":       whyLibfuzzer,
	"runtime.libfuzzerHookStrCmp":          whyLibfuzzer,
	"runtime.libfuzzerTraceCmp1":           whyLibfuzzer,
	"runtime.libfuzzerTraceCmp2":           whyLibfuzzer,
	"runtime.libfuzzerTraceCmp4":           whyLibfuzzer,
	"runtime.libfuzzerTraceCmp8":           whyLibfuzzer,
	"runtime.libfuzzerTraceConstCmp1":      whyLibfuzzer,
	"runtime.libfuzzerTraceConstCmp2":      whyLibfuzzer,
	"runtime.libfuzzerTraceConstCmp4":      whyLibfuzzer,
	"runtime.libfuzzerTraceConstCmp8":      whyLibfuzzer,
	"runtime.mayMoreStackMove":             whyMoreStack,
	"runtime.mayMoreStackPreempt":          whyMoreStack,
	"runtime.memclrHasPointers":            whySonic,
	"runtime.moduledataverify1":            whySonic,
	"runtime.morestackc":                   whyMoreStack,
	"runtime.netpollWaiters":               whyStd,
	"runtime.overrideWrite":                whyWindows,
	"runtime.set_crosscall2":               whyPurego,
	"runtime.setsigsegv":                   whyStd,
	"runtime.vdsoGettimeofdaySym":          whyStd,
	"runtime.wakep":                        whyGvisor,
	"runtime.writeBarrier":                 whySonic,
	"syscall.cgocaller":                    whyStd,
	"syscall.runtime_doAllThreadsSyscall":  whyStd,
}
