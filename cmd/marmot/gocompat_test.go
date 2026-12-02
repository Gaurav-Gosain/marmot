//go:build unix

package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/marmot/internal/driver"
)

// marmot.env sets the MARMOT_ variables that the environment does not set,
// and reports the lines it does not use.
func TestMarmotEnv(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "cmd", "app")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/app\n\ngo 1.24\n")
	write("marmot.env", "# settings\nMARMOT_TESTENV_A=1\n\nMARMOT_TESTENV_B = two words\nGOFLAGS=-mod=mod\nMARMOT_TESTENV_C=file\nnot a setting\n")
	for _, k := range []string{"MARMOT_TESTENV_A", "MARMOT_TESTENV_B", "GOFLAGS"} {
		t.Setenv(k, "") // restores the variable after the test
		os.Unsetenv(k)
	}
	t.Setenv("MARMOT_TESTENV_C", "env")
	marmotEnv = nil
	t.Cleanup(func() { marmotEnv = nil })
	var errs strings.Builder
	loadMarmotEnv(sub, &errs)
	for k, want := range map[string]string{"MARMOT_TESTENV_A": "1", "MARMOT_TESTENV_B": "two words", "MARMOT_TESTENV_C": "env", "GOFLAGS": ""} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	f := filepath.Join(dir, "marmot.env")
	if want := "marmot: " + f + ":5: marmot.env reads only MARMOT_NAME=VALUE lines. This line is not used.\nmarmot: " + f + ":7: marmot.env reads only MARMOT_NAME=VALUE lines. This line is not used.\n"; errs.String() != want {
		t.Errorf("stderr:\n%s\nwant:\n%s", errs.String(), want)
	}
	got := strings.Join(marmotEnvLines(), "\n")
	want := f + ":2 sets MARMOT_TESTENV_A=1\n" + f + ":4 sets MARMOT_TESTENV_B=two words\n" + f + ":6: MARMOT_TESTENV_C is not used: the environment sets MARMOT_TESTENV_C=env"
	if got != want {
		t.Errorf("marmotEnvLines:\n%s\nwant:\n%s", got, want)
	}
}

// The FAIL line of a test binary that a signal ended names the signal.
func TestExitSignal(t *testing.T) {
	// SIGKILL: a shell started without a terminal can ignore SIGQUIT.
	err := exec.Command("sh", "-c", "kill -KILL $$").Run()
	if got := exitSignal(err); got != " (signal: killed)" {
		t.Errorf("exitSignal after SIGKILL = %q (err %v)", got, err)
	}
	if got := exitSignal(exec.Command("sh", "-c", "exit 3").Run()); got != "" {
		t.Errorf("exitSignal after exit 3 = %q, want \"\"", got)
	}
}

