package mgo

import "testing"

// TestRedundantTry: return call? lowers to return call, and Gen reports
// the ? as redundant (M0402) without failing.
func TestRedundantTry(t *testing.T) {
	src := "package p\n\nimport \"os\"\n\nfunc load(p string) ([]byte, error) {\n\treturn os.ReadFile(p)?\n}\n\nfunc keep(p string) ([]byte, error) {\n\tb := os.ReadFile(p)?\n\treturn b, nil\n}\n"
	outs, err := Gen([]File{{Name: "/m/a.mgo", Src: []byte(src)}}, func(s []Site) (map[Site]Result, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(outs) != 1 || len(outs[0].Warnings) != 1 {
		t.Fatalf("warnings %v, want one", outs)
	}
	if w := outs[0].Warnings[0]; w.Code != CodeRedundant || w.Line != 6 || w.Col != 23 {
		t.Errorf("warning %+v, want M0402 at 6:23", w)
	}
}
