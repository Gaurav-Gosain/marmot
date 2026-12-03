package play

import "testing"

// A diagnostic's fixes reach the reply when their edits are in its own file, without
// placeholders.
func TestParseDiagnosticsFixes(t *testing.T) {
	line := `{"kind":"diagnostic","severity":"error","code":"M0014","message":"m",` +
		`"span":{"file":"/tmp/x/main.go","line":12,"col":16,"endLine":12,"endCol":25},"fixes":[` +
		`{"title":"pass a pointer","applicability":"machine-applicable","edits":[{"file":"/tmp/x/main.go","span":{"file":"/tmp/x/main.go","line":12,"col":16,"endLine":12,"endCol":16},"newText":"&"}]},` +
		`{"title":"elsewhere","applicability":"machine-applicable","edits":[{"file":"/tmp/x/other.go","span":{"file":"/tmp/x/other.go","line":1,"col":1,"endLine":1,"endCol":1},"newText":"x"}]},` +
		`{"title":"fill in","applicability":"has-placeholders","edits":[{"file":"/tmp/x/main.go","span":{"file":"/tmp/x/main.go","line":1,"col":1,"endLine":1,"endCol":1},"newText":"..."}]}]}`
	ds, other := parseDiagnostics([]byte(line + "\n"))
	if other != "" || len(ds) != 1 {
		t.Fatalf("diagnostics %v, other %q", ds, other)
	}
	fx := ds[0].Fixes
	if len(fx) != 1 || fx[0].Title != "pass a pointer" || len(fx[0].Edits) != 1 {
		t.Fatalf("fixes %+v: want only the pointer fix", fx)
	}
	if e := fx[0].Edits[0]; e != (FixEdit{Line: 12, Col: 16, EndLine: 12, EndCol: 16, NewText: "&"}) {
		t.Fatalf("edit %+v", e)
	}
}
