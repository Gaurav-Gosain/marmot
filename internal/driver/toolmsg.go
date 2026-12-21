package driver

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// toolMessage is the part of a failing tool's output that an error shows.
// The error of a link or a compile is usually at the end, so a long output
// keeps its first 1000 and last 3000 bytes, cut at line ends. Before, only
// the first 4000 bytes stayed. On macOS, ld writes one "was built for newer
// macOS version" warning per object first, so a grpc link error showed only
// those warnings and lost the Undefined symbols lines. Those warnings are
// left out and counted in one line.
func toolMessage(out string) string {
	var kept []string
	newer := 0
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if strings.Contains(line, "was built for newer macOS version") || strings.Contains(line, "was built for newer iOS version") {
			newer++
			continue
		}
		kept = append(kept, line)
	}
	msg := strings.Join(kept, "\n")
	if newer > 0 {
		msg = fmt.Sprintf("(%d linker warnings that an object was built for a newer macOS version are not shown)\n%s", newer, msg)
	}
	const head, tail = 1000, 3000
	if len(msg) <= head+tail {
		return msg
	}
	h := msg[:head]
	if i := strings.LastIndexByte(h, '\n'); i > 0 {
		h = h[:i]
	}
	t := msg[len(msg)-tail:]
	if i := strings.IndexByte(t, '\n'); i >= 0 && i < len(t)-1 {
		t = t[i+1:]
	}
	return fmt.Sprintf("%s\n... (%d bytes left out)\n%s", h, len(msg)-len(h)-len(t), t)
}

// inputNames names the module of each input file in the backend's time
// limit message: the backend sees only file paths (the MLIR cache names
// files by their key), so "while compiling /cache/ab/abcd.mlir" becomes
// "while compiling example.com/app (94 MiB)". names maps input paths to
// module names; other lines are kept as they are.
func inputNames(out string, names map[string]string) string {
	if len(names) == 0 || !strings.Contains(out, "time limit exceeded") {
		return out
	}
	lines := strings.Split(out, "\n")
	for k, line := range lines {
		const at = " while compiling "
		i := strings.Index(line, at)
		if !strings.Contains(line, "time limit exceeded") || i < 0 {
			continue
		}
		path := line[i+len(at):]
		name, ok := names[path]
		if !ok {
			continue
		}
		if fi, err := os.Stat(path); err == nil {
			name += " (" + inputSize(fi.Size()) + ")"
		}
		lines[k] = line[:i+len(at)] + name
	}
	return strings.Join(lines, "\n")
}

// inputSize formats a module's input size: KiB below 1 MiB, else as size.
func inputSize(n int64) string {
	if n < 1<<20 {
		return strconv.FormatInt((n+1023)>>10, 10) + " KiB"
	}
	return size(n)
}
