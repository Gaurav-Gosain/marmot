package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

// TestNewestRun: the report picks the run file with the newest date, and reads it gzipped.
func TestNewestRun(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"2026-12-01-apple-m3-max.json.gz", "2026-12-19-amd-ryzen-9.json.gz", "2026-12-05-amd-ryzen-9.json.gz", "2026-12-30-notes.txt"} {
		var b bytes.Buffer
		zw := gzip.NewWriter(&b)
		zw.Write([]byte(n))
		zw.Close()
		if err := os.WriteFile(filepath.Join(dir, n), b.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := newestRun(dir)
	if filepath.Base(p) != "2026-12-19-amd-ryzen-9.json.gz" {
		t.Fatalf("newestRun = %s", p)
	}
	data, err := readRun(p)
	if err != nil || string(data) != "2026-12-19-amd-ryzen-9.json.gz" {
		t.Errorf("readRun = %q, %v", data, err)
	}
	if newestRun(t.TempDir()) != "" {
		t.Error("newestRun of an empty dir is not empty")
	}
}
