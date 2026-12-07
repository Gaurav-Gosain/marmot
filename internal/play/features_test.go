package play

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

// The page's in-browser build (static/run/build.js) links with wasm-ld and binaryen, not the
// driver, so it writes the section marmot.features itself. Its lines must be the driver's:
// without "netpoll" the page's terminal makes a read of stdin wait for a key, which stops
// every goroutine, and a program that reads keys beside its output (Bubble Tea) never draws.
func TestBuildJSFeatures(t *testing.T) {
	b, err := os.ReadFile("static/run/build.js")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^export const FEATURES = \[(.*)\];$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("build.js has no line export const FEATURES = [...];")
	}
	var got []string
	for _, f := range strings.Split(string(m[1]), ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		s, err := strconv.Unquote(strings.ReplaceAll(f, "'", "\""))
		if err != nil {
			t.Fatalf("FEATURES item %s: %v", f, err)
		}
		got = append(got, s)
	}
	if !slices.Equal(got, wasmfile.RuntimeFeatures) {
		t.Errorf("build.js FEATURES = %q, the driver writes %q", got, wasmfile.RuntimeFeatures)
	}
	if !strings.Contains(string(b), "withFeatures(switched, FEATURES)") {
		t.Error("build.js does not add FEATURES to the module it returns")
	}
}

// A build with simd (MARMOT_WASM_SIMD=1 in the driver) must give the page's backend the
// driver's argument, link the simd archives and key the cache by it: a simd object linked
// with a plain cached module, or the reverse, runs code the engine may reject.
func TestBuildJSSIMD(t *testing.T) {
	b, err := os.ReadFile("static/run/build.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	m := regexp.MustCompile(`(?m)^export const SIMD_ARG = '([^']*)';$`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("build.js has no line export const SIMD_ARG = '...';")
	}
	if m[1] != wasmfile.SIMDBackendArg {
		t.Errorf("build.js SIMD_ARG = %q, the driver passes %q", m[1], wasmfile.SIMDBackendArg)
	}
	for _, want := range []string{
		"(simd ? [SIMD_ARG] : [])",   // backendArgsFor
		"backendArgsFor(mode, simd)", // the program's object
		"+ (simd ? ':simd' : '')",    // the archive
		"(simd ? '\\0simd' : '')",    // the cache key
		"this.modes(target, simd)",   // the modes that have simd archives
	} {
		if !strings.Contains(src, want) {
			t.Errorf("build.js lacks %s", want)
		}
	}
}
