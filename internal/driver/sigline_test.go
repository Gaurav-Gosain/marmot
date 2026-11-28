package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// An unrecovered nil dereference prints gc's "[signal ...]" line under the
// panic message, for an explicit nil check and for a hardware fault, and a
// panic after a recovered one does not repeat it.
func TestNilDerefSignalLine(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs three programs")
	}
	inst := os.Getenv("MARMOT_ROOT")
	if inst == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		inst = r
	}
	if _, err := os.Stat(filepath.Join(inst, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	t.Setenv("MARMOT_SIGLINE", "1")
	dir := t.TempDir()
	root := filepath.Join(dir, "root")
	for _, p := range []string{"build/bin", "build/lib", "lib"} {
		dst := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(inst, filepath.FromSlash(p)), dst); err != nil {
			t.Fatal(err)
		}
	}
	const msg = "panic: runtime error: invalid memory address or nil pointer dereference\n"
	for _, c := range []struct {
		name, body, want string
		line             bool
	}{
		{"check", "type T struct{ a, b int }\n\nvar p *T\n\nfunc main() { println(p.b) }\n",
			"code=0x1 addr=0x0 pc=0x", true},
		{"fault", "import \"unsafe\"\n\nvar a uintptr = 8\n\nfunc main() { println(*(*int)(unsafe.Pointer(a))) }\n",
			"code=0x1 addr=0x8 pc=0x", true},
		{"recovered", "type T struct{ a, b int }\n\nvar p *T\n\nfunc f() {\n\tdefer func() { recover() }()\n\tprintln(p.b)\n}\n\nfunc main() {\n\tf()\n\tpanic(\"later\")\n}\n",
			"panic: later\n\ngoroutine 1 [running]", false},
	} {
		src := filepath.Join(dir, c.name)
		if err := os.MkdirAll(src, 0o755); err != nil {
			t.Fatal(err)
		}
		for name, text := range map[string]string{
			"go.mod":  "module example.com/" + c.name + "\n\ngo 1.24\n",
			"main.go": "package main\n\n" + c.body,
		} {
			if err := os.WriteFile(filepath.Join(src, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		out := filepath.Join(dir, c.name+".exe")
		cfg := Config{Root: root, Dir: src, Output: out, OptLevel: "0", Emit: "exe", GC: "precise", Dialect: "llvm",
			Patterns: []string{"."}, Stderr: os.Stderr}
		if _, err := Build(cfg); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(out)
		cmd.Env = append(os.Environ(), "MARMOT_OUTPUT=plain")
		got, _ := cmd.CombinedOutput()
		s := string(got)
		if !strings.Contains(s, c.want) {
			t.Errorf("%s: stderr lacks %q:\n%s", c.name, c.want, s)
		}
		sig := regexp.MustCompile(`(?m)^\[signal SIGSEGV: segmentation violation code=0x1 addr=0x[0-9a-f]+ pc=0x[0-9a-f]+\]\n\ngoroutine 1 \[running\]`)
		if c.line && (!strings.Contains(s, msg) || !sig.MatchString(s)) {
			t.Errorf("%s: no [signal] line under the panic message:\n%s", c.name, s)
		}
		if !c.line && strings.Contains(s, "[signal") {
			t.Errorf("%s: a [signal] line after a recovered fault:\n%s", c.name, s)
		}
	}
}
