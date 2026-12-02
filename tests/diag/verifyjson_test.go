package diagcorpus

import (
	"os"
	"path/filepath"
	"testing"
)

// With MARMOT_VERIFY set, a JSON build still prints only JSON lines: a note on stderr from
// the verifier switches lands in the JSON stream.
func TestVerifyJSON(t *testing.T) {
	bin, root := marmotBin(t)
	cases, _ := filepath.Glob("testdata/*/main.go")
	if len(cases) == 0 {
		t.Fatal("no corpus case")
	}
	dir, _ := filepath.Abs(filepath.Dir(cases[0]))
	for _, v := range []string{"1", "all"} {
		t.Run(v, func(t *testing.T) {
			env := []string{"MARMOT_ROOT=" + root, "MARMOT_DAEMON=0", "NO_COLOR=1", "MARMOT_OUTPUT=json", "MARMOT_VERIFY=" + v}
			// Twice: the second build may find the packages cached.
			for range 2 {
				checkSchema(t, run(dir, env, bin, "build", "-o", os.DevNull, "."))
			}
		})
	}
}
