package envtab

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// The directories of product code, from the repository root, and the file
// kinds that can read an environment variable.
var (
	productDirs = []string{"internal", "cmd", "lib/src", "runtime", "backend", "verify/ssacheck"}
	codeExts    = []string{".go", ".c", ".h", ".cc", ".cpp", ".hpp", ".def", ".td", ".inc", ".S", ".s", ".m", ".mm", ".mjs", ".js"}
	// A name in a string literal: getenv("MARMOT_X"), os.Getenv("MARMOT_X"),
	// "MARMOT_X=1" in a message or an environment list.
	nameRE = regexp.MustCompile(`"((?:MARMOT|TIER0)_[A-Z0-9_]*[A-Z0-9])[="]`)
)

// readNames returns each MARMOT_* or TIER0_* name that product code has in a
// string literal, with the first file that has it. Tests, test data, build output
// and this package do not count.
func readNames(t *testing.T) map[string]string {
	t.Helper()
	names := map[string]string{}
	for _, top := range productDirs {
		root := filepath.Join("..", "..", filepath.FromSlash(top))
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				switch n := d.Name(); {
				case n == "test" || n == "testdata" || n == "build" || n == "node_modules" || strings.HasPrefix(n, ".") && p != root:
					return filepath.SkipDir
				case filepath.ToSlash(p) == "../../internal/envtab":
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, "_test.go") || !slices.Contains(codeExts, filepath.Ext(p)) {
				return nil
			}
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, m := range nameRE.FindAllSubmatch(data, -1) {
				if _, ok := names[string(m[1])]; !ok {
					names[string(m[1])] = filepath.ToSlash(strings.TrimPrefix(p, "../../"))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return names
}

// TestTable checks that the table lists exactly the variables that product
// code reads, and that no switch is past its date.
func TestTable(t *testing.T) {
	read := readNames(t)
	if len(read) < 100 {
		t.Fatalf("found only %d names in product code: the scan is broken", len(read))
	}
	listed := map[string]bool{}
	for _, v := range Table {
		if listed[v.Name] {
			t.Errorf("%s is in the table twice", v.Name)
		}
		listed[v.Name] = true
		if _, ok := read[v.Name]; !ok {
			t.Errorf("%s is in the table, but no product code reads it: remove it from the table", v.Name)
		}
		if v.Area == "" || v.Note == "" {
			t.Errorf("%s: give it an area and a note", v.Name)
		}
	}
	var missing []string
	for name, file := range read {
		if !listed[name] {
			missing = append(missing, name+" (read in "+file+")")
		}
	}
	slices.Sort(missing)
	for _, m := range missing {
		t.Errorf("%s is not in the table: add it to internal/envtab with its kind, default, area and, for a switch, a date", m)
	}
	checkDates(t, Table, time.Now())
}

// checkDates reports each switch without exactly one of Due and Hold, each
// date that does not parse, and each switch that is past its date on now.
func checkDates(t testing.TB, table []Var, now time.Time) {
	t.Helper()
	for _, v := range table {
		if v.Kind != Switch {
			if v.Due != "" || v.Hold != "" {
				t.Errorf("%s is not a switch: it has no date or hold", v.Name)
			}
			continue
		}
		if (v.Due == "") == (v.Hold == "") {
			t.Errorf("%s: a switch has a date (Due) or the reason it has none (Hold), not both and not neither", v.Name)
			continue
		}
		if v.Due == "" {
			continue
		}
		due, err := time.Parse(time.DateOnly, v.Due)
		if err != nil {
			t.Errorf("%s: due date %q: %v", v.Name, v.Due, err)
			continue
		}
		if now.After(due.AddDate(0, 0, 1)) {
			t.Errorf("%s is past its date (%s): flip it to the default, delete it, or set a new date with a reason", v.Name, v.Due)
		}
	}
}

// TestCheckDates checks that the date check fails on a switch past its date
// and on a switch with no date, and passes the day of the date.
func TestCheckDates(t *testing.T) {
	day := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		v    Var
		now  time.Time
		fail bool
	}{
		{Var{Name: "MARMOT_A", Kind: Switch, Due: "2026-12-18"}, day, false},
		{Var{Name: "MARMOT_A", Kind: Switch, Due: "2026-12-18"}, day.AddDate(0, 0, 2), true},
		{Var{Name: "MARMOT_A", Kind: Switch}, day, true},
		{Var{Name: "MARMOT_A", Kind: Switch, Due: "2026-12-18", Hold: "why"}, day, true},
		{Var{Name: "MARMOT_A", Kind: Switch, Hold: "why"}, day.AddDate(1, 0, 0), false},
		{Var{Name: "MARMOT_A", Kind: Debug, Due: "2026-12-18"}, day, true},
		{Var{Name: "MARMOT_A", Kind: Switch, Due: "18 December"}, day, true},
	} {
		ft := &fakeT{TB: t}
		checkDates(ft, []Var{c.v}, c.now)
		if ft.failed != c.fail {
			t.Errorf("%+v at %s: failed=%v, want %v", c.v, c.now.Format(time.DateOnly), ft.failed, c.fail)
		}
	}
}

// fakeT records Errorf calls.
type fakeT struct {
	testing.TB
	failed bool
}

func (f *fakeT) Helper()                        {}
func (f *fakeT) Errorf(format string, a ...any) { f.failed = true }
