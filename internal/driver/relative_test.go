package driver

import (
	"bytes"
	"debug/dwarf"
	"debug/elf"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

func TestInstancePartLines(t *testing.T) {
	id := codegen.RelativeFilePrefix
	bases := map[string]codegen.LineBase{
		id + "a": {File: "pkg/main.go", Line: 50},
		id + "b": {File: "pkg/main.go", Line: 100},
	}
	text := "P\tlib.go\nP\t" + id + "a\nP\t" + id + "b\nF\t90\tf\n" +
		"R\t0\t1\t1\nR\t3\t0\t1\nR\t9\t3\t2\nR\t19\t9\t0\n" +
		"N\t0\t2\t2\tg\nG\t0\t4\nN\t1\t1\t5\th\nG\t2\t4\nM\t1\t01\nS\t0\t0\n"
	want := "P\tlib.go\nP\tpkg/main.go\nP\tpkg/main.go\nF\t90\tf\n" +
		"R\t0\t50\t1\nR\t3\t0\t1\nR\t9\t102\t2\nR\t19\t9\t0\n" +
		"N\t0\t2\t101\tg\nG\t0\t4\nN\t1\t1\t54\th\nG\t2\t4\nM\t1\t01\nS\t0\t0\n"
	b := build{work: t.TempDir()}
	obj := filepath.Join(b.work, "m.o")
	cache := filepath.Join(b.work, "cached")
	if err := os.WriteFile(cache, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(cache, obj+".pcln"); err != nil {
		t.Fatal(err)
	}
	if err := b.resolveUserLines([]string{obj}, nil); err == nil || !strings.Contains(err.Error(), "unresolved relative file ID") {
		t.Fatalf("missing file ID did not stop the build: %v", err)
	}
	if err := b.resolveUserLines([]string{obj}, bases); err != nil {
		t.Fatal(err)
	}
	for path, expected := range map[string]string{cache: text, obj + ".pcln": want} {
		if got, err := os.ReadFile(path); err != nil || string(got) != expected {
			t.Fatalf("%s: %v\n%s", path, err, got)
		}
	}
	for _, bad := range []string{"R\t0\t4294967295\t1", "N\t0\t2\t4294967295\tf", "R\t0\t1\t3", "N\t0\t-1\t1\tf"} {
		if _, err := resolveFragment([]byte(text+bad+"\n"), bases); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestInstancePartLineHeader(t *testing.T) {
	const id = codegen.RelativeFilePrefix + "a"
	header := codegen.LineBasesHeader + `{"` + id + `":{"File":"a.go","Line":3}}` + "\n"
	path := filepath.Join(t.TempDir(), "a.mlir")
	body := bytes.Repeat([]byte("!llvm.struct<(ptr, i64)>\n"), 10)
	if err := writeModuleFile(path, []byte(escHeader+"tags\n"), [][]byte{[]byte(partsHeader + "2\n"), []byte(header), body}); err != nil {
		t.Fatal(err)
	}
	bases := make(map[string]codegen.LineBase)
	if err := readLineBases(path, bases); err != nil || bases[id].Line != 3 {
		t.Fatalf("missing base: %v %v", bases, err)
	}
	bases[id] = codegen.LineBase{File: "b.go", Line: 3}
	if err := readLineBases(path, bases); err == nil {
		t.Fatal("accepted conflicting bases")
	}
}

func checkUserDWARF(t *testing.T, exe, path string, line int) {
	t.Helper()
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	d, err := f.DWARF()
	if err != nil {
		t.Fatal(err)
	}
	r := d.Reader()
	found := false
	for {
		unit, err := r.Next()
		if err != nil {
			t.Fatal(err)
		}
		if unit == nil {
			break
		}
		r.SkipChildren()
		if unit.Tag != dwarf.TagCompileUnit {
			continue
		}
		rows, err := d.LineReader(unit)
		if err != nil {
			t.Fatal(err)
		}
		if rows == nil {
			continue
		}
		for {
			var row dwarf.LineEntry
			err := rows.Next(&row)
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if row.EndSequence || row.File == nil {
				continue
			}
			if strings.Contains(row.File.Name, codegen.RelativeFilePrefix) {
				t.Fatalf("unresolved DWARF file %q", row.File.Name)
			}
			if strings.HasSuffix(row.File.Name, path) && row.Line == line {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("DWARF has no row for %s:%d", path, line)
	}
}
