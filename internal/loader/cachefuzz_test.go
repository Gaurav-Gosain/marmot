package loader

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
)

// FuzzReadMeta: a package's facts entry with a correct trailer and any
// content. readMeta must not panic, and a hit carries the export hash it
// read.
func FuzzReadMeta(f *testing.F) {
	f.Add([]byte(`{"ExportHash":"e1","Generic":false,"Facts":null}`))
	f.Add([]byte(`{"ExportHash":"e1","Facts":{}}`))
	f.Add([]byte(`null`))
	f.Fuzz(func(t *testing.T, b []byte) {
		st := &incrState{cacheDir: t.TempDir()}
		if err := rootdir.WriteEntry(st.metaPath("k"), b); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(st.exportPath("k"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if m, ok := st.readMeta("k"); ok && m == nil {
			t.Errorf("entry %q: a hit with no facts entry", b)
		}
	})
}