// gcGo skips a go on PATH that is this marmot (a user can link marmot as go).
func TestGCGoSkipsSelf(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	a, b := t.TempDir(), t.TempDir()
	if err := os.Symlink(self, filepath.Join(a, "go")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "go"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROOT", "")
	t.Setenv("PATH", a+string(os.PathListSeparator)+b)
	if got, err := gcGo(); err != nil || got != filepath.Join(b, "go") {
		t.Errorf("gcGo() = %q, %v; want %s", got, err, filepath.Join(b, "go"))
	}
}

// marmot as TURBOPACK_GO: the go commands of a Next.js 16.5 next build with
// one route.go, with Turbopack's cleared environment (turbopack-go,
// GoBuildContext::command) and the main and route packages that Next.js
// generates in directories that exist only in the overlay
// (testdata/nextroute). The executable then serves a request as Next.js
// sends it. Builds marmot from this tree into a private root with the
// backend, runtime and LLVM of this checkout or MARMOT_ROOT. That root's
// install record names LLVM, as an installed marmot's does, since
// Turbopack passes no LLVM_BIN.
func TestGoCompatTurbopack(t *testing.T) {
	if testing.Short() || os.Getenv("MARMOT_TEST_SLOW") != "1" {
		t.Skip("builds a net/http server in an empty cache (1 to 3 min): set MARMOT_TEST_SLOW=1 to run it")
	}
	root := os.Getenv("MARMOT_ROOT")
	if root == "" {
		r, err := filepath.Abs("../..")
		if err != nil {
			t.Fatal(err)
		}
		root = r
	}
	if _, err := os.Stat(filepath.Join(root, "build", "bin", "marmot-backend")); err != nil {
		t.Skip("no installed backend")
	}
	llvm, _ := driver.LLVMBin()
	if llvm == "" {
		t.Skip("no LLVM_BIN or install record: the cleared environment would find no LLVM")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "root")
	bin := filepath.Join(p, "build", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	ents, err := os.ReadDir(filepath.Join(root, "build", "bin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Name() != "marmot" {
			if err := os.Symlink(filepath.Join(root, "build", "bin", e.Name()), filepath.Join(bin, e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, l := range []string{"lib", "runtime", filepath.Join("build", "lib")} {
		if err := os.Symlink(filepath.Join(root, l), filepath.Join(p, l)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p, driver.LLVMRecord), []byte(llvm+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	marmot := filepath.Join(bin, "marmot")
	if out, err := exec.Command("go", "build", "-o", marmot, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	goEnv := func(k string) string {
		out, err := exec.Command("go", "env", k).Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	goroot := goEnv("GOROOT")

	// The project: go.mod, marmot.env (Turbopack passes no MARMOT_
	// variables), and the overlay of the generated packages.
	app := filepath.Join(dir, "app")
	ov := filepath.Join(dir, "overlay")
	for _, d := range []string{app, ov} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		filepath.Join(app, "go.mod"):     "module example.com/app\n\ngo 1.24\n",
		filepath.Join(app, "marmot.env"): "MARMOT_TIER1=0\nMARMOT_DAEMON=0\n",
	}
	route := filepath.Join(app, "app", "api", "hello", "_next_go_route_fecadb79")
	replace := map[string]string{}
	for virt, src := range map[string]string{
		filepath.Join(app, "_next_go_main_routes", "main.go"): "main.go.txt",
		filepath.Join(route, "route.go"):                      "route.go.txt",
		filepath.Join(route, "zz_next_route_dispatch.go"):     "zz_next_route_dispatch.go.txt",
		filepath.Join(route, "zz_next_route_handler.go"):      "zz_next_route_handler.go.txt",
	} {
		text, err := os.ReadFile(filepath.Join("testdata", "nextroute", src))
		if err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(ov, strings.TrimSuffix(src, ".txt"))
		files[f] = string(text)
		replace[virt] = f
	}
	ovJSON, _ := json.Marshal(map[string]any{"Replace": replace})
	files[filepath.Join(ov, "overlay.json")] = string(ovJSON)
	for f, text := range files {
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	env := []string{
		"PATH=" + filepath.Join(goroot, "bin") + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GOROOT=" + goroot, "GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH, "CGO_ENABLED=0",
		"GOENV=off", "GOTOOLCHAIN=local", "GOWORK=off", "GOPROXY=off", "GOSUMDB=off", "GOVCS=*:off",
		"GOCACHE=" + filepath.Join(dir, "gocache"), "GOMODCACHE=" + goEnv("GOMODCACHE"), "GOPATH=" + goEnv("GOPATH"),
		"GOTELEMETRY=off",
	}
	run := func(d string, extra []string, args ...string) (string, string) {
		t.Helper()
		c := exec.Command(marmot, args...)
		c.Dir, c.Env = d, append(append([]string(nil), env...), extra...)
		var stderr strings.Builder
		c.Stderr = &stderr
		out, err := c.Output()
		if err != nil {
			t.Fatalf("marmot %v: %v\n%s%s", args, err, out, stderr.String())
		}
		return string(out), stderr.String()
	}

	out, _ := run(app, nil, "env", "-json", "GOROOT", "GOVERSION", "GOHOSTOS", "GOHOSTARCH", "GOEXE", "GOCACHE", "GOMODCACHE", "GOPATH")
	var ge map[string]string
	if err := json.Unmarshal([]byte(out), &ge); err != nil || ge["GOROOT"] != goroot || !strings.HasPrefix(ge["GOVERSION"], "go1.") {
		t.Errorf("marmot env -json: %v\n%s", err, out)
	}
	if out, _ = run(app, nil, "mod", "edit", "-json"); !strings.Contains(out, `"Path": "example.com/app"`) {
		t.Errorf("marmot mod edit -json:\n%s", out)
	}
	ovFlag := "-overlay=" + filepath.Join(ov, "overlay.json")
	out, _ = run(app, nil, "list", ovFlag, "-deps", "-json=Dir,ImportPath,Name,Standard,GoFiles", "-e", "-mod=readonly", "-buildvcs=false", "-trimpath", "-tags=", "./_next_go_main_routes/main.go")
	if !strings.Contains(out, `"ImportPath": "example.com/app/app/api/hello/_next_go_route_fecadb79"`) {
		t.Errorf("marmot list: no route package:\n%s", out)
	}

	// Turbopack's own declaration parser, built in GOPATH mode: gc builds it.
	tool := filepath.Join(dir, "tool")
	if err := os.MkdirAll(tool, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tool, "main.go"), []byte("package main\n\nimport \"fmt\"\n\nfunc main() { fmt.Println(\"parser\") }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run(tool, []string{"GO111MODULE=off"}, "build", "-trimpath", "-o", filepath.Join(tool, "parser"), filepath.Join(tool, "main.go"))
	if out, err := exec.Command(filepath.Join(tool, "parser")).Output(); err != nil || string(out) != "parser\n" {
		t.Errorf("parser: %q, %v", out, err)
	}

	exe := filepath.Join(dir, "program")
	_, stderr := run(app, nil, "build", "-x", ovFlag, "-mod=readonly", "-buildvcs=false", "-trimpath", "-tags=", "-o", exe, "./_next_go_main_routes/main.go")
	if want := "marmot: " + filepath.Join(app, "marmot.env") + ":1 sets MARMOT_TIER1=0\n"; !strings.HasPrefix(stderr, want) {
		t.Errorf("marmot build -x: want the first line %q, got:\n%.400s", want, stderr)
	}

	// The worker protocol of next start: a token, the port on stdout, and
	// the route in X-Matched-Path. Closing stdin stops the server.
	srv := exec.Command(exe)
	srv.Env = []string{"__NEXT_GO_TOKEN=tk"}
	stdin, _ := srv.StdinPipe()
	stdout, _ := srv.StdoutPipe()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(stdout).ReadString('\n')
	port, ok := strings.CutPrefix(strings.TrimSpace(line), "\x1eNEXT_GO_READY:tk:")
	if err != nil || !ok {
		_ = srv.Process.Kill()
		t.Fatalf("server start: %q, %v", line, err)
	}
	req, _ := http.NewRequest("GET", "http://127.0.0.1:"+port+"/api/hello?name=marmot", nil)
	req.Header.Set("x-next-internal-go-token", "tk")
	req.Header.Set("X-Matched-Path", "/api/hello")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		_ = srv.Process.Kill()
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || string(body) != "{\"hello\":\"marmot\"}\n" {
		t.Errorf("reply: %d %q", resp.StatusCode, body)
	}
	stdin.Close()
	if err := srv.Wait(); err != nil {
		t.Errorf("server exit: %v", err)
	}
}
