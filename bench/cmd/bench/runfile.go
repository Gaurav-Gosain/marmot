package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// A run file is the results file of one whole run, gzipped, for the repository:
// bench/runs/DATE-CPUSLUG.json.gz. The report reads one run file, so the rows of one table come
// from one machine and one run.

var slugJunk = regexp.MustCompile(`[^a-z0-9]+`)

// cpuSlug makes a file name part from the CPU model: lower case, words joined by "-".
func cpuSlug(cpu string) string {
	s := strings.Trim(slugJunk.ReplaceAllString(strings.ToLower(cpu), "-"), "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		s = "unknown-cpu"
	}
	return s
}

// scrub replaces the strings that name this machine, its user or its directories with fixed
// words. The longest string goes first, so a home directory inside the root is replaced as part
// of the root.
func scrub(data []byte, names map[string]string) []byte {
	keys := make([]string, 0, len(names))
	for k := range names {
		if len(strings.TrimSpace(k)) >= 3 {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool { return len(keys[i]) > len(keys[j]) })
	for _, k := range keys {
		data = bytes.ReplaceAll(data, []byte(k), []byte(names[k]))
	}
	return data
}

// writeRunFile writes f as a run file into dir. It replaces root, home, host and user in the
// text, then refuses to write when privateStrings still finds one.
func writeRunFile(dir string, f File, root, home, host, user string) (string, error) {
	if user == "root" {
		user = "" // the placeholder ROOT has the name, and privateStrings finds /root/ already
	}
	data, err := json.MarshalIndent(f, "", " ")
	if err != nil {
		return "", err
	}
	data = scrub(data, map[string]string{root: "ROOT", home: "HOME", host: "HOST", user: "USER"})
	if err := privateStrings(data, host, user); err != nil {
		return "", fmt.Errorf("no run file: %v", err)
	}
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	zw.Write(append(data, '\n'))
	if err := zw.Close(); err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, f.Meta.Date+"-"+cpuSlug(f.Meta.CPU)+".json.gz")
	return path, os.WriteFile(path, b.Bytes(), 0o644)
}
