#!/bin/sh
# smoke.sh: check a release tarball on a machine that has only Go.
#
#   scripts/dist/smoke.sh marmot-VERSION-OS-ARCH.tar.xz
#   xz -dc marmot-VERSION-OS-ARCH.tar.xz | scripts/dist/smoke.sh -
#
# The second form reads the tar from stdin, for a machine without xz.
# Unpacks the tarball into a new temporary directory and, with the marmot in it, runs
# version and doctor, then builds and runs three programs: hello world, a net/http server
# and client on the loopback, and a module with two packages. Every file it writes is in
# that directory. Exits 0 when every program prints what it should.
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

exit $fail
