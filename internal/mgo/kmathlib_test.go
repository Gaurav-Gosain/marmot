package mgo

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestKmathFuncs builds every function of package kmath as kernel IR: the
// checker accepts the file, and no function calls itself.
func TestKmathFuncs(t *testing.T) {
	if err := loadKmath(); err != nil {
		t.Fatal(err)
	}
	calls := map[string]bool{}
	for name := range kmathLib.decls {
		calls[name] = true
	}
	libs, err := kmathOrder(calls)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, l := range libs {
		for _, c := range l.calls {
			if !seen["mgo_k_"+c] {
				t.Errorf("%s comes before its callee %s", l.name, c)
			}
		}
		seen[l.name] = true
	}
	if len(libs) != len(kmathLib.decls) {
		t.Errorf("%d functions, want %d", len(libs), len(kmathLib.decls))
	}
}

// TestExactKernels lowers tests/mgo/run/parity with MARMOT_GPU_EXACT's tag
// for Vulkan, Metal and WebGPU. Each kernel that calls gpu.Sin, Cos, Exp,
// Log, Tanh or Pow then calls kmath's code, the SPIR-V passes spirv-val when it is on the
// PATH, and the kernels without them do not change.
func TestExactKernels(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join(testdata, "run", "parity"))
	if err != nil {
		t.Fatal(err)
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*"+Ext))
	var files []File
	for _, name := range names {
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, File{Name: name, Src: src})
	}
	gen := func(goos, tags string) []*KernelResult {
		goarch := "amd64"
		if goos == "darwin" {
			goarch = "arm64"
		}
		env := append(goEnv(), "GOOS="+goos, "GOARCH="+goarch, "GOFLAGS=-tags="+tags)
		arity := PackagesArity(dir, env, files)
		var ks []*KernelResult
		_, err := Gen(files, func(sites []Site) (map[Site]Result, error) {
			res, err := arity(sites)
			for _, r := range res {
				if r.Kernel != nil {
					if len(r.Kernel.Errors) > 0 {
						t.Errorf("%s %s: %v", goos, tags, r.Kernel.Errors)
					}
					ks = append(ks, r.Kernel)
				}
			}
			return res, err
		})
		if err != nil {
			t.Fatalf("%s %s: %v", goos, tags, err)
		}
		return ks
	}
	exact, plain := 0, 0
	val, _ := exec.LookPath("spirv-val")
	for _, k := range gen("linux", "marmot_vulkan,marmot_gpu_exact") {
		if !strings.Contains(k.WGSL, "fn mgo_k_") {
			plain++
			continue
		}
		exact++
		if !strings.Contains(k.SPIRVText, "mgo_k_") {
			t.Errorf("SPIR-V without the kmath functions:\n%s", firstLines(k.SPIRVText, 40))
		}
		// A uint64 is a pair of 32-bit words: the kernel needs no 64-bit
		// integers (shaderInt64) on the device.
		if strings.Contains(k.SPIRVText, "OpCapability 11\n") || strings.Contains(k.SPIRVText, "OpTypeInt 64 ") {
			t.Errorf("SPIR-V with 64-bit integers:\n%s", firstLines(k.SPIRVText, 40))
		}
		if val != "" {
			f := filepath.Join(t.TempDir(), "k.spv")
			b := make([]byte, 4*len(k.SPIRV))
			for j, x := range k.SPIRV {
				binary.LittleEndian.PutUint32(b[4*j:], x)
			}
			if err := os.WriteFile(f, b, 0o644); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(val, "--target-env", "vulkan1.3", f).CombinedOutput(); err != nil {
				t.Errorf("spirv-val: %s", out)
			}
		}
	}
	if exact == 0 {
		t.Fatal("no kernel of tests/mgo/run/parity calls kmath")
	}
	t.Logf("%d kernels with kmath, %d without; spirv-val: %v", exact, plain, val != "")
	for _, k := range gen("darwin", "marmot_metal,marmot_gpu_exact") {
		for _, name := range []string{"Sin", "Cos", "Exp", "Log", "Tanh", "Pow"} {
			if strings.Contains(k.WGSL, "fn mgo_k_"+name+"(") && !strings.Contains(k.MSL, "static uint mgo_k_"+name+"(") {
				t.Errorf("MSL without mgo_k_%s:\n%s", name, firstLines(k.MSL, 40))
			}
		}
	}
	// Without the tag no kernel calls kmath.
	for _, k := range gen("linux", "marmot_vulkan") {
		if strings.Contains(k.WGSL, "mgo_k_") || strings.Contains(k.SPIRVText, "mgo_k_") {
			t.Errorf("a kernel calls kmath without MARMOT_GPU_EXACT")
		}
	}
}
