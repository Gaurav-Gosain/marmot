package target

import (
	"slices"
	"testing"
)

// TestParseGOARM64 checks GOARM64 against gc's rules: the versions, the
// suffixes in any order and repeated, LSE from v8.1, and the values gc
// rejects (empty parts, a bare suffix, unknown versions and options).
func TestParseGOARM64(t *testing.T) {
	for _, c := range []struct {
		v        string
		want     ARM64Level
		features string
	}{
		{"", ARM64Level{Major: 8}, ""},
		{"v8.0", ARM64Level{Major: 8}, ""},
		{"v8.0,lse", ARM64Level{Major: 8, LSE: true}, "+lse"},
		{"v8.0,crypto", ARM64Level{Major: 8, Crypto: true}, "+aes,+sha2"},
		{"v8.1", ARM64Level{Major: 8, Minor: 1, LSE: true}, "+v8.1a"},
		{"v8.9", ARM64Level{Major: 8, Minor: 9, LSE: true}, "+v8.9a"},
		{"v9.0", ARM64Level{Major: 9, LSE: true}, "+v9a"},
		{"v9.5", ARM64Level{Major: 9, Minor: 5, LSE: true}, "+v9.5a"},
		{"v8.2,lse,crypto", ARM64Level{Major: 8, Minor: 2, LSE: true, Crypto: true}, "+v8.2a,+aes,+sha2"},
		{"v8.2,crypto,lse", ARM64Level{Major: 8, Minor: 2, LSE: true, Crypto: true}, "+v8.2a,+aes,+sha2"},
		{"v8.0,crypto,crypto", ARM64Level{Major: 8, Crypto: true}, "+aes,+sha2"},
	} {
		got, err := ParseGOARM64(c.v)
		if err != nil || got != c.want || got.LLVMFeatures() != c.features {
			t.Errorf("GOARM64=%q: %+v %q %v, want %+v %q", c.v, got, got.LLVMFeatures(), err, c.want, c.features)
		}
	}
	for _, v := range []string{",lse", ",crypto", "v8.0,,crypto", "v8.1,", "v8.10", "v9.6", "v10.0", "v7.0", "v8", "8.0", "v8.1,sve", "V8.0", "v8.0 "} {
		if _, err := ParseGOARM64(v); err != ErrGOARM64 {
			t.Errorf("GOARM64=%q: error %v, want %v", v, err, ErrGOARM64)
		}
	}
}

// TestLevelTags checks the architecture level build tags against gc's
// gogoarchTags.
func TestLevelTags(t *testing.T) {
	for _, c := range []struct {
		goarch, goamd64, goarm64 string
		want                     []string
	}{
		{"amd64", "", "", []string{"amd64.v1"}},
		{"amd64", "v3", "", []string{"amd64.v1", "amd64.v2", "amd64.v3"}},
		{"arm64", "", "", []string{"arm64.v8.0"}},
		{"arm64", "", "v8.2,crypto", []string{"arm64.v8.0", "arm64.v8.1", "arm64.v8.2"}},
		{"arm64", "", "v9.1", []string{"arm64.v9.0", "arm64.v9.1", "arm64.v8.0", "arm64.v8.1", "arm64.v8.2", "arm64.v8.3", "arm64.v8.4", "arm64.v8.5", "arm64.v8.6"}},
		{"arm64", "", "v9.5", []string{"arm64.v9.0", "arm64.v9.1", "arm64.v9.2", "arm64.v9.3", "arm64.v9.4", "arm64.v9.5", "arm64.v8.0", "arm64.v8.1", "arm64.v8.2", "arm64.v8.3", "arm64.v8.4", "arm64.v8.5", "arm64.v8.6", "arm64.v8.7", "arm64.v8.8", "arm64.v8.9"}},
		{"arm64", "", "bad", []string{"arm64.v8.0"}},
		{"wasm", "v3", "v8.2", nil},
	} {
		if got := LevelTags(c.goarch, c.goamd64, c.goarm64); !slices.Equal(got, c.want) {
			t.Errorf("%s GOAMD64=%q GOARM64=%q: %v, want %v", c.goarch, c.goamd64, c.goarm64, got, c.want)
		}
	}
	for _, v := range []string{"v0", "v5", "V3", "3"} {
		if _, err := ParseGOAMD64(v); err != ErrGOAMD64 {
			t.Errorf("GOAMD64=%q: error %v, want %v", v, err, ErrGOAMD64)
		}
	}
}
