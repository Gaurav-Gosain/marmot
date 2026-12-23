package check

import (
	"bytes"
	"encoding/gob"
	"testing"
)

func storeDecodeSeeds(t testing.TB) ([]byte, []byte) {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(&Result{}); err != nil {
		t.Fatal(err)
	}
	run := bytes.Clone(buf.Bytes())
	buf.Reset()
	if err := gob.NewEncoder(&buf).Encode(deadResult{Libs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	return run, buf.Bytes()
}

func TestStoreDecodeSeeds(t *testing.T) {
	run, dead := storeDecodeSeeds(t)
	if err := gob.NewDecoder(bytes.NewReader(run)).Decode(&Result{}); err != nil {
		t.Errorf("run seed: %v", err)
	}
	var d deadResult
	if err := gob.NewDecoder(bytes.NewReader(dead)).Decode(&d); err != nil || len(d.Libs) != 1 || d.Libs[0] != "x" {
		t.Errorf("dead code seed: libs %v, error %v", d.Libs, err)
	}
}

// FuzzStoreDecode: entries of the check store with a correct trailer and
// any content. The gob decoders behind loadRun and getGob must not panic
// on bytes no writer wrote.
func FuzzStoreDecode(f *testing.F) {
	run, dead := storeDecodeSeeds(f)
	f.Add(run)
	f.Add(dead)
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})
	f.Fuzz(func(t *testing.T, b []byte) {
		st := &store{dir: t.TempDir()}
		st.put("kk01", b)
		_ = loadRun(st, "kk01")
		var d deadResult
		_ = getGob(st, "kk01", &d)
	})
}
