package sysroot

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseIndex(t *testing.T) {
	idx := `Package: libc6
Version: 2.36
Filename: pool/libc6.deb

Package: libc6-dev
Version: 2.36-9
Description: headers
 continued line
Filename: pool/main/g/glibc/libc6-dev_2.36-9_arm64.deb
SHA256: abc

Package: linux-libc-dev
Version: 6.1
Filename: pool/l.deb
SHA256: def
`
	got, err := parseIndex(strings.NewReader(idx), []string{"libc6-dev", "linux-libc-dev"})
	if err != nil {
		t.Fatal(err)
	}
	if got["libc6-dev"]["Filename"] != "pool/main/g/glibc/libc6-dev_2.36-9_arm64.deb" || got["libc6-dev"]["SHA256"] != "abc" ||
		got["linux-libc-dev"]["Version"] != "6.1" || got["libc6"] != nil {
		t.Errorf("got %v", got)
	}
}

// TestUnpackDeb builds a .deb (an ar archive) with a data archive of each
// compression and unpacks it. GNU tar does not detect the compression of
// stdin, so this fails when the tar flag does not match the member name.
func TestUnpackDeb(t *testing.T) {
	var plain bytes.Buffer
	tw := tar.NewWriter(&plain)
	body := []byte("int x;\n")
	tw.WriteHeader(&tar.Header{Name: "./usr/include/x.h", Mode: 0o644, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write(body)
	tw.Close()
	compress := func(t *testing.T, tool string) []byte {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("no %s: %v", tool, err)
		}
		cmd := exec.Command(tool, "-c")
		cmd.Stdin = bytes.NewReader(plain.Bytes())
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v", tool, err)
		}
		return out
	}
	kinds := []struct {
		member string
		data   func(t *testing.T) []byte
	}{
		{"data.tar", func(*testing.T) []byte { return plain.Bytes() }},
		{"data.tar.gz", func(*testing.T) []byte {
			var b bytes.Buffer
			zw := gzip.NewWriter(&b)
			zw.Write(plain.Bytes())
			zw.Close()
			return b.Bytes()
		}},
		{"data.tar.xz", func(t *testing.T) []byte { return compress(t, "xz") }},
		{"data.tar.zst", func(t *testing.T) []byte { return compress(t, "zstd") }},
	}
	for _, k := range kinds {
		t.Run(k.member, func(t *testing.T) {
			dir := t.TempDir()
			if err := unpackDeb(makeDeb(k.member, k.data(t)), dir); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(filepath.Join(dir, "usr", "include", "x.h"))
			if err != nil || string(got) != string(body) {
				t.Errorf("x.h: %q %v", got, err)
			}
		})
	}
	err := unpackDeb(makeDeb("data.tar.bz2", []byte("x")), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "unknown compression") {
		t.Errorf("data.tar.bz2: got %v, want an unknown compression error", err)
	}
	if err := unpackDeb([]byte("nope"), t.TempDir()); err == nil {
		t.Errorf("a non-deb unpacked")
	}
}

// makeDeb is a .deb with the given data member.
func makeDeb(dataName string, data []byte) []byte {
	var deb bytes.Buffer
	deb.WriteString("!<arch>\n")
	member := func(name string, data []byte) {
		fmt.Fprintf(&deb, "%-16s%-12s%-6s%-6s%-8s%-10d`\n", name, "0", "0", "0", "100644", len(data))
		deb.Write(data)
		if len(data)%2 == 1 {
			deb.WriteByte('\n')
		}
	}
	member("debian-binary", []byte("2.0\n"))
	member("control.tar.gz", []byte("x"))
	member(dataName, data)
	return deb.Bytes()
}
