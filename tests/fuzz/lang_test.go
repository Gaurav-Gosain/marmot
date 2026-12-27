package main

import (
	"crypto/sha256"
	"fmt"
	"go/importer"
	"go/token"
	"strings"
	"testing"
)

func saveGeneratorFlags(t *testing.T) {
	t.Helper()
	lang, ext, ext2, ext3, mem, interp := *flLang, *flExt, *flExt2, *flExt3, *flMem, *flIntp
	t.Cleanup(func() {
		*flLang, *flExt, *flExt2, *flExt3, *flMem, *flIntp = lang, ext, ext2, ext3, mem, interp
	})
}

// Hash the exact concatenated -print output from before -lang. Even an extra
// random draw or a change in whitespace would change the seed corpus.
func TestLangOff(t *testing.T) {
	if *flLang {
		t.Fatal("-lang must default to false")
	}
	saveGeneratorFlags(t)
	for _, tc := range []struct {
		name                    string
		ext2, ext3, mem, interp bool
		want                    string
	}{
		{"default", true, true, true, false, "4db09bf022ed5fc5873ca5a75328c02c7c3e98c16a7eed0e3a10f83d3e7f9853"},
		{"interp", false, true, true, true, "03c0167511d3f9c882a4d1a886da1a073f75c53552c6834918c3270291a828d5"},
		{"base", false, false, true, false, "4312afd3c8adb25fbba6036ff28968686389054ccc71803b4678d0c87902c10d"},
		{"noMem", true, true, false, false, "f524382ed3adf56a545d7dd447396a32faff3ddbb2d15fdf8a1ec62c2902e7d9"},
	} {
		*flExt2, *flExt3, *flMem, *flIntp = tc.ext2, tc.ext3, tc.mem, tc.interp
		h := sha256.New()
		for _, seed := range []int64{1, 2, 3, 4, 5, 31, 99, 4251, 99999, -7} {
			h.Write([]byte(program(seed)))
		}
		if got := fmt.Sprintf("%x", h.Sum(nil)); got != tc.want {
			t.Errorf("%s source digest = %s, want %s", tc.name, got, tc.want)
		}
	}
}

func TestLangPrograms(t *testing.T) {
	saveGeneratorFlags(t)
	*flLang = true
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
	for seed := int64(1); seed <= 32; seed++ {
		*flExt, *flExt2, *flExt3 = seed&1 != 0, seed&2 != 0, seed&4 != 0
		*flIntp = !*flExt2 && seed&8 != 0
		src := program(seed)
		if src != program(seed) || parseProgram(src, imp) == nil {
			t.Fatalf("seed %d produced different source or failed to type-check:\n%s", seed, src)
		}
		for _, mark := range []string{"range iter {", "continue outer", "break outer", "goto done", "lang-range-exhaust",
			"case T:", "langEditor[T].change", "lang-word", "lang-int64",
			"clear(alias)", "clear(s[", "lang-arrays", "lang-string",
			"lang-shift", "lang-f32", "lang-f64", "lang-complex",
			"lang-wrap-i8", "lang-wrap-i16", "lang-wrap-i32", "lang-wrap-i64",
			"lang-unwind", "lang-shapes", "lang-promoted", "lang-loop", "lang-order",
			"lang-compare", "lang-overlap", "lang-select", "lang-division", "lang-nan"} {
			if !strings.Contains(src, mark) {
				t.Errorf("seed %d lacks %q", seed, mark)
			}
		}
	}
}

// Numeric fields in failures are normalized. Keep labels distinct after that step.
func TestLangLabels(t *testing.T) {
	saveGeneratorFlags(t)
	*flLang = true
	seen := map[string]bool{}
	for line := range strings.SplitSeq(program(3), "\n") {
		_, rest, ok := strings.Cut(line, `println("lang-`)
		if !ok {
			continue
		}
		label, _, _ := strings.Cut(rest, `"`)
		key := number.ReplaceAllString("lang-"+label, "#")
		if seen[key] {
			t.Errorf("duplicate observation %q", key)
		}
		seen[key] = true
	}
}

