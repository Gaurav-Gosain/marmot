package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/marmot/internal/diag"
	"github.com/Gaurav-Gosain/marmot/internal/driver"
	"github.com/Gaurav-Gosain/marmot/internal/rootdir"
	"github.com/Gaurav-Gosain/marmot/internal/sysroot"
)

// A doctorCheck is one line of marmot doctor.
type doctorCheck struct {
	Kind   string `json:"kind"` // "doctor"
	Schema int    `json:"schema"`
	Name   string `json:"check"`
	Status string `json:"status"` // ok, warn, fail
	Detail string `json:"detail"`
	Fix    string `json:"fix,omitempty"`
}

func newDoctorFlags() (*flag.FlagSet, outputFlags) {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	return fs, addOutputFlags(fs)
}

// cmdDoctor checks what marmot needs and prints what to fix.
func cmdDoctor(args []string) int {
	fs, of := newDoctorFlags()
	fs.SetOutput(io.Discard)
	if err := fs.Parse(args); err != nil {
		return usageError("doctor", err)
	}
	rep := of.reporter("doctor")
	var checks []doctorCheck
	add := func(name, status, detail, fix string) {
		checks = append(checks, doctorCheck{Kind: "doctor", Schema: diag.Schema, Name: name, Status: status, Detail: detail, Fix: fix})
	}
	run := func(name string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}

	add("marmot", "ok", versionLine()+" "+runtime.GOOS+"/"+runtime.GOARCH, "")
	root, err := rootdir.Find()
	if err != nil {
		add("install", "fail", err.Error(), "set MARMOT_ROOT to the directory that holds build/ and lib/, or reinstall with make install")
	} else {
		add("install", "ok", root, "")
		need := []struct{ path, what string }{
			{"build/bin/marmot-backend", "the code generator"},
			{"build/lib/librtcore.a", "the runtime core"},
			{"build/lib/rtcore.bc", "the runtime core bitcode"},
			{"lib/src/runtime", "the runtime package source"},
		}
		for _, n := range need {
			p := filepath.Join(root, n.path)
			if _, err := os.Stat(p); err != nil {
				add(n.path, "fail", n.what+" is missing: "+p, "rebuild marmot (make) or reinstall (make install)")
			}
		}
		if out, err := run(filepath.Join(root, "build/bin/marmot-backend"), "-version"); err == nil {
			first, _, _ := strings.Cut(out, "\n")
			add("backend", "ok", "marmot-backend on "+strings.TrimPrefix(first, "Homebrew "), "")
		}
		// Source stamps: is each product as new as the sources in the root?
		for _, s := range driver.SourceStamps(root) {
			rel, err := filepath.Rel(root, s.Product)
			if err != nil {
				rel = s.Product
			}
			switch s.Status {
			case "match", "no sources":
				add("stamp "+rel, "ok", s.Status+": "+s.Detail, "")
			case "no stamp":
				add("stamp "+rel, "warn", "no source stamp: "+s.Detail, "rebuild it (backend/build.sh or make -C runtime/core), so marmot can check it")
			default:
				add("stamp "+rel, "fail", "older than its sources: "+s.Detail, "rebuild it (backend/build.sh or make -C runtime/core), or set MARMOT_MIXED=1 for a deliberate mix")
			}
		}
		for _, t := range []string{"linux-amd64", "linux-arm64", "darwin-amd64"} {
			if t == runtime.GOOS+"-"+runtime.GOARCH {
				continue // the host's own runtime is build/lib/librtcore.a, checked above
			}
			if _, err := os.Stat(filepath.Join(root, "build/lib", t, "librtcore.a")); err != nil {
				target := strings.Replace(t, "-", "/", 1)
				fix := "run marmot sysroot add " + target + " (it builds the runtime too), or skip this if you do not cross compile"
				if strings.HasPrefix(t, "darwin-") {
					fix = "build it with make -C runtime/core GOOS=darwin GOARCH=amd64 on a Mac, or skip this if you do not cross compile"
				}
				add("target "+t, "warn", "no runtime for -target "+target, fix)
			}
		}
	}

	// The go command: marmot uses it to list and load packages.
	if out, err := run("go", "version"); err != nil {
		add("go", "fail", "the go command is not on PATH", "install Go 1.27 or newer from https://go.dev/dl; marmot uses it to find and load packages")
	} else {
		v := regexp.MustCompile(`go(\d+)\.(\d+)`).FindStringSubmatch(out)
		if v != nil && v[1] == "1" && atoiOr(v[2], 0) < 27 {
			add("go", "fail", out+": marmot needs Go 1.27 or newer for the standard library sources it compiles",
				"install Go 1.27 or newer from https://go.dev/dl, or set GOTOOLCHAIN=go1.27.4 so that your go command downloads it")
		} else {
			add("go", "ok", out, "")
		}
	}

	// LLVM: clang links and compiles C and IR.
	// The driver's LLVM: $LLVM_BIN, the install record, Homebrew, then PATH.
	clang := driver.LLVMTool("clang")
	_, from := driver.LLVMBin()
	found := " (" + clang + ", from " + from + ")"
	if out, err := run(clang, "--version"); err != nil {
		add("llvm", "fail", "no clang at "+clang+" (looked in "+from+")", "install LLVM 22 (brew install llvm@22 on macOS, apt.llvm.org on Linux), or set LLVM_BIN to its bin directory")
	} else {
		first, _, _ := strings.Cut(out, "\n")
		if !strings.Contains(first, "version 22") {
			add("llvm", "warn", first+found, "marmot is built against LLVM 22; other versions may not read its output")
		} else {
			add("llvm", "ok", first+found, "")
		}
		// The linker clang runs for every executable.
		if ld, ldFrom := driver.NativeLinker(); ld == "" {
			add("linker", "fail", "clang names no linker ("+clang+" -print-prog-name=ld)", "install GNU ld (binutils) or lld, or set MARMOT_LD=lld")
		} else {
			detail := ld + " (" + ldFrom + ")"
			if runtime.GOOS != "darwin" {
				if out, err := run(ld, "--version"); err == nil {
					first, _, _ := strings.Cut(out, "\n")
					detail = first + " " + detail
				}
			}
			add("linker", "ok", detail, "")
		}
	}
	// cgo: the same clang compiles C; nothing else is needed but headers.
	if _, err := run(clang, "--version"); err == nil {
		probe := exec.Command(clang, "-fsyntax-only", "-x", "c", "-")
		probe.Stdin = strings.NewReader("#include <stdio.h>\n#include <stdlib.h>\nint main(void) { return 0; }\n")
		if out, err := probe.CombinedOutput(); err != nil {
			first, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
			add("cgo", "warn", "clang cannot find the C library headers: "+first, "on macOS: xcode-select --install; on Linux: install the libc development package (libc6-dev, glibc)")
		} else {
			add("cgo", "ok", "C for cgo packages is compiled with marmot's clang; no other C toolchain is needed", "")
		}
	}
	if out, err := run("pkg-config", "--version"); err != nil {
		add("pkg-config", "warn", "pkg-config is not on PATH", "only cgo packages with #cgo pkg-config lines need it: install pkg-config (or pkgconf)")
	} else {
		add("pkg-config", "ok", "pkg-config "+out, "")
	}
	if root != "" {
		var have, missing []string
		for _, t := range sysroot.Supported() {
			goos, goarch, _ := strings.Cut(t, "/")
			if sysroot.Installed(root, goos, goarch) {
				have = append(have, t)
			} else if goos != runtime.GOOS || goarch != runtime.GOARCH {
				missing = append(missing, t)
			}
		}
		switch {
		case len(have) > 0:
			add("sysroots", "ok", "cgo cross builds for "+strings.Join(have, ", "), "")
		default:
			add("sysroots", "ok", "none (only cross builds of cgo packages need one)", "marmot sysroot add "+missing[0])
		}
	}
	if runtime.GOOS == "darwin" {
		if out, err := run("xcrun", "--find", "ld"); err != nil {
			add("xcode", "fail", "the Xcode command line tools are not installed: marmot links with their linker", "install them: xcode-select --install")
		} else if sdk, err := run("xcrun", "--show-sdk-path"); err != nil || sdk == "" {
			add("xcode", "fail", "the Xcode command line tools have no macOS SDK", "install them again: xcode-select --install")
		} else {
			add("xcode", "ok", out+", SDK "+sdk, "")
		}
		if d := firstRunDelay(clang); d > 200*time.Millisecond {
			add("first run", "warn", fmt.Sprintf("a new binary takes %v to start the first time (macOS scans every new executable)", d.Round(10*time.Millisecond)),
				"add your terminal app under System Settings > Privacy & Security > Developer Tools (run: sudo spctl developer-mode enable-terminal, then enable it there); marmot run and repl start new binaries all the time")
		}
	}

	// Cache and disk.
	if root != "" {
		size, n := driver.CacheSize(root)
		cap := capMB()
		status := "ok"
		fix := ""
		if cap > 0 && size > cap<<20 {
			status, fix = "warn", "marmot cache trim"
		}
		add("cache", status, fmt.Sprintf("%.0f MB in %d files, cap %d MB (MARMOT_CACHE_MAX_MB)", float64(size)/(1<<20), n, cap), fix)
		if freeBytes, ok := diskFree(root); ok {
			free := float64(freeBytes) / (1 << 30)
			if free < 5 {
				add("disk", "warn", fmt.Sprintf("%.1f GB free", free), "free some space, or lower MARMOT_CACHE_MAX_MB")
			} else {
				add("disk", "ok", fmt.Sprintf("%.0f GB free", free), "")
			}
		}
	}

	// How output is chosen here.
	why := "stderr is not a terminal"
	switch {
	case os.Getenv("MARMOT_OUTPUT") != "":
		why = "MARMOT_OUTPUT=" + os.Getenv("MARMOT_OUTPUT")
	case rep.Agent != "":
		why = rep.Agent + " is set (a coding agent); MARMOT_OUTPUT=human overrides"
	case rep.Mode == diag.ModeHuman:
		why = "stderr is a terminal"
	}
	add("output", "ok", fmt.Sprintf("%s (%s)", map[diag.Mode]string{diag.ModePlain: "plain", diag.ModeHuman: "human", diag.ModeJSON: "json"}[rep.Mode], why), "")
	if l := marmotEnvLines(); len(l) > 0 {
		add("marmot.env", "ok", strings.Join(l, "; "), "")
	}
	var env []string
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "MARMOT_") && k != "MARMOT_OUTPUT" {
			env = append(env, kv)
		}
	}
	if len(env) > 0 {
		add("environment", "ok", strings.Join(env, " "), "")
	}

	failed := 0
	if rep.Mode == diag.ModeJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetEscapeHTML(false)
		for _, c := range checks {
			_ = enc.Encode(c)
			if c.Status == "fail" {
				failed++
			}
		}
		diag.WriteResult(os.Stdout, diag.Result{Command: "doctor", OK: failed == 0, Errors: failed})
	} else {
		st := diag.Plain
		if diag.IsTerminal(os.Stdout) && os.Getenv("NO_COLOR") == "" {
			st = diag.Colors
		}
		for _, c := range checks {
			color := map[string]string{"ok": st.Help, "warn": st.Warning, "fail": st.Error}[c.Status]
			fmt.Printf("%s%-4s%s %-12s %s\n", color, c.Status, st.Reset, c.Name, c.Detail)
			if c.Fix != "" {
				fmt.Printf("     %s%-12s fix: %s%s\n", st.Dim, "", c.Fix, st.Reset)
			}
			if c.Status == "fail" {
				failed++
			}
		}
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func atoiOr(s string, d int) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return d
		}
		n = n*10 + int(c-'0')
	}
	return n
}

// firstRunDelay builds a tiny new executable and times its first start.
func firstRunDelay(clang string) time.Duration {
	dir, err := os.MkdirTemp("", "marmot-doctor-")
	if err != nil {
		return 0
	}
	defer func() { _ = os.RemoveAll(dir) }() // best effort: a temp dir
	src := filepath.Join(dir, "t.c")
	// A unique constant makes a new code signature, so nothing is cached.
	if err := os.WriteFile(src, []byte(fmt.Sprintf("int main(void){return %d %% 1;}\n", time.Now().UnixNano()%1000003)), 0o644); err != nil {
		return 0
	}
	exe := filepath.Join(dir, "t")
	if err := exec.Command(clang, "-o", exe, src).Run(); err != nil {
		return 0
	}
	start := time.Now()
	if err := exec.Command(exe).Run(); err != nil {
		return 0
	}
	return time.Since(start)
}
