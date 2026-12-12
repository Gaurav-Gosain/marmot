package codegen

import "strings"

// gcIntrinsicClass says how marmot compiles a function that gc's compiler
// expands inline (the keys of wantIntrinsics in GOROOT's
// cmd/compile/internal/ssagen/intrinsics_test.go, for amd64, arm64 and
// wasm). TestGCIntrinsicsClassified checks that every such function has a
// class, so a Go release that adds one fails until it is lowered here or
// listed with a reason. Classes:
//
//   - codegen: intrinsic expands the call inline.
//   - libsrc: lib/src gives the function a Go body over codegen intrinsics.
//   - runtime: gc's runtime uses it; marmot's runtime (lib/src/runtime)
//     replaces that code or defines the function itself.
//   - go: the Go body is short and LLVM compiles it well.
//   - missing: compiled from its Go body, slower than gc; the reason follows.
func gcIntrinsicClass(pkg, name string) (class, why string) {
	switch pkg {
	case "math":
		if _, ok := mathIntrinsics[name]; ok {
			return "codegen", ""
		}
		switch name {
		case "Floor", "Ceil", "Trunc", "RoundToEven", "Round":
			return "missing", "x86-64 v1 has no rounding instruction (roundsd is SSE4.1): the LLVM intrinsic becomes a libm call; needs a CPU check or GOAMD64=v2"
		case "FMA":
			return "missing", "x86-64 v1 has no FMA: the LLVM intrinsic becomes a libm call, and wasm has no fused multiply-add; needs a CPU check as in gc"
		}
	case "math/bits":
		switch {
		case name == "Div" || name == "Div64":
			return "missing", "128 by 64 bit division: LLVM calls __udivti3 where gc emits one DIVQ"
		case strings.HasPrefix(name, "TrailingZeros"), strings.HasPrefix(name, "LeadingZeros"),
			strings.HasPrefix(name, "Len"), strings.HasPrefix(name, "OnesCount"),
			strings.HasPrefix(name, "RotateLeft"), strings.HasPrefix(name, "Reverse"),
			name == "Mul" || name == "Mul64", name == "Add" || name == "Add64", name == "Sub" || name == "Sub64":
			return "codegen", ""
		}
	case "math/big":
		if name == "mulWW" {
			return "go", "bits.Mul, a codegen intrinsic"
		}
	case "sync/atomic":
		return "codegen", ""
	case "internal/runtime/atomic":
		if _, ok := atomicOps[name]; ok {
			return "codegen", ""
		}
		return "libsrc", "lib/src/internal/runtime/atomic wraps the codegen operations"
	case "internal/runtime/sys", "internal/runtime/maps", "internal/runtime/math":
		return "runtime", ""
	case "runtime":
		switch name {
		case "KeepAlive", "slicebytetostringtmp", "memequal", "publicationBarrier":
			return "runtime", ""
		}
	case "crypto/internal/constanttime":
		switch name {
		case "boolToUint8":
			return "libsrc", "lib/src/crypto/internal/constanttime gives it a body"
		case "Select":
			return "go", "mask arithmetic over boolToUint8"
		}
	}
	return "", ""
}
