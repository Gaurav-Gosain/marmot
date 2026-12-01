package driver

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// sharedEnv are the MARMOT_ variables both the Go side (internal, cmd, verify) and the
// backend (EnvSwitches.def) read, with one meaning on both sides. A name read on both sides
// must be on this list: two switches with one name and two meanings clash silently (the
// per-compile checkers used MARMOT_VERIFY, which the backend reads as "verify tier0
// batches", so turning on the checkers also turned on the MLIR verifier).
var sharedEnv = []string{
	"MARMOT_BACKEND_FLAGS", // the driver passes it on to the backend
	"MARMOT_CACHE_MAX_MB",  // one cache budget for both
	"MARMOT_GPU_REMARKS",
	"MARMOT_LOOPNF_ALIGN",
	"MARMOT_MAX_JOBS", // one job limit for both
	"MARMOT_PCLN_VERSION",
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
	read := regexp.MustCompile(`(?:Getenv|LookupEnv)\("(MARMOT_[A-Z0-9_]+)"\)`)
	both := map[string]bool{}
	for _, dir := range []string{"internal", "cmd", "verify"} {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() && d.Name() == "testdata" {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(p, ".go") {
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			for _, m := range read.FindAllStringSubmatch(string(src), -1) {
				if backend[m[1]] {
					both[m[1]] = true
				}
			}
			return nil
		})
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
			t.Errorf("%s is read by the Go side and by the backend (EnvSwitches.def): give one side another name, or add it to sharedEnv if both mean the same", n)
		}
	}
}
