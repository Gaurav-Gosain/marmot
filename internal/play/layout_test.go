package play

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/wasmfile"
)

func uleb(b []byte, v uint64) []byte {
	for {
		c := byte(v & 0x7f)
		v >>= 7
		if v != 0 {
			c |= 0x80
		}
		b = append(b, c)
		if v == 0 {
			return b
		}
	}
}

// layoutModule: a data section with .rodata at 1024 (40 bytes), .data at
// 1064 and the layout record at 3000 (the tag, then {1, 0}); the addresses
// take two LEB128 bytes, so the readers' signed decoding is exercised. A
// name section names the segments (subsection 9) when names is set.
func layoutModule(names bool) []byte {
	seg := func(addr int, data []byte) []byte {
		b := []byte{0, 0x41}
		for { // signed LEB128 of a positive address
			c := byte(addr & 0x7f)
			addr >>= 7
			if addr == 0 && c&0x40 == 0 {
				b = append(b, c)
				break
			}
			b = append(b, c|0x80)
		}
		b = append(b, 0x0b)
		return append(uleb(b, uint64(len(data))), data...)
	}
	rec := append([]byte(wasmfile.LayoutTag), 1, 0, 0, 0, 0, 0, 0, 0)
	data := uleb(nil, 3)
	data = append(data, seg(1024, bytes.Repeat([]byte{'c', 0}, 20))...)
	data = append(data, seg(1064, []byte{1, 2, 3, 4})...)
	data = append(data, seg(3000, rec)...)
	ss := []wasmfile.Section{{ID: 11, Data: data}}
	if names {
		sub := uleb(nil, 3)
		for i, n := range []string{".rodata", ".data", "marmot_wasmlayout"} {
			sub = uleb(sub, uint64(i))
			sub = append(uleb(sub, uint64(len(n))), n...)
		}
		name := append(uleb(nil, 4), "name"...)
		name = append(uleb(append(name, 9), uint64(len(sub))), sub...)
		ss = append(ss, wasmfile.Section{ID: wasmfile.SecCustom, Data: name})
	}
	return wasmfile.Encode(ss)
}

// The page's in-browser build links with wasm-ld and binaryen, not the driver, so it writes the
// runtime's layout record itself (build.js rodataBounds). It must write what the driver writes
// (wasmfile.RodataBounds), leave a module without segment names as it is, and run between the
// link and binaryen. Without the record the collector scans constant data for heap addresses.
func TestBuildJSRodataBounds(t *testing.T) {
	src, err := os.ReadFile("static/run/build.js")
	if err != nil {
		t.Fatal(err)
	}
	s := string(src)
	call, link, sw := strings.Index(s, "rodataBounds(linked.out)"), strings.Index(s, "step('link'"), strings.Index(s, "const switched =")
	if call < 0 || link < 0 || sw < 0 || call < link || call > sw {
		t.Error("build.js does not call rodataBounds(linked.out) between the link and binaryen")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("no node")
	}
	for _, names := range []bool{true, false} {
		m := layoutModule(names)
		dir := t.TempDir()
		in, out := filepath.Join(dir, "in.wasm"), filepath.Join(dir, "out.wasm")
		if err := os.WriteFile(in, m, 0o644); err != nil {
			t.Fatal(err)
		}
		res, err := exec.Command(node, "static/run/layout_test.mjs", in, out).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, res)
		}
		js, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := wasmfile.RodataBounds(m)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]string{true: "written", false: "unchanged"}[ok]; strings.TrimSpace(string(res)) != want || ok != names {
			t.Errorf("names %v: build.js %s, the driver wrote %v", names, strings.TrimSpace(string(res)), ok)
		}
		if !bytes.Equal(js, m) {
			t.Errorf("names %v: build.js and the driver write different modules", names)
		}
		if lo, hi, found, _ := wasmfile.LayoutRecord(js); names && (!found || lo != 1024 || hi != 1064) {
			t.Errorf("record [%d, %d) found %v, want [1024, 1064)", lo, hi, found)
		}
	}
}
