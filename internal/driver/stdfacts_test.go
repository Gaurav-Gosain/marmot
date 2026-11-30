package driver

import "testing"

// install-std sets StdFactsEnv on its all-std build. The variable must not
// enter the package keys: keyed, that build's modules and objects got keys
// that no program computes, and install-std served no ke=true rc=true program.
func TestStdFactsEnvNoKey(t *testing.T) {
	b := &build{}
	b.initKeyBase()
	t.Setenv(StdFactsEnv, "/tmp/facts.json")
	b2 := &build{}
	b2.initKeyBase()
	if b2.keyBase != b.keyBase {
		t.Errorf("%s changes the package key base", StdFactsEnv)
	}
}
