package codegen

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// gcWantIntrinsic matches one key of wantIntrinsics in gc's
// intrinsics_test.go: {"arch", "pkg", "fn"}.
var gcWantIntrinsic = regexp.MustCompile(`^\s*\{"(amd64|arm64|wasm)", "([^"]+)", "([^"]+)"\}:`)

// TestGCIntrinsicsClassified reads the functions that gc's compiler expands
// inline on amd64, arm64 and wasm (from the Go toolchain's own test table)
// and requires a class for each in gcIntrinsicClass. A Go release that
// adds an intrinsic fails here until marmot lowers it or lists why not;
// before this test, math.Sqrt ran Go's software loop unnoticed. The
// functions still missing are logged.
func TestGCIntrinsicsClassified(t *testing.T) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Skipf("go env GOROOT: %v", err)
	}
	path := filepath.Join(strings.TrimSpace(string(out)), "src", "cmd", "compile", "internal", "ssagen", "intrinsics_test.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no gc intrinsics table: %v", err)
	}
	arches := map[string][]string{}
	for line := range strings.SplitSeq(string(data), "\n") {
		if m := gcWantIntrinsic.FindStringSubmatch(line); m != nil {
			k := m[2] + "." + m[3]
			arches[k] = append(arches[k], m[1])
		}
	}
	if len(arches) < 100 {
		t.Fatalf("read %d intrinsics from %s; the table format changed", len(arches), path)
	}
	var missing []string
	for _, k := range slices.Sorted(maps.Keys(arches)) {
		i := strings.LastIndex(k, ".")
		class, why := gcIntrinsicClass(k[:i], k[i+1:])
		switch class {
		case "":
			t.Errorf("gc expands %s (%s) inline; lower it in intrinsic or give it a class in gcIntrinsicClass", k, strings.Join(arches[k], ", "))
		case "missing":
			if why == "" {
				t.Errorf("%s is missing without a reason", k)
			}
			missing = append(missing, k+" ("+strings.Join(arches[k], ", ")+"): "+why)
		}
	}
	for _, m := range missing {
		t.Log("missing:", m)
	}
}

// TestMathIntrinsicsAreGC: every math function that marmot expands inline
// is one that gc expands on some target, or its exported wrapper (Sqrt
// calls sqrt). An entry outside that set would change results where gc
// keeps the Go body.
func TestMathIntrinsicsAreGC(t *testing.T) {
	gcMath := map[string]bool{"sqrt": true, "Sqrt": true, "Abs": true, "Copysign": true, "Floor": true, "Ceil": true,
		"Trunc": true, "Round": true, "RoundToEven": true, "FMA": true}
	for name, intr := range mathIntrinsics {
		if !gcMath[name] {
			t.Errorf("math.%s -> %s: gc does not expand it", name, intr)
		}
		if class, _ := gcIntrinsicClass("math", name); class != "codegen" {
			t.Errorf("math.%s is in mathIntrinsics but classed %q", name, class)
		}
	}
}
