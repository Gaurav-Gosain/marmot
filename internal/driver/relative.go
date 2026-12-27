package driver

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/codegen"
)

func (b *build) relativeLines() bool {
	return b.goos == "linux" && !b.cfg.Cover && !b.cfg.Test && b.haveBackend() && b.pclnFrags()
}

// The checked module in part zero carries the current bases even when
// both the instance part and the optimized importer are cache hits.
// Report whether this package needs fragments for the pair.
func readLineBases(path string, bases map[string]codegen.LineBase) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	// Optional escape tags (or the work file name), then the parts line.
	for range 3 {
		line, err := r.ReadString('\n')
		if !strings.HasPrefix(line, "// ") {
			break
		}
		if err != nil {
			return false, err
		}
		if data, ok := strings.CutPrefix(line, codegen.LineBasesHeader); ok {
			var local map[string]codegen.LineBase
			if err := json.Unmarshal([]byte(data), &local); err != nil {
				return false, fmt.Errorf("invalid line bases in %s: %w", path, err)
			}
			for id, base := range local {
				if old, ok := bases[id]; ok && old != base {
					return false, fmt.Errorf("conflicting line bases for %q", id)
				}
				if !strings.HasPrefix(id, codegen.RelativeFilePrefix) || base.Line < 1 ||
					uint64(base.Line) > math.MaxUint32 || base.File == "" ||
					strings.ContainsAny(base.File, "\r\n") {
					return false, fmt.Errorf("invalid line base for %q", id)
				}
				bases[id] = base
			}
			return len(local) > 0, nil
		}
	}
	return false, nil
}

// resolveFragment uses each row's own file index. An inlined call can
// reference a different base from both the enclosing body and its callee.
// Leave PC offsets, line zero, ranges and stack maps untouched.
func resolveFragment(data []byte, bases map[string]codegen.LineBase) ([]byte, error) {
	if !bytes.Contains(data, []byte(codegen.RelativeFilePrefix)) {
		return nil, nil
	}
	var files []int
	var out bytes.Buffer
	out.Grow(len(data))
	for raw := range bytes.SplitAfterSeq(data, []byte("\n")) {
		line := bytes.TrimSuffix(raw, []byte("\n"))
		switch {
		case bytes.HasPrefix(line, []byte("P\t")):
			id := string(line[2:])
			delta := 0
			if name, ok := strings.CutPrefix(id, codegen.LiteralFilePrefix+codegen.RelativeFilePrefix); ok {
				raw = []byte("P\t" + codegen.RelativeFilePrefix + name + "\n")
			} else if strings.HasPrefix(id, codegen.RelativeFilePrefix) {
				base, ok := bases[id]
				if !ok {
					return nil, fmt.Errorf("unresolved relative file ID %q. Rebuild with MARMOT_USER_PART=0", id)
				}
				delta = base.Line - 1
				raw = []byte("P\t" + base.File + "\n")
			}
			files = append(files, delta)
		case bytes.HasPrefix(line, []byte("R\t")), bytes.HasPrefix(line, []byte("N\t")):
			fi, li, count := 3, 2, 4
			if line[0] == 'N' {
				fi, li, count = 2, 3, 5
			}
			fields := bytes.SplitN(line, []byte("\t"), count)
			if len(fields) != count {
				return nil, fmt.Errorf("invalid PC record %q", line)
			}
			i, err := strconv.Atoi(string(fields[fi]))
			if err != nil || i < 0 || i >= len(files) {
				return nil, fmt.Errorf("invalid file index in PC record %q", line)
			}
			n, err := strconv.ParseUint(string(fields[li]), 10, 32)
			if err != nil || n+uint64(files[i]) > math.MaxUint32 {
				return nil, fmt.Errorf("invalid line in PC record %q", line)
			}
			if n != 0 && files[i] != 0 {
				fields[li] = strconv.AppendUint(nil, n+uint64(files[i]), 10)
				raw = append(bytes.Join(fields, []byte("\t")), '\n')
			}
		}
		out.Write(raw)
	}
	return out.Bytes(), nil
}

// Resolve before the optional PC tool runs. Its normal error path can
// produce an executable without a table. A missing base must fail the build.
func (b *build) resolveUserLines(objs []string, bases map[string]codegen.LineBase, required map[string]bool) error {
	for _, o := range objs {
		path := o + ".pcln"
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			if required[o] {
				return fmt.Errorf("missing PC fragment %s. Rebuild with MARMOT_USER_PART=0", path)
			}
			continue
		}
		if err != nil {
			return err
		}
		resolved, err := resolveFragment(data, bases)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if resolved == nil {
			continue
		}
		// Replace a work file only. Never write through a cache link.
		if filepath.Dir(path) != b.work {
			return fmt.Errorf("cannot resolve a PC fragment outside the work directory: %s", path)
		}
		if err := os.WriteFile(path+".resolved", resolved, 0600); err != nil {
			return err
		}
		if err := os.Rename(path+".resolved", path); err != nil {
			return err
		}
	}
	return nil
}
