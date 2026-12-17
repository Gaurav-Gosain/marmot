package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// cardsOne checks one module text and returns its result.
func cardsOne(t *testing.T, src string) *cardsResult {
	t.Helper()
	p := filepath.Join(t.TempDir(), "m.mlir")
	if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	all, err := checkCards([]string{p})
	if err != nil {
		t.Fatal(err)
	}
	return all[p]
}

func readFixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// mutate replaces old with next in function fn of src, once.
func mutate(t *testing.T, src, fn, old, next string) string {
	t.Helper()
	i, j := funcText(t, src, fn)
	body := src[i:j]
	if strings.Count(body, old) != 1 {
		t.Fatalf("%s: %q occurs %d times", fn, old, strings.Count(body, old))
	}
	return src[:i] + strings.Replace(body, old, next, 1) + src[j:]
}

// card_small_root built with MARMOT_WB=cards after the smallRoot fix: every store is covered.
func TestCardsAccepted(t *testing.T) {
	r := cardsOne(t, readFixture(t, "cards_small_root_after.mlir"))
	for _, b := range r.bad {
		t.Error(b)
	}
	if r.covered != 2 {
		t.Errorf("covered %d stores, want 2 (main.set)", r.covered)
	}
}

// Before the fix, set marked one card for the whole 248-byte pair, which can sit in a large
// object: the word at offset 240 has no card.
func TestCardsSmallRootBug(t *testing.T) {
	r := cardsOne(t, readFixture(t, "cards_small_root_before.mlir"))
	if len(r.bad) != 1 || !strings.Contains(r.bad[0], "main.set") || !strings.Contains(r.bad[0], "[240]") {
		t.Fatalf("got %q, want one reject of main.set at offset 240", r.bad)
	}
}

func TestCardsMutants(t *testing.T) {
	src := readFixture(t, "cards_small_root_after.mlir")
	call := "  ^x6:\n    llvm.call @runtime.Gosched() : () -> ()\n"
	store := "llvm.store %v6, %a0 {alignment = 8 : i64}"
	for _, m := range []struct{ name, old, next, want string }{
		{"mark of the wrong word", "%v22 = llvm.getelementptr inbounds %a0[0, 2]", "%v22 = llvm.getelementptr inbounds %a0[0, 0]", "[240]"},
		{"call between mark and store", "  ^x6:\n", call, "[0 240]"},
		{"nocard of a heap type", store, strings.TrimSuffix(store, "}") + `, go.nocard = "*main.node"}`, "go.nocard names"},
		{"copytype of a type with pointers", store, "\"llvm.intr.memmove\"(%a0, %a1, %v2) <{isVolatile = false}> {go.copytype = \"type:main.pair\"} : (!llvm.ptr, !llvm.ptr, i64) -> ()\n    " + store, "names type"},
	} {
		r := cardsOne(t, mutate(t, src, "main.set", m.old, m.next))
		if len(r.bad) == 0 || !strings.Contains(strings.Join(r.bad, "\n"), m.want) {
			t.Errorf("%s: got %q, want a reject with %q", m.name, r.bad, m.want)
		}
	}
}

// Every entry of cards_allow.txt names a function as Func.Name has it and gives a reason.
func TestCardsAllowList(t *testing.T) {
	if len(cardsAllow) == 0 {
		t.Fatal("cards_allow.txt has no entries")
	}
	for fn, e := range cardsAllow {
		if strings.HasPrefix(fn, "@") || e.why == "" || e.needs != "" && !strings.HasPrefix(e.needs, "@") {
			t.Errorf("%s: %+v", fn, e)
		}
	}
	if cardsAllow["runtime.typedmemmove"].needs != "@rt_wbmove" {
		t.Errorf("runtime.typedmemmove: %+v, want needs @rt_wbmove", cardsAllow["runtime.typedmemmove"])
	}
}

// go.nocard naming a type the collector walks makes the bad store of the old set acceptable.
func TestCardsNoCardRooted(t *testing.T) {
	src := readFixture(t, "cards_small_root_before.mlir")
	store := "llvm.store %v6, %a0 {alignment = 8 : i64"
	r := cardsOne(t, mutate(t, src, "main.set", store, store+`, go.nocard = "*runtime.sudog"`))
	for _, b := range r.bad {
		t.Error(b)
	}
	if r.exempt["value: *runtime.sudog"] != 1 {
		t.Errorf("exempt %v, want one store of *runtime.sudog", r.exempt)
	}
}
