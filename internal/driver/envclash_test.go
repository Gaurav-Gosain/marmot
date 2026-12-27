package driver

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"testing"
)

// sharedEnv are the MARMOT_ names both the Go side (internal, cmd, verify) and the backend
// (EnvSwitches.def) use, with one meaning on both sides. A name read on both sides
// must be on this list: two switches with one name and two meanings clash silently (the
// per-compile checkers used MARMOT_VERIFY, which the backend reads as "verify tier0
// batches", so turning on the checkers also turned on the MLIR verifier).
var sharedEnv = []string{
	"MARMOT_BACKEND_FLAGS", // the driver passes it on to the backend
	"MARMOT_CACHE_MAX_MB",  // one cache budget for both
	"MARMOT_GPU_REMARKS",
	"MARMOT_GPU_RESIDENT", // residency regions: go for scalars by value (codegen) and the region pass (Gpu.cpp)
	"MARMOT_ITABCACHE",    // per-site itab caches: codegen (llvm dialect) and GoToLLVM (go dialect)
	"MARMOT_TIER0_INTCMP", // integer comparisons in codegen and MIR
	"MARMOT_LOOPNF_ALIGN",
	"MARMOT_MAX_JOBS",  // one job limit for both
	"MARMOT_PANICSITE", // a panic call per check: codegen (llvm dialect) and GoToLLVM (go dialect)
	"MARMOT_PCLN_VERSION",
	"MARMOT_WASM_FRAMES", // the driver links wasm-frames.o, the backend adds the chain
	// The driver keys, lists or tests these backend switches (stamp.go, its tests).
	"MARMOT_ESCAPE_ROUNDS", "MARMOT_MAX_MEM_MB", "MARMOT_MAX_SECONDS", "MARMOT_MEMLOG",
	"MARMOT_PCLN_SYMFUNCS", "MARMOT_REPARSE_NOFAST", "MARMOT_REPARSE_NOVERIFY",
	"MARMOT_SPLIT_NAMEHASH",
	// TestInstancePartBlockLines disables stack maps to check PC table versions 2 and 3.
	"MARMOT_STACKMAPS", "MARMOT_STACKMAPS_LLVM",
}

// sharedRuntimeEnv are the MARMOT_ names the C runtime (runtime/core) and the compiler both
// read, with one meaning.
var sharedRuntimeEnv = []string{
	"MARMOT_OUTPUT", // the output style: marmot's diagnostics, and a program's crash report (entry.c)
	// The runtime's GPU switches. The driver names them only in noCodeEffect (stamp.go): they
	// do not change generated code.
	"MARMOT_GPU", "MARMOT_GPUTRACE", "MARMOT_GPU_CACHE", "MARMOT_GPU_WAIT", "MARMOT_GPU_FORCE", "MARMOT_GPU_FAULT",
	// Init snapshot debug hooks: the driver passes them on to the runner, which reads them.
	"MARMOT_SNAPSHOT_CUTPKG", "MARMOT_SNAPSHOT_SURVEY", "MARMOT_SNAPSHOT_GRAPH",
}

func TestEnvNoClash(t *testing.T) {
	root := filepath.Join("..", "..")
	def, err := os.ReadFile(filepath.Join(root, "backend", "include", "marmot", "Driver", "EnvSwitches.def"))
	if err != nil {
		t.Fatal(err)
	}
	backend := map[string]bool{}
	for _, m := range regexp.MustCompile(`MARMOT_ENV_(?:KEY|OWN|NOKEY)\((MARMOT_[A-Z0-9_]+)\)`).FindAllStringSubmatch(string(def), -1) {
		backend[m[1]] = true
	}
	// A format change in EnvSwitches.def would leave the map empty, and the test would pass
	// checking nothing.
	if len(backend) < 20 {
		t.Fatalf("read %d backend switches from EnvSwitches.def: its format changed?", len(backend))
	}
	// Every string literal, not only Getenv calls: a name behind a constant clashes too.
	read := regexp.MustCompile(`"(MARMOT_[A-Z0-9_]+)"`)
	scan := func(dir string, ext ...string) map[string]bool {
		names := map[string]bool{}
		err := filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			// internal/envtab lists every name, the runtime's too: it reads none.
			if d.IsDir() && (d.Name() == "testdata" || p == filepath.Join(root, "internal", "envtab")) {
				return filepath.SkipDir
			}
			// envswitches_gen.go is the backend's own list; this file lists the shared names.
			if d.IsDir() || d.Name() == "envswitches_gen.go" || d.Name() == "envclash_test.go" || !slices.Contains(ext, filepath.Ext(p)) {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range read.FindAllStringSubmatch(string(src), -1) {
				names[m[1]] = true
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	goSide := map[string]bool{}
	for _, dir := range []string{"internal", "cmd", "verify"} {
		maps.Copy(goSide, scan(dir, ".go"))
	}
	both := map[string]bool{}
	for n := range goSide {
		if backend[n] {
			both[n] = true
		}
	}
	// Each listed name must still be read on both sides: a stale entry would hide a new clash.
	for _, n := range sharedEnv {
		if !backend[n] || !goSide[n] {
			t.Errorf("sharedEnv lists %s, which is not read on both sides (backend %v, Go %v): remove it", n, backend[n], goSide[n])
		}
	}
	// The C runtime reads its names from the environment of the compiled program, which is
	// often the compiler's own (marmot run, go test through marmot): a third side.
	rt := scan(filepath.Join("runtime", "core"), ".c", ".h")
	if len(rt) < 10 {
		t.Fatalf("read %d names from runtime/core: its getenv calls changed?", len(rt))
	}
	rtShared := map[string]bool{}
	for _, n := range sharedRuntimeEnv {
		rtShared[n] = true
		if !rt[n] || !goSide[n] && !backend[n] {
			t.Errorf("sharedRuntimeEnv lists %s, which the runtime and the compiler do not both read: remove it", n)
		}
	}
	for n := range rt {
		if (goSide[n] || backend[n]) && !rtShared[n] {
			t.Errorf("%s is read by the C runtime and by the compiler: give one side another name, or add it to sharedRuntimeEnv if both mean the same", n)
		}
	}
	var got []string
	for n := range both {
		got = append(got, n)
	}
	sort.Strings(got)
	shared := map[string]bool{}
	for _, n := range sharedEnv {
		shared[n] = true
	}
	for _, n := range got {
		if !shared[n] {
			t.Errorf("%s is used by the Go side and by the backend (EnvSwitches.def): give one side another name, or add it to sharedEnv if both mean the same", n)
		}
	}
}
