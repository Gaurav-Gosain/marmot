package driver

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A go for loop (.mgo) runs in parallel in an optimized build without -par
// and in a dev build. In the optimized build the backend reports it
// parallelized (parallel (go for)); a dev build (tier0, no loop passes)
// keeps the goroutines of mgo.ParallelFor. In both the process uses clearly
// more CPU time than wall time, so more than one thread ran the iterations
// at once. Bug class: a go for loop that runs serially but prints the right
// output. It hid three times: parallel-for in the backend is opt-in (-par);
// the loader's SSA debug mode hid every go for from codegen; and tier0
// compiles dev builds with no loop parallelizer.
func TestGoForRunsParallel(t *testing.T) {
	for _, opt := range []bool{true, false} {
		name := "dev"
		if opt {
			name = "O2"
		}
		t.Run(name, func(t *testing.T) { goForRunsParallel(t, opt) })
	}
}

func goForRunsParallel(t *testing.T, opt bool) {
	if testing.Short() {
		t.Skip("builds a program")
	}
	if c := cpusAvailable(); c < 2 {
		t.Skipf("skipped: %.1f CPUs available (NumCPU, GOMAXPROCS or the cgroup quota): no two chunks can run at once", c)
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
	t.Setenv("MARMOT_TIER1", "0")
	t.Setenv("MARMOT_MGO", "1")
	t.Setenv("MARMOT_BACKEND_FLAGS", "-loops-remarks")
	dir := t.TempDir()
	src := filepath.Join(dir, "prog")
	write := func(name, text string) {
		t.Helper()
		p := filepath.Join(src, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/gofor\n\ngo 1.24\n")
	// The loop is most of the run time (about a second of CPU time), so
	// CPU time against wall time shows whether it ran on more threads.
	write("main.mgo", `package main

import "fmt"

func main() {
	const n = 1 << 12
	out := make([]float64, n)
	go for i := range n {
		x := float64(i)
		for k := 0; k < 200000; k++ {
			x = x*0.999999 + 1
		}
		out[i] = x
	}
	var s float64
	for _, v := range out {
		s += v
	}
	fmt.Println(s > 0)
	buf := make([]float64, n+1)
	buf[n] = -1
	fmt.Println(past(buf[:n:n]), buf[n])
}

// past runs a go for loop one iteration past the end of out.
func past(out []float64) (msg string) {
	defer func() { msg = fmt.Sprint(recover()) }()
	m := len(out) + 1
	go for i := range m {
		out[i] = float64(i)
	}
	return "no panic"
}
`)
	r := filepath.Join(dir, "root")
	privateRoot(t, root, r)
	for _, d := range []string{"mgo", "vec", "web", "workers", "internal"} {
		if err := os.Symlink(filepath.Join(root, d), filepath.Join(r, d)); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	var log bytes.Buffer
	cfg := Config{Root: r, Dir: src, Output: out, Emit: "exe", GC: "precise", OptLevel: "2", OptSet: opt, Patterns: []string{"."}, Stderr: &log, Verbose: true, NoCache: true}
	if _, err := Build(cfg); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	// NoCache: a cached object prints no remarks.
	if opt && !regexp.MustCompile(`loops: main\.main\$1: .*parallel \(go for\)`).MatchString(log.String()) {
		t.Fatalf("the backend did not parallelize the go for loop\n%s", log.String())
	}
	// The loop one past the end panics as under gc, on the caller: its
	// guard fails, so the serial copy with the bounds check runs, and it
	// writes nothing past the slice (buf[n] stays -1).
	want := "true\nruntime error: index out of range [4096] with length 4096 -1\n"
	// A loaded host can leave too few free cores for the ratio: the run
	// passes when one of three tries meets it. In the optimized build the
	// remark above is the hard requirement.
	var tries []string
	for range 3 {
		cmd := exec.Command(out)
		cmd.Env = append(os.Environ(), "GOMAXPROCS="+strconv.Itoa(min(runtime.NumCPU(), 8)))
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		start := time.Now()
		err := cmd.Run()
		wall := time.Since(start)
		if err != nil || stdout.String() != want {
			t.Fatalf("the program printed %q (%v)\n%s", stdout.String(), err, stderr.String())
		}
		cpu := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
		tries = append(tries, cpu.String()+" of CPU time in "+wall.String())
		if float64(cpu) >= 1.5*float64(wall) {
			t.Logf("%s of wall time", tries[len(tries)-1])
			return
		}
	}
	t.Fatalf("the go for loop ran serially: CPU time under 1.5 times the wall time in each try: %v", tries)
}

// cpusAvailable is how many CPUs the test's programs can use at once: the
// least of runtime.NumCPU, a GOMAXPROCS in the environment and the CPU
// quota of the process's cgroup (cgroup v2 cpu.max).
func cpusAvailable() float64 {
	c := float64(runtime.NumCPU())
	if n, err := strconv.Atoi(os.Getenv("GOMAXPROCS")); err == nil && n > 0 {
		c = min(c, float64(n))
	}
	cg, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return c
	}
	for _, line := range strings.Split(strings.TrimSpace(string(cg)), "\n") {
		path, ok := strings.CutPrefix(line, "0::")
		if !ok {
			continue
		}
		b, err := os.ReadFile(filepath.Join("/sys/fs/cgroup", path, "cpu.max"))
		if err != nil {
			break
		}
		f := strings.Fields(string(b))
		if len(f) == 2 && f[0] != "max" {
			q, err1 := strconv.ParseFloat(f[0], 64)
			p, err2 := strconv.ParseFloat(f[1], 64)
			if err1 == nil && err2 == nil && p > 0 {
				c = min(c, q/p)
			}
		}
	}
	return c
}
