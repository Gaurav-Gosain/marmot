package driver

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/marmot/internal/sysroot"
)

// The runtime core library (runtime/core, C) of a target other than the
// host's: marmot runtime add builds it with the runtime's own Makefile, and
// marmot sysroot add runs that for its target, so a cross build needs no
// make by hand. native.sh and make build only the host and wasm runtimes.

// RuntimeTargets are the targets RuntimeAdd builds for, besides the host.
var RuntimeTargets = []string{"linux/amd64", "linux/arm64", "wasip1/wasm"}

// RuntimeDir is the directory of the runtime core library of goos/goarch
// (musl: for -static), as rtLib finds it for a build without -race and
// without the trace build.
func RuntimeDir(root, goos, goarch string, musl bool) string {
	lib := filepath.Join(root, "build", "lib")
	if musl {
		return filepath.Join(lib, goos+"-"+goarch+"-musl")
	}
	if goos == runtime.GOOS && goarch == runtime.GOARCH {
		return lib
	}
	return filepath.Join(lib, goos+"-"+goarch)
}

// RuntimeInstalled reports whether the runtime of goos/goarch is built.
func RuntimeInstalled(root, goos, goarch string, musl bool) bool {
	return fileExists(filepath.Join(RuntimeDir(root, goos, goarch, musl), "librtcore.a"))
}

// runtimeAddCommand is the marmot command that builds the runtime rtLib
// names for b.
func (b *build) runtimeAddCommand() string {
	if b.cfg.Static {
		return "marmot runtime add -libc musl " + b.goos + "/" + b.goarch
	}
	return "marmot runtime add " + b.goos + "/" + b.goarch
}

// runtimeMakeArgs returns make's arguments that build the runtime of
// goos/goarch into out, with the objects in obj. llvm is the LLVM prefix of
// marmot's clang. A cross target needs its sysroot (marmot sysroot add).
func runtimeMakeArgs(root, goos, goarch string, musl bool, llvm, out, obj string, jobs int) ([]string, error) {
	host := goos == runtime.GOOS && goarch == runtime.GOARCH
	target := goos + "/" + goarch
	if !host && !strings.Contains(" "+strings.Join(RuntimeTargets, " ")+" ", " "+target+" ") {
		return nil, fmt.Errorf("no runtime build for %s from %s/%s (targets: the host, %s)", target, runtime.GOOS, runtime.GOARCH, strings.Join(RuntimeTargets, ", "))
	}
	if musl && goos != "linux" {
		return nil, fmt.Errorf("-libc musl is for Linux targets, not %s", target)
	}
	// The tools marmot uses (clang-22 on PATH, for example), not the
	// Makefile's $(LLVM)/bin defaults.
	args := []string{"-C", filepath.Join(root, "runtime", "core"), "-j" + strconv.Itoa(max(1, jobs)),
		"LLVM=" + llvm, "CC=" + LLVMTool("clang"), "AR=" + LLVMTool("llvm-ar"), "LINK=" + LLVMTool("llvm-link"),
		"OUT=" + out, "OBJ=" + obj}
	switch {
	case musl:
		sr := sysroot.Dir(root, goos, sysroot.MuslArch(goarch))
		if !sysroot.Installed(root, goos, sysroot.MuslArch(goarch)) {
			return nil, fmt.Errorf("the %s runtime for musl needs the musl sysroot: run marmot sysroot add -libc musl %s", target, target)
		}
		args = append(args, "GOOS="+goos, "GOARCH="+goarch, "LIBC=musl", "SYSROOT_DIR="+sr)
	case host:
	case goos == "linux":
		if !sysroot.Installed(root, goos, goarch) {
			return nil, fmt.Errorf("the %s runtime needs the target's C headers: run marmot sysroot add %s", target, target)
		}
		args = append(args, "GOOS="+goos, "GOARCH="+goarch, "SYSROOT_DIR="+sysroot.Dir(root, goos, goarch))
	default: // wasip1/wasm: no C library
		args = append(args, "GOOS="+goos, "GOARCH="+goarch)
	}
	return args, nil
}

// RuntimeAdd builds the runtime core library of goos/goarch (musl: for
// -static) into build/lib with the runtime's Makefile and returns its
// directory. One run at a time: it holds a lock on build/lib/.runtime.lock.
// The new library replaces the old one in one rename, so a build that runs
// meanwhile links the old or the new one, not a part.
func RuntimeAdd(root, goos, goarch string, musl bool, log func(string)) (string, error) {
	mk, err := exec.LookPath("make")
	if err != nil {
		return "", fmt.Errorf("building the runtime needs make: %v", err)
	}
	clang := LLVMTool("clang")
	llvm := filepath.Dir(filepath.Dir(clang))
	lib := filepath.Join(root, "build", "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(filepath.Join(lib, ".runtime.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return "", err
	}
	defer func() { _ = lock.Close() }() // closing releases the lock
	lockWait(lock)
	dir := RuntimeDir(root, goos, goarch, musl)
	tmp, err := os.MkdirTemp(lib, ".runtime-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }() // what is left of an unfinished build
	out, obj := filepath.Join(tmp, "lib"), filepath.Join(tmp, "obj")
	args, err := runtimeMakeArgs(root, goos, goarch, musl, llvm, out, obj, runtime.NumCPU())
	if err != nil {
		return "", err
	}
	log(fmt.Sprintf("building the runtime for %s%s", goos+"/"+goarch, map[bool]string{true: " (musl)"}[musl]))
	cmd := exec.Command(mk, args...)
	var buf bytes.Buffer
	cmd.Stdout, cmd.Stderr = &buf, &buf
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("make %s: %v\n%s", strings.Join(args, " "), err, lastLines(buf.String(), 20))
	}
	if !fileExists(filepath.Join(out, "librtcore.a")) {
		return "", fmt.Errorf("make %s wrote no librtcore.a", strings.Join(args, " "))
	}
	if dir == lib {
		// The host runtime shares build/lib with the other targets'
		// directories: move its files one by one.
		ents, err := os.ReadDir(out)
		if err != nil {
			return "", err
		}
		for _, e := range ents {
			if err := os.Rename(filepath.Join(out, e.Name()), filepath.Join(lib, e.Name())); err != nil {
				return "", err
			}
		}
		return dir, nil
	}
	old := filepath.Join(tmp, "old")
	if err := os.Rename(dir, old); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.Rename(out, dir); err != nil {
		return "", err
	}
	return dir, nil
}

// lastLines returns the last n lines of s.
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
