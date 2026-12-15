package mgo

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestSPIRVGolden lowers each program in tests/mgo/run for linux with
// MARMOT_GPU_VULKAN's tag, compares the SPIR-V of each kernel with
// main.spv.golden, and checks each module with spirv-val when it is on the
// PATH. The type pass then loads gpu/vulkan_on.go, so the test also checks
// that the tag alone turns SPIR-V on.
func TestSPIRVGolden(t *testing.T) {
	val, _ := exec.LookPath("spirv-val")
	dirs, _ := filepath.Glob(filepath.Join(testdata, "run", "*"))
	n, checked := 0, 0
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
		env := append(goEnv(), "GOOS=linux", "GOARCH=amd64", "GOFLAGS=-tags=marmot_vulkan")
		arity := PackagesArity(abs, env, files)
		var text []string
		var mods [][]uint32
		_, err = Gen(files, func(sites []Site) (map[Site]Result, error) {
			res, err := arity(sites)
			for _, r := range res {
				if r.Kernel != nil && r.Kernel.SPIRV != nil {
					text = append(text, r.Kernel.SPIRVText)
					mods = append(mods, r.Kernel.SPIRV)
				}
			}
			return res, err
		})
		if err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if len(text) == 0 {
			continue
		}
		n++
		if val != "" {
			for i, w := range mods {
				f := filepath.Join(t.TempDir(), "k.spv")
				b := make([]byte, 4*len(w))
				for j, x := range w {
					binary.LittleEndian.PutUint32(b[4*j:], x)
				}
				if err := os.WriteFile(f, b, 0o644); err != nil {
					t.Fatal(err)
				}
				if out, err := exec.Command(val, "--target-env", "vulkan1.3", f).CombinedOutput(); err != nil {
					t.Errorf("%s: spirv-val: %s\n%s", dir, out, firstLines(text[i], 400))
				}
				checked++
			}
		}
		slices.Sort(text) // each starts the same, then differs by its names
		check(t, filepath.Join(dir, "main.spv.golden"), []byte(strings.Join(text, "\n")))
	}
	if n == 0 {
		t.Fatal("no kernels in tests/mgo/run")
	}
	t.Logf("spirv-val checked %d modules", checked)
}

func firstLines(s string, n int) string {
	l := strings.Split(s, "\n")
	if len(l) > n {
		l = l[:n]
	}
	return strings.Join(l, "\n")
}
