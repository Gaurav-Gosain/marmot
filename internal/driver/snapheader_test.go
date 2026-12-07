package driver

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestSnapHeaderGenerated checks that runtime/core/src/snap_header.h is
// the text snapHeaderC renders from snapHeader, the single source of the
// snapshot header. MARMOT_UPDATE_SNAPHDR=1 writes it.
func TestSnapHeaderGenerated(t *testing.T) {
	const path = "../../runtime/core/src/snap_header.h"
	want := snapHeaderC()
	if os.Getenv("MARMOT_UPDATE_SNAPHDR") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Errorf("%s is not the text of snapHeader: run MARMOT_UPDATE_SNAPHDR=1 go test -run TestSnapHeaderGenerated ./internal/driver\ngot:\n%s\nwant:\n%s", path, got, want)
	}
}

// TestSnapHeaderLayout checks the header that assembleSnap writes against
// snap_data as the C compiler sees it (runtime/core/src/snap_header.h): the
// same number of words, and each pointer field X holds the label .Lsnap_X.
// When the recorded inputs table was put inside the header, apply read the
// first input (GODEBUG) as the os.Args[0] slots and crashed at start (bug
// class: a table layout shared by Go and C).
func TestSnapHeaderLayout(t *testing.T) {
	src, err := os.ReadFile("../../runtime/core/src/snap_header.h")
	if err != nil {
		t.Fatal(err)
	}
	end := bytes.Index(src, []byte("} snap_data;"))
	start := bytes.LastIndex(src[:max(end, 0)], []byte("typedef struct {\n"))
	if end < 0 || start < 0 {
		t.Fatal("no snap_data struct in snap_header.h")
	}
	body := string(src[start+len("typedef struct {\n") : end])
	consts := map[string]int{}
	for _, c := range regexp.MustCompile(`(SNAP_\w+) = (\d+)`).FindAllSubmatch(src, -1) {
		consts[string(c[1])], _ = strconv.Atoi(string(c[2]))
	}
	// The C fields in order, one name per 8-byte word.
	var fields []string
	for line := range strings.SplitSeq(body, "\n") {
		decl, _, _ := strings.Cut(line, ";")
		decl, _, _ = strings.Cut(decl, "//")
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		for name := range strings.SplitSeq(decl[strings.LastIndexAny(decl[:strings.IndexAny(decl+",", ",")], " *")+1:], ",") {
			name = strings.TrimSpace(name)
			n := 1
			if a := regexp.MustCompile(`^(\w+)\[(\w+)\]$`).FindStringSubmatch(name); a != nil {
				name = a[1]
				if n = consts[a[2]]; n == 0 {
					n, _ = strconv.Atoi(a[2])
				}
			}
			for range n {
				fields = append(fields, name)
			}
		}
	}
	if len(fields) < 10 {
		t.Fatalf("snap_data parsed as %v", fields)
	}
	d := &snapDump{
		inputs: []snapInput{{key: "GODEBUG", hash: 1}, {key: "HOME", hash: 2}},
		globs:  []snapGlob{{imageOff: 64, size: 16, data: make([]byte, 16), rels: []snapRel{{word: 0, kind: 3}}}},
	}
	dir := t.TempDir()
	sPath := filepath.Join(dir, "snap.s")
	b := &build{goos: "linux"}
	_ = b.assembleSnap(d, sPath, filepath.Join(dir, "snap.o"), false) // the assembler may be missing here
	text, err := os.ReadFile(sPath)
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(text), ".Lsnap_tab:\n")
	if !ok {
		t.Fatal("no .Lsnap_tab in the assembly")
	}
	// The header: the words before the first label after .Lsnap_tab.
	var words []string
	for line := range strings.SplitSeq(after, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasSuffix(line, ":") {
			break
		}
		if v, ok := strings.CutPrefix(line, ".quad "); ok {
			for w := range strings.SplitSeq(v, ",") {
				words = append(words, strings.TrimSpace(w))
			}
		}
	}
	if len(words) != len(fields) {
		t.Fatalf("the header has %d words, snap_data %d: %v against %v", len(words), len(fields), words, fields)
	}
	for i, f := range fields {
		label := strings.HasPrefix(words[i], ".Lsnap_")
		if label && words[i] != ".Lsnap_"+f {
			t.Errorf("snap_data.%s (word %d) holds %s", f, i, words[i])
		}
		if !label && strings.Contains(string(text), ".Lsnap_"+f+":") {
			t.Errorf("snap_data.%s (word %d) holds %s, not the label .Lsnap_%s", f, i, words[i], f)
		}
	}
	if words[0] != strconv.FormatUint(snapMagic, 10) {
		t.Errorf("word 0 is %s, not the magic", words[0])
	}
}
