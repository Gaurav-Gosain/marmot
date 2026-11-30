package driver

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// The backend's EnvSwitches.def classes decide which MARMOT_ switches stay
// out of the package keys. A NOKEY switch missing from noCodeEffect makes
// every build that sets it miss the cache (a MARMOT_MEMLOG build with a new
// log path rebuilt every module). A KEY or OWN switch in noCodeEffect would
// give wrong cache hits: objects built without it reused with it.
func TestNoCodeEffectBackendSwitches(t *testing.T) {
	src, err := os.ReadFile("../../backend/include/marmot/Driver/EnvSwitches.def")
	if err != nil {
		t.Fatal(err)
	}
	var nokey []string
	for _, m := range regexp.MustCompile(`(?m)^MARMOT_ENV_(KEY|OWN|NOKEY)\((MARMOT_\w+)\)`).FindAllStringSubmatch(string(src), -1) {
		class, name := m[1], m[2]
		if class == "NOKEY" {
			nokey = append(nokey, name)
			if !noCodeEffect[name] {
				t.Errorf("%s is MARMOT_ENV_NOKEY in EnvSwitches.def but not in noCodeEffect", name)
			}
		} else if noCodeEffect[name] {
			t.Errorf("%s is MARMOT_ENV_%s in EnvSwitches.def (it changes objects) but noCodeEffect leaves it out of the package keys", name, class)
		}
	}
	if len(nokey) < 10 {
		t.Fatalf("found %d NOKEY switches: the pattern no longer matches EnvSwitches.def", len(nokey))
	}
	if !slices.Equal(nokey, backendNoKey) {
		t.Errorf("envswitches_gen.go is stale: run go generate in internal/driver\ndef: %v\ngen: %v", nokey, backendNoKey)
	}
	// The generated list reaches the key base: a NOKEY switch leaves it alone.
	b := &build{}
	b.initKeyBase()
	t.Setenv("MARMOT_MEMLOG", "/tmp/x.memlog")
	b2 := &build{}
	b2.initKeyBase()
	if b2.keyBase != b.keyBase {
		t.Errorf("MARMOT_MEMLOG changes the package key base")
	}
	// And a KEY switch still changes it (a writeNoFlags that hashes nothing
	// would pass the check above).
	t.Setenv("MARMOT_LOOPNF_ALIGN", "64")
	b3 := &build{}
	b3.initKeyBase()
	if b3.keyBase == b.keyBase {
		t.Errorf("MARMOT_LOOPNF_ALIGN=64 does not change the package key base")
	}
}
