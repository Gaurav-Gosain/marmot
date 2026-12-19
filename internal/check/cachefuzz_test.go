package check

import (
	"bytes"
	"encoding/gob"
	"testing"
)

// FuzzStoreDecode: entries of the check store with a correct trailer and
// any content. The gob decoders behind loadRun and getGob must not panic
// on bytes no writer wrote.
func FuzzStoreDecode(f *testing.F) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(&Result{}); err != nil {
		f.Fatal(err)
	}
	f.Add(buf.Bytes())
	buf.Reset()
	if err := gob.NewEncoder(&buf).Encode(deadResult{Libs: []string{"x"}}); err != nil {
		f.Fatal(err)
	}
	f.Add(buf.Bytes())
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		st := &store{dir: t.TempDir()}
		st.put("kk01", b)
		_ = loadRun(st, "kk01")
		var d deadResult
		_ = getGob(st, "kk01", &d)
	})
}