func TestLangReduce(t *testing.T) {
	saveGeneratorFlags(t)
	*flLang, *flExt, *flExt2, *flExt3 = true, false, false, false
	src := program(3)
	for _, tc := range []struct{ label, call, stmt string }{
		{"lang-range-goto", "langRange(", "goto done"},
		{"lang-complex", "langComplex(", "imag(c)"},
		{"lang-arrays", "langArrays(", "clear(alias)"},
		{"lang-word", "langDispatch(", "case T:"},
		{"lang-unwind", "langRecovered(", "panic(&langFault"},
		{"lang-shapes", "langShapes(", "b.pair[U]"},
		{"lang-promoted", "langPromoted(", "langIface.add("},
		{"lang-loop", "langLoop(", "goto update"},
		{"lang-order", "langOrder(", "m[key(3)]"},
		{"lang-compare", "langCompare(", "langEqual(a, b)"},
		{"lang-overlap", "langOverlap(", "alias[i+1]"},
		{"lang-select", "langSelect(", "channel(2, nil)"},
		{"lang-division", "langDivision(", "q >> count"},
		{"lang-nan", "langNaN(", "min(v, nan,"},
	} {
		keep := func(s string) bool {
			return strings.Contains(s, `println("`+tc.label+`", `+tc.call) && strings.Contains(s, tc.stmt)
		}
		got, note := shrink(t.Context(), src, "", 200, keep)
		if !keep(got) || len(got) >= len(src) || strings.Contains(got, "lang-range-exhaust") || parseProgram(got, nil) == nil {
			t.Fatalf("failed to isolate %s%s:\n%s", tc.label, note, got)
		}
	}
}

func TestLangObservationOrder(t *testing.T) {
	saveGeneratorFlags(t)
	*flLang = true
	// Check both template sets, including the interpreter's builtin prints.
	for _, interp := range []bool{false, true} {
		*flExt2, *flIntp = !interp, interp
		seen := map[string]bool{}
		for seed := int64(1); seed <= 128; seed++ {
			src := program(seed)
			for _, bad := range []string{"cap(s)", "len(s[:hi]), s[lo]", "str[lo:], str[hi]", "p.w, p.area()", "100/d, 100%d", "1<<n, -8>>n"} {
				if strings.Contains(src, bad) {
					t.Fatalf("seed %d still emits %q", seed, bad)
				}
			}
			if !strings.Contains(src, `println("sd", sdOK, sdBad, sdCount)`) {
				t.Fatalf("seed %d must finish both calls before reading sdCount", seed)
			}
			for line := range strings.SplitSeq(src, "\n") {
				for call, tie := range map[string]string{"sort.Slice(ps": "ps[i].b < ps[j].b", "slices.SortFunc(ps": "cmp.Compare(x.b, y.b)"} {
					if strings.Contains(line, call) {
						seen[call] = true
						if !strings.Contains(line, tie) {
							t.Fatalf("seed %d lacks a tie-breaker in %s", seed, line)
						}
					}
				}
			}
			if strings.Contains(src, "first := str[lo:]") {
				seen["string"] = true
			}
			if seen["string"] && (interp || len(seen) == 3) {
				break
			}
		}
		if !seen["string"] || !interp && len(seen) != 3 {
			t.Errorf("incomplete template coverage with -interp=%t: %v", interp, seen)
		}
	}
}

func TestLangLibrary(t *testing.T) {
	saveGeneratorFlags(t)
	*flLang, *flExt2, *flIntp = true, true, false
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
	var all strings.Builder
	// The two cycles cover every operation with every layout.
	for seed := int64(1); seed <= 45; seed++ {
		*flExt3 = seed%2 == 0
		src := program(seed)
		if !strings.Contains(src, `println("lang-library", langLibrary(`) || parseProgram(src, imp) == nil {
			t.Fatalf("seed %d lacks a valid library call:\n%s", seed, src)
		}
		all.WriteString(src)
	}
	for _, call := range []string{"slices.SortFunc", "slices.SortStableFunc", "slices.BinarySearchFunc",
		"slices.IndexFunc", "slices.Collect", "slices.Sorted", "slices.Chunk", "slices.Insert", "slices.Delete",
		"slices.Compact", "slices.Reverse", "maps.Keys", "maps.Values", "maps.Collect", "maps.Clone",
		"maps.DeleteFunc", "cmp.Compare", "cmp.Or", "iter.Pull", "sync.OnceValue", "atomic.Pointer",
		"runtime.GC", "runtime.Callers"} {
		if !strings.Contains(all.String(), call) {
			t.Errorf("missing %s", call)
		}
	}
}

func TestInstanceEdit(t *testing.T) {
	imp := importer.ForCompiler(token.NewFileSet(), "source", nil)
	for _, src := range []string{
		"package main\nfunc main() {}",
		"package main\nimport \"slices\"\nfunc main() { slices.Sort([]int{}) }",
	} {
		edited := instanceEdit(src)
		if parseProgram(edited, imp) == nil || !strings.Contains(edited, ".Reverse(s)") ||
			strings.Count(edited, `"slices"`) != 1 {
			t.Fatalf("invalid instance edit:\n%s", edited)
		}
	}
}
