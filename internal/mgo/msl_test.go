package mgo

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestMSLGolden lowers each program in tests/mgo/run for darwin with
// MARMOT_GPU_METAL's tag and compares the Metal kernels with
// main.metal.golden. The type pass then loads gpu/metal_on.go, so the
// test also checks that the tag alone turns MSL on. The Metal device test
// on darwin compiles and runs the kernels.
func TestMSLGolden(t *testing.T) {
	dirs, _ := filepath.Glob(filepath.Join(testdata, "run", "*"))
	n := 0
	for _, dir := range dirs {
		abs, err := filepath.Abs(dir)
		if err != nil {
			t.Fatal(err)
		}
		names, _ := filepath.Glob(filepath.Join(abs, "*"+Ext))
		var files []File
		for _, name := range names {
			src, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			files = append(files, File{Name: name, Src: src})
		}
		env := append(goEnv(), "GOOS=darwin", "GOARCH=arm64", "GOFLAGS=-tags=marmot_metal")
		arity := PackagesArity(abs, env, files)
		var msl []string
		_, err = Gen(files, func(sites []Site) (map[Site]Result, error) {
			res, err := arity(sites)
			for _, r := range res {
				if r.Kernel != nil && r.Kernel.MSL != "" {
					msl = append(msl, r.Kernel.MSL)
				}
			}
			return res, err
		})
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if len(msl) == 0 {
			continue
		}
		n++
		slices.Sort(msl) // each starts with the kernel's name
		check(t, filepath.Join(dir, "main.metal.golden"), []byte(strings.Join(msl, "\n")))
	}
	if n == 0 {
		t.Fatal("no kernels in tests/mgo/run")
	}
}
