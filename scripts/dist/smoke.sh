#!/bin/sh
# smoke.sh: check a release tarball on a machine that has only Go.
#
#   scripts/dist/smoke.sh marmot-VERSION-OS-ARCH.tar.xz
#   xz -dc marmot-VERSION-OS-ARCH.tar.xz | scripts/dist/smoke.sh -
#
# The second form reads the tar from stdin, for a machine without xz.
# Unpacks the tarball into a new temporary directory and, with the marmot in it, runs
# version and doctor, then builds and runs three programs: hello world, a net/http server
# and client on the loopback, and a module with two packages. It also builds and runs a
# program with the execution tracer (MARMOT_TRACE_V2=1). Then it builds hello world
# for wasip1/wasm and runs it under Node when there is one, and builds a page with
# -target web. Every file it writes is in that directory, except that SMOKE_OUT, when set,
# gets a copy of hello.wasm (for a run outside a container without Node). Exits 0 when
# every program prints what it should.
set -eu
if [ "$1" = - ]; then tarball=-; else
	tarball=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
	[ -f "$tarball" ] || { echo "smoke: no file $1" >&2; exit 2; }
fi
work=$(mktemp -d "${TMPDIR:-/tmp}/marmot-smoke.XXXXXX")
# Background code generation workers of marmot can still write to the build cache for a
# moment after a build ends, so the removal tries again. The exit status stays.
cleanup() {
	st=$?
	for _ in 1 2 3 4 5; do
		chmod -R u+w "$work" 2>/dev/null
		rm -rf "$work" 2>/dev/null && break
		sleep 2
	done
	if [ -d "$work" ]; then echo "smoke: could not remove $work" >&2; fi
	exit "$st"
}
trap cleanup EXIT
export GOPATH="$work/gopath" GOCACHE="$work/gocache" GOMODCACHE="$work/gopath/pkg/mod"
export GOPROXY=off GOFLAGS=-mod=mod MARMOT_OUTPUT=plain
unset MARMOT_ROOT LLVM_BIN

if [ "$tarball" = - ]; then tar -xf - -C "$work"; else xz -dc "$tarball" | tar -xf - -C "$work"; fi
root=$(echo "$work"/marmot-*)
[ -x "$root/build/bin/marmot" ] || { echo "smoke: no build/bin/marmot in the tarball" >&2; exit 1; }
PATH=$root/build/bin:$PATH
fail=0
check() { # check NAME WANT GOT
	if [ "$2" = "$3" ]; then echo "ok    $1"; else
		echo "FAIL  $1: want $(printf %s "$2" | head -c 200), got $(printf %s "$3" | head -c 400)"
		fail=1
	fi
}

go version
marmot version
marmot doctor || echo "smoke: doctor reported a failure (see above)"

# hello world: one file.
mkdir -p "$work/hello"
cat >"$work/hello/main.go" <<'EOF'
package main

import "fmt"

func main() { fmt.Println("hello, marmot") }
EOF
got=$(cd "$work/hello" && marmot run main.go 2>&1) || true
check hello "hello, marmot" "$got"

# The execution tracer: a program built with MARMOT_TRACE_V2=1 writes a trace that marmot
# top reads. It runs for several 50 ms generations, so the trace has ended ones.
mkdir -p "$work/traced"
cat >"$work/traced/main.go" <<'EOF'
package main

import (
	"fmt"
	"time"
)

func main() {
	c := make(chan int)
	go func() {
		for i := range 30 {
			c <- i
			time.Sleep(10 * time.Millisecond)
		}
		close(c)
	}()
	n := 0
	for range c {
		n++
	}
	fmt.Println("traced", n)
}
EOF
got=$(cd "$work/traced" && MARMOT_TRACE_V2=1 marmot build -o traced main.go 2>&1 &&
	MARMOT_TRACE=v2="$work/traced.trace" MARMOT_TRACE_PERIOD=50 ./traced 2>&1 && head -c 13 "$work/traced.trace") || true
check "trace build" "traced 30
go 1.26 trace" "$got"

# net/http: a server on the loopback and a client that calls it.
mkdir -p "$work/web"
cat >"$work/web/go.mod" <<'EOF'
module example.com/web

go 1.27
EOF
cat >"$work/web/main.go" <<'EOF'
package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
)

func main() {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/greet/{name}", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello, %s", r.PathValue("name"))
	})
	go http.Serve(ln, mux)
	resp, err := http.Get("http://" + ln.Addr().String() + "/greet/gopher")
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	fmt.Println(resp.StatusCode, string(body))
}
EOF
got=$(cd "$work/web" && marmot build -o web . 2>&1 && ./web 2>&1) || true
check net/http "200 hello, gopher" "$got"

# A module with two packages, built with -release.
mkdir -p "$work/mod/stats"
cat >"$work/mod/go.mod" <<'EOF'
module example.com/mod

go 1.27
EOF
cat >"$work/mod/stats/stats.go" <<'EOF'
// Package stats has generic helpers.
package stats

import "cmp"

// Max returns the largest value of xs.
func Max[T cmp.Ordered](xs ...T) T {
	m := xs[0]
	for _, x := range xs[1:] {
		m = max(m, x)
	}
	return m
}
EOF
cat >"$work/mod/main.go" <<'EOF'
package main

import (
	"fmt"
	"slices"
	"strings"

	"example.com/mod/stats"
)

func main() {
	words := strings.Fields("the quick brown fox jumps over the lazy dog")
	slices.Sort(words)
	fmt.Println(stats.Max(3, 9, 4), stats.Max(words...), len(slices.Compact(words)))
}
EOF
got=$(cd "$work/mod" && marmot build -release -o modprog . 2>&1 && ./modprog 2>&1) || true
check module "9 the 8" "$got"

# wasip1/wasm: hello world under Node's WASI, when there is a node.
got=$(cd "$work/hello" && marmot build -target wasip1/wasm -o hello.wasm main.go 2>&1 && echo built) || true
check "wasip1 build" built "$(printf %s "$got" | tail -n 1)"
if [ -n "${SMOKE_OUT:-}" ] && [ -f "$work/hello/hello.wasm" ]; then cp "$work/hello/hello.wasm" "$SMOKE_OUT/"; fi
if command -v node >/dev/null 2>&1; then
	cat >"$work/wasi.mjs" <<'EOF'
import { readFile } from "node:fs/promises";
process.removeAllListeners("warning");
const { WASI } = await import("node:wasi");
const wasi = new WASI({ version: "preview1", args: ["hello"], returnOnExit: true });
const inst = await WebAssembly.instantiate(await WebAssembly.compile(await readFile(process.argv[2])), wasi.getImportObject());
process.exitCode = wasi.start(inst);
EOF
	got=$(node "$work/wasi.mjs" "$work/hello/hello.wasm" 2>&1) || true
	check "wasip1 run" "hello, marmot" "$got"
else
	echo "skip  wasip1 run: no node"
fi

# -target web: a page with WebGPU, from the example in the install, in a module of its own.
mkdir -p "$work/page"
printf 'module example.com/page\n\ngo 1.27\n' >"$work/page/go.mod"
cp "$root/web/examples/triangle/main.go" "$work/page/"
got=$(cd "$work/page" && marmot build -target web -o site . 2>&1 &&
	ls site/app.wasm site/app.mjs site/index.html >/dev/null && echo built) || true
check "web build" built "$(printf %s "$got" | tail -n 1)"

exit $fail
