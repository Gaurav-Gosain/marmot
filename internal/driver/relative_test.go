package driver

import (
	"bytes"
	"debug/dwarf"
	"debug/elf"
	"encoding/binary"
	"fmt"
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
	if err := b.resolveUserLines([]string{obj}, nil, nil); err == nil || !strings.Contains(err.Error(), "unresolved relative file ID") {
		t.Fatalf("missing file ID did not stop the build: %v", err)
	}
	if err := b.resolveUserLines([]string{obj}, bases, nil); err != nil {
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
	if has, err := readLineBases(path, bases); err != nil || !has || bases[id].Line != 3 {
		t.Fatalf("missing base: %v %v", bases, err)
	}
	bases[id] = codegen.LineBase{File: "b.go", Line: 3}
	if _, err := readLineBases(path, bases); err == nil {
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
			if !strings.Contains(path, codegen.RelativeFilePrefix) && strings.HasPrefix(row.File.Name, codegen.RelativeFilePrefix) {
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

const probeSource = `package main
import "runtime"
//go:noinline
func probe() {
	_, file, line, _ := runtime.Caller(0)
	println(file, line)
}
`

func probeFileID(t *testing.T, root, path string) string {
	t.Helper()
	bases := make(map[string]codegen.LineBase)
	files, err := filepath.Glob(filepath.Join(cacheDir(root), "mlir", "*.mlir"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if _, err := readLineBases(f, bases); err != nil {
			t.Fatal(err)
		}
	}
	for id, base := range bases {
		if base.File == path {
			return id
		}
	}
	t.Fatal("missing helper ID")
	return ""
}

// A //line directive can name the exact ID of a live helper. Shifting the
// helper must affect only its own line, even when both live in one object.
func TestInstancePartLinePaths(t *testing.T) {
	root, src, write, run := instanceFixture(t)
	t.Setenv("MARMOT_DWARF", "raw")
	t.Setenv("MARMOT_TIER1", "0")
	const dir = "__marmot-rel__"
	write(dir+"/go.mod", "module example.org/path\n\ngo 1.24\n")
	const entry = `package main
import "runtime"
func main() { probe(); directed() }
//go:noinline
func directed() {
//line %s:731
	_, file, line, _ := runtime.Caller(0)
	println(file, line)
}
`
	path := filepath.Join(src, dir, "helper.go")
	write(dir+"/helper.go", probeSource)
	write(dir+"/main.go", fmt.Sprintf(entry, "ordinary.go"))
	first, _ := run(dir, path+" 5\n"+filepath.Join(src, dir, "ordinary.go")+" 731")
	id := probeFileID(t, root, path)
	write(dir+"/main.go", fmt.Sprintf(entry, id))
	for _, tier := range []string{"0", "sync"} {
		t.Setenv("MARMOT_TIER1", tier)
		for move := range 2 {
			write(dir+"/helper.go", strings.Repeat("\n", move)+probeSource)
			for pass := range 2 {
				b, log := run(dir, fmt.Sprintf("%s %d\n%s 731", path, 5+move, id))
				if pass == 1 && (!strings.Contains(log, "compiled 0 of ") || tier == "sync" && strings.Contains(log, " 0 tier 1 objects")) {
					t.Fatalf("expected warm build\n%s", log)
				}
				checkUserDWARF(t, b.out, path, 5+move)
				checkUserDWARF(t, b.out, id, 731)
			}
		}
	}
	// Remove the fragment after compilation. A successful link without
	// the helper's fragment would silently give Caller an empty file.
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("TMPDIR", t.TempDir())
	backend := filepath.Join(root, "build", "bin", "marmot-backend")
	if err := os.Rename(backend, backend+".real"); err != nil {
		t.Fatal(err)
	}
	const drop = `#!/bin/sh
set -eu
"$0.real" "$@"
for fragment in "$TMPDIR"/marmot-*/m*.o.pcln; do
	if grep -q '^F.*main\.probe$' "$fragment"; then
		rm "$fragment"
	fi
done
`
	if err := os.WriteFile(backend, []byte(drop), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := build1(first.cfg); err == nil || !strings.Contains(err.Error(), "missing PC fragment") {
		t.Fatalf("missing live fragment: %v", err)
	}
}

func TestInstancePartMissingFragment(t *testing.T) {
	b := build{work: t.TempDir()}
	main := filepath.Join(b.work, "main.o")
	extra := main + ".1.o"
	other := filepath.Join(b.work, "other.o")
	if err := os.WriteFile(main+".parts", []byte(main+"\n"+extra+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(main+".pcln", []byte("P\tfile.go\n"), 0600); err != nil {
		t.Fatal(err)
	}
	required := map[string]bool{main: true}
	objs := expandParts([]string{other, main}, required)
	if err := b.resolveUserLines(objs, nil, required); err == nil || !strings.Contains(err.Error(), extra+".pcln") {
		t.Fatalf("missing fallback fragment: %v", err)
	}
	if err := os.WriteFile(extra+".pcln", []byte("P\tfile.go\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.resolveUserLines(objs, nil, required); err != nil {
		t.Fatal(err)
	}
}

func TestInstancePartLinkFragments(t *testing.T) {
	_, src, write, run := instanceFixture(t)
	t.Setenv("MARMOT_TIER1", "0")
	write("go.mod", "module example.org/link\n\ngo 1.24\n")
	const program = `package main
import "runtime"
func main() { probe() }
//go:noinline
func probe() {
	_, file, line, _ := runtime.Caller(0)
	println(file, line)
}
`
	write("main.go", program)
	path := filepath.Join(src, "main.go")
	first, _ := run(".", path+" 6")
	t.Setenv("TMPDIR", t.TempDir())

	// Remove only a resolved work file, after resolveUserLines has run.
	var removed string
	testBeforeLink = func(string) {
		files, err := filepath.Glob(filepath.Join(os.TempDir(), "marmot-*", "m*.o.pcln"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte("\tmain.probe\n")) && bytes.Contains(data, []byte("P\t"+path+"\n")) {
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				removed = file
				return
			}
		}
		t.Fatal("missing resolved probe fragment")
	}
	t.Cleanup(func() { testBeforeLink = nil })
	_, err := build1(first.cfg)
	testBeforeLink = nil
	if removed == "" || err == nil || !strings.Contains(err.Error(), removed) || !strings.Contains(err.Error(), "required PC table") {
		t.Errorf("removed %q before link: %v", removed, err)
	}

	// Remove it after writeFragList instead. Let the real tool read the list.
	tool := first.pclnTool()
	if err := os.Rename(tool, tool+".real"); err != nil {
		t.Fatal(err)
	}
	const drop = `#!/bin/sh
set -eu
while IFS= read -r fragment; do
	if grep -q "^F.*$DROP_SYMBOL$" "$fragment"; then
		rm "$fragment"
		echo "$fragment" > "$2.dropped"
		break
	fi
done < "$2"
exec "$0.real" "$@"
`
	if err := os.WriteFile(tool, []byte(drop), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("DROP_SYMBOL", "main.probe")
	if _, err := build1(first.cfg); err == nil || !strings.Contains(err.Error(), ".pcln: cannot read") {
		t.Errorf("lost listed fragment: %v", err)
	}

	// A missing optional fragment must not cost probe its lines.
	t.Setenv("DROP_SYMBOL", "runtime.Caller")
	b, _ := run(".", path+" 6")
	if !fileExists(filepath.Join(b.work, "pcln.frags.dropped")) {
		t.Fatal("did not remove the optional fragment")
	}

	// The directive excludes this file from relative lines. No package
	// needs a helper fragment now, so the tool is still best effort.
	write("main.go", "//line ordinary.go:1\n"+program)
	t.Setenv("DROP_SYMBOL", "main.probe")
	var log bytes.Buffer
	cfg := first.cfg
	cfg.Stderr = &log
	if _, err := build1(cfg); err != nil || !strings.Contains(log.String(), ".pcln: cannot read") {
		t.Errorf("optional fragment: %v\n%s", err, log.String())
	}
}

// A block directive can put a second P record inside a single filename.
// A later file would then use the wrong index, even without grouping.
func TestInstancePartBlockLines(t *testing.T) {
	root, src, write, run := instanceFixture(t)
	// Check the version 3 header itself. Stack maps extend it to 4 or 6.
	t.Setenv("MARMOT_STACKMAPS", "0")
	t.Setenv("MARMOT_STACKMAPS_LLVM", "0")
	t.Setenv("MARMOT_TIER1", "0")
	write("go.mod", "module example.org/path\n\ngo 1.24\n")
	write("helper.go", probeSource)
	const entry = `package main
import "runtime"
func main() { probe(); directed(); zafter() }
//go:noinline
func directed() {
/*line %s:731*/ _, file, line, _ := runtime.Caller(0)
	println(file, line)
}
//line ordinary.go:900
//go:noinline
func zafter() {
	_, file, line, _ := runtime.Caller(0)
	println(file, line)
}
`
	path := filepath.Join(src, "helper.go")
	want := func(name string) string {
		return path + " 5\n" + name + " 731\n" + filepath.Join(src, "ordinary.go") + " 902"
	}
	write("main.go", fmt.Sprintf(entry, "regular.go"))
	first, _ := run(".", want(filepath.Join(src, "regular.go")))
	id := probeFileID(t, root, path)
	literal := strings.Repeat(codegen.LiteralFilePrefix, 3) + id
	for _, part := range []string{"0", "1"} {
		t.Setenv("MARMOT_USER_PART", part)
		for _, tier := range []string{"0", "sync"} {
			t.Setenv("MARMOT_TIER1", tier)
			write("main.go", fmt.Sprintf(entry, "first\nP\t"+id))
			if tier == "0" {
				// A stripped build can cache these locations without fragments.
				// Its cache must not bypass the check on the same source.
				cfg := first.cfg
				cfg.Strip = true
				if _, err := build1(cfg); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := build1(first.cfg); err == nil || !strings.Contains(err.Error(), "filename contains a line break") || strings.Contains(err.Error(), "\nP\t") {
				t.Fatalf("grouping %s, tier %s: %v", part, tier, err)
			}
			write("main.go", fmt.Sprintf(entry, literal))
			for _, version := range []uint32{2, 3} {
				t.Setenv("MARMOT_PCLN_VERSION", fmt.Sprint(version))
				b, log := run(".", want(literal))
				table, err := os.ReadFile(filepath.Join(b.work, "pcln.bin"))
				if err != nil || len(table) < 12 || string(table[:8]) != "MRMTPCLN" || binary.LittleEndian.Uint32(table[8:]) != version {
					t.Fatalf("expected PC table version %d: %v\n%s", version, err, log)
				}
				if tier == "sync" && version == 3 && strings.Contains(log, " 0 tier 1 objects") {
					t.Fatalf("expected optimized objects\n%s", log)
				}
			}
		}
	}
}
