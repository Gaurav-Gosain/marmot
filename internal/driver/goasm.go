package driver

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// goasmObjects assembles the Go assembly the loader imported
// (MARMOT_GOASM=1, internal/goasm), one object per package in package
// path order, with the clang of the link.
func (b *build) goasmObjects(texts map[string][]byte) ([]string, error) {
	if len(texts) == 0 {
		return nil, nil
	}
	c := linkClang(b.cfg.Root)
	var objs []string
	for i, path := range slices.Sorted(maps.Keys(texts)) {
		src := filepath.Join(b.work, fmt.Sprintf("goasm%03d.s", i))
		obj := filepath.Join(b.work, fmt.Sprintf("goasm%03d.o", i))
		if err := os.WriteFile(src, texts[path], 0o644); err != nil {
			return nil, err
		}
		args := []string{"-c", src, "-o", obj}
		if b.cross() || b.cfg.Static {
			args = append([]string{"--target=" + b.cTriple()}, args...)
		}
		if err := b.run(c.prog, c.args(args...)...); err != nil {
			return nil, fmt.Errorf("go assembly of %s: %w", path, err)
		}
		objs = append(objs, obj)
	}
	b.logf("goasm: %d packages: %s", len(objs), strings.Join(slices.Sorted(maps.Keys(texts)), " "))
	return objs, nil
}
