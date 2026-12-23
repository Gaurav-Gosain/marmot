package target

import (
	"errors"
	"fmt"
	"strings"
)

// ARM64Level is a GOARM64 setting: an architecture version and the lse and
// crypto options, as gc's internal/buildcfg reads it.
type ARM64Level struct {
	Major, Minor int  // 8.0 to 8.9 or 9.0 to 9.5
	LSE          bool // the atomic instructions (part of v8.1 and later)
	Crypto       bool // the AES and SHA instructions
}

// ErrGOARM64 is gc's message for a GOARM64 value it does not accept.
var ErrGOARM64 = errors.New(`invalid GOARM64: must start with v8.{0-9} or v9.{0-5} and may optionally end in ",lse" and/or ",crypto"`)

// ParseGOARM64 parses v as gc does: "" is the default v8.0; the ",lse" and
// ",crypto" suffixes come in any order and may repeat.
func ParseGOARM64(v string) (ARM64Level, error) {
	if v == "" {
		v = "v8.0"
	}
	var l ARM64Level
	for {
		if s, ok := strings.CutSuffix(v, ",lse"); ok {
			l.LSE, v = true, s
			continue
		}
		if s, ok := strings.CutSuffix(v, ",crypto"); ok {
			l.Crypto, v = true, s
			continue
		}
		break
	}
	if len(v) != 4 || v[0] != 'v' || v[2] != '.' || v[3] < '0' || v[3] > '9' {
		return ARM64Level{Major: 8}, ErrGOARM64
	}
	l.Major, l.Minor = int(v[1]-'0'), int(v[3]-'0')
	if !(l.Major == 8 || l.Major == 9 && l.Minor <= 5) {
		return ARM64Level{Major: 8}, ErrGOARM64
	}
	if l.Major > 8 || l.Minor > 0 {
		l.LSE = true // mandatory from v8.1
	}
	return l, nil
}

// Tags are the build tags of the level, as gc's: arm64.v8.0 up to the
// version, and for v9.N also arm64.v9.0 to v9.N and v8.0 to v8.(N+5).
func (l ARM64Level) Tags() []string {
	var tags []string
	for i := 0; i <= l.Minor; i++ {
		tags = append(tags, fmt.Sprintf("arm64.v%d.%d", l.Major, i))
	}
	if l.Major == 9 {
		for i := 0; i <= min(l.Minor+5, 9); i++ {
			tags = append(tags, fmt.Sprintf("arm64.v8.%d", i))
		}
	}
	return tags
}

// LLVMFeatures is the backend's -mattr for the level beyond v8.0 ("" for
// v8.0 alone): the architecture version, +lse when asked for on v8.0 (later
// versions include it), and +aes,+sha2 for crypto.
func (l ARM64Level) LLVMFeatures() string {
	var fs []string
	switch {
	case l.Major == 9 && l.Minor == 0:
		fs = append(fs, "+v9a")
	case l.Major > 8 || l.Minor > 0:
		fs = append(fs, fmt.Sprintf("+v%d.%da", l.Major, l.Minor))
	case l.LSE:
		fs = append(fs, "+lse")
	}
	if l.Crypto {
		fs = append(fs, "+aes", "+sha2")
	}
	return strings.Join(fs, ",")
}

// ErrGOAMD64 is gc's message for a GOAMD64 value it does not accept.
var ErrGOAMD64 = errors.New("invalid GOAMD64: must be v1, v2, v3, v4")

// ParseGOAMD64 parses v as gc does: "" is the default v1.
func ParseGOAMD64(v string) (int, error) {
	switch v {
	case "", "v1":
		return 1, nil
	case "v2":
		return 2, nil
	case "v3":
		return 3, nil
	case "v4":
		return 4, nil
	}
	return 1, ErrGOAMD64
}

// LevelTags are the architecture level build tags of goarch for the
// GOAMD64 and GOARM64 values given, as gc's: amd64.v1 to amd64.vN, the
// arm64 tags of ARM64Level.Tags, none for other architectures. An invalid
// value gives the default level's tags (the build reports the error).
func LevelTags(goarch, goamd64, goarm64 string) []string {
	switch goarch {
	case "amd64":
		n, _ := ParseGOAMD64(goamd64)
		var tags []string
		for i := 1; i <= n; i++ {
			tags = append(tags, fmt.Sprintf("amd64.v%d", i))
		}
		return tags
	case "arm64":
		l, err := ParseGOARM64(goarm64)
		if err != nil {
			l = ARM64Level{Major: 8}
		}
		return l.Tags()
	}
	return nil
}
