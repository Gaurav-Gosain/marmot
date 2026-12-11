// MARMOT_TRACE=v2=PATH: the execution tracer from the start of the program,
// with no change to the program (the tracer of a marmot top session).
//
// Only the trace build (MARMOT_TRACE_V2=1, the marmot_tracev2 tag) has this
// file: every other build ignores the variable.

//go:build marmot_tracev2

package runtime

import "unsafe"

func init() { traceAutoStart() }

// traceAutoStart starts the tracer when MARMOT_TRACE is v2=PATH and writes
// the trace to PATH from a goroutine of its own. PATH must not exist: a child
// process inherits the variable and must not truncate the trace of its
// parent. A PATH that ends in / names a directory, and each process writes
// its own file there, trace.N with the first N that does not exist, so a
// program and the programs it starts each get a trace. The trace ends with
// the last generation that ended before the program exited.
func traceAutoStart() {
	v := gogetenv("MARMOT_TRACE")
	if !hasPrefix(v, "v2=") || len(v) == len("v2=") {
		return
	}
	path := v[len("v2="):]
	fd := -1
	if path[len(path)-1] == '/' {
		for i := 0; i < 1000; i++ {
			fd = traceAutoOpen(path + "trace." + itoa(int64(i)))
			if fd != -traceEEXIST {
				break
			}
		}
	} else {
		fd = traceAutoOpen(path)
	}
	if fd < 0 {
		print("marmot: MARMOT_TRACE=v2: cannot create ", path, " (error ", -fd, "); the program runs without the trace\n")
		return
	}
	if err := StartTrace(); err != nil {
		rt_close(int32(fd))
		return
	}
	go traceAutoWrite(int32(fd))
}

const traceEEXIST = 17 // EEXIST on Linux and macOS

// traceAutoOpen creates path for writing, and fails if it exists.
func traceAutoOpen(path string) int {
	flags := int32(0x1 | 0x40 | 0x80) // Linux: O_WRONLY | O_CREAT | O_EXCL
	if GOOS == "darwin" {
		flags = 0x1 | 0x200 | 0x800
	}
	b := make([]byte, len(path)+1)
	copy(b, path)
	return rt_open(unsafe.Pointer(&b[0]), flags, 0o644)
}

// traceAutoWrite copies the trace to fd until the tracer stops. After a
// failed write it keeps reading, so the queue of the tracer does not grow.
func traceAutoWrite(fd int32) {
	for {
		b := ReadTrace()
		if b == nil {
			rt_close(fd)
			return
		}
		for fd >= 0 && len(b) > 0 {
			n := rt_write(fd, unsafe.Pointer(&b[0]), uintptr(len(b)))
			if n <= 0 {
				print("marmot: MARMOT_TRACE=v2: a write of the trace failed; the trace ends here\n")
				rt_close(fd)
				fd = -1
				break
			}
			b = b[n:]
		}
	}
}
