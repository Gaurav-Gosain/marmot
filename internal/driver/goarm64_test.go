package driver

import (
	"slices"
	"testing"
)

// TestArchLevelFlags checks what a build passes for GOARM64 and GOAMD64:
// -mattr for arm64 only, nothing for an invalid value (checkArchLevel
// reports it with gc's message), and the MARMOT_BACKEND_FLAGS options that
// replace the derived ones, matched by option name only.
func TestArchLevelFlags(t *testing.T) {
	t.Setenv("MARMOT_BACKEND_FLAGS", "")
	t.Setenv("GOARM64", "v8.2,crypto")
	if got := (&build{goarch: "arm64"}).arm64Attr(); got != "+v8.2a,+aes,+sha2" {
		t.Errorf("arm64 GOARM64=v8.2,crypto: %q", got)
	}
	if got := (&build{goarch: "amd64"}).arm64Attr(); got != "" {
		t.Errorf("amd64 with GOARM64=v8.2,crypto: %q, want none", got)
	}
	for _, c := range []struct {
		goarch, goamd64, goarm64 string
		ok                       bool
	}{
		{"arm64", "", "", true},
		{"arm64", "", "v9.5,lse", true},
		{"arm64", "", "v8.1,", false},
		{"arm64", "", ",lse", false},
		{"arm64", "bad", "v8.0", true},
		{"amd64", "v3", "bad", true},
		{"amd64", "v5", "", false},
		{"wasm", "bad", "bad", true},
	} {
		t.Setenv("GOAMD64", c.goamd64)
		t.Setenv("GOARM64", c.goarm64)
		if err := checkArchLevel(c.goarch); (err == nil) != c.ok {
			t.Errorf("%s GOAMD64=%q GOARM64=%q: error %v, want ok %v", c.goarch, c.goamd64, c.goarm64, err, c.ok)
		}
	}
	for _, c := range []struct {
		flags string
		mattr bool
	}{
		{"", false},
		{"-mattr=+lse", true},
		{"--mattr=+lse", true},
		{"-no-bce -mattr +lse", true},
		{"-pgo-gen=run-mattr-%m.profraw", false},
		{"-mcpu=neoverse-n1", false},
		{"-mattrx=1", false},
		{"-mattr=\"+lse\"", true},
		{"'-mattr=+lse'", true},
		{"-o \"a b/-mattr=x\"", false},
		{"-mattr", true},
	} {
		t.Setenv("MARMOT_BACKEND_FLAGS", c.flags)
		if got := backendFlagSet("mattr"); got != c.mattr {
			t.Errorf("MARMOT_BACKEND_FLAGS=%q: mattr set %v, want %v", c.flags, got, c.mattr)
		}
	}
	// -mcpu=native in every form the backend reads: the build never reuses
	// an executable (buildStamp), since the code depends on the build
	// machine. Quotes and backslashes as LLVM's TokenizeGNUCommandLine reads
	// them.
	for _, c := range []struct{ flags, cpu string }{
		{"-mcpu=native", "native"},
		{"-mcpu native -no-bce", "native"},
		{"--mcpu=native", "native"},
		{"-mcpu=native -mcpu=generic", "generic"},
		{"-pgo-gen=mcpu=native", ""},
		{"-mcpu=\"native\"", "native"},
		{"-mcpu='native'", "native"},
		{"\"-mcpu=native\"", "native"},
		{"-mcpu=nat\\ive", "native"},
		{"-mcpu \"native\" -no-bce", "native"},
		{"-mcpu=na\"ti\"ve", "native"},
		{"\t-mcpu=native\n", "native"},
		{"-mcpu -no-bce", "-no-bce"},
		{"\"-mcpu=native -no-bce\"", "native -no-bce"},
	} {
		t.Setenv("MARMOT_BACKEND_FLAGS", c.flags)
		if got, _ := backendFlag("mcpu"); got != c.cpu {
			t.Errorf("MARMOT_BACKEND_FLAGS=%q: mcpu %q, want %q", c.flags, got, c.cpu)
		}
		if c.cpu != "native" {
			continue
		}
		if got := (&build{}).buildStamp("linux", "amd64"); got != "" {
			t.Errorf("MARMOT_BACKEND_FLAGS=%q: stamp %q, want none", c.flags, got)
		}
	}
	// A response file in any form LLVM expands (any word that starts with
	// @, also a quoted one or an option's value): the build stops before it
	// reads the stamp, and the stamp is none. A word with @ inside is not
	// a response file.
	for _, c := range []struct {
		flags string
		bad   bool
	}{
		{"@/tmp/marmot-cpu.rsp", true},
		{"-no-bce @cpu.rsp", true},
		{"\"@cpu.rsp\"", true},
		{"'@cpu.rsp' -no-bce", true},
		{"-o @cpu.rsp", true},
		{"\t@x\n", true},
		{"-pgo-gen=a@b.profraw", false},
		{"-mcpu=x86-64-v3", false},
		{"", false},
	} {
		t.Setenv("MARMOT_BACKEND_FLAGS", c.flags)
		err := checkBackendFlags()
		if (err != nil) != c.bad {
			t.Errorf("MARMOT_BACKEND_FLAGS=%q: error %v, want rejected %v", c.flags, err, c.bad)
		}
		if c.bad {
			if got := (&build{}).buildStamp("linux", "amd64"); got != "" {
				t.Errorf("MARMOT_BACKEND_FLAGS=%q: stamp %q, want none", c.flags, got)
			}
		}
	}
	for _, c := range []struct {
		s    string
		want []string
	}{
		{"", nil},
		{"  -a   -b=c ", []string{"-a", "-b=c"}},
		{"-a=\"x y\" 'p q'", []string{"-a=x y", "p q"}},
		{"a\\ b", []string{"a b"}},
		{"\"a\\\"b\"", []string{"a\"b"}},
		{"'a\\'b'", []string{"a'b"}},
		{"\"\" x", []string{"x"}},
		{"-a=\"open", []string{"-a=open"}},
		{"x\\", []string{"x\\"}},
	} {
		if got := backendFlagWords(c.s); !slices.Equal(got, c.want) {
			t.Errorf("backendFlagWords(%q) = %q, want %q", c.s, got, c.want)
		}
	}
}
