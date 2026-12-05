<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/brand/banner-dark.svg">
  <img alt="marmot: Go, lowered through MLIR and LLVM to small, fast machine code. The same loop shown as Go source, MLIR with the go dialect, LLVM IR and arm64 instructions." src="docs/img/brand/banner-light.svg">
</picture>

A Go compiler built on MLIR and LLVM. Keep your Go code and your `go.mod`, switch the compiler,
and get small, fast native binaries and errors that show you the fix.

**Status:** experimental. marmot compiles real Go programs, including itself, and checks every
test program's output against Go, but it is new and not ready for production use.

## Quick start

```sh
curl -fsSL https://marmot.gaurav.zip/install.sh | sh
```

The installer downloads the release for Linux (x86-64 or arm64) or macOS (Apple silicon), checks
its SHA-256, and installs it in `~/.marmot`. marmot needs Go 1.27 or newer. On macOS it also
needs the Xcode command line tools. `marmot doctor` checks both.

```sh
mkdir hello && cd hello
printf 'package main\n\nimport "fmt"\n\nfunc main() { fmt.Println("hello, marmot") }\n' > main.go
marmot run main.go
```

Inside any Go module:

```sh
marmot build ./cmd/app             # dev build: fast rebuilds
marmot build -release ./cmd/app    # whole program optimization
marmot test ./...
```

### Build from source

A source build needs Go 1.27, CMake and Ninja.

```sh
git clone https://github.com/Gaurav-Gosain/marmot && cd marmot
make LLVM_RELEASE=1 && make LLVM_RELEASE=1 install   # installs to ~/.marmot, links ~/.local/bin/marmot
marmot doctor                                        # checks the installation
```

`LLVM_RELEASE=1` downloads the official LLVM 22.1.8 release once (about 2 GB, into
`~/.cache/marmot/llvm`), checks it against `scripts/llvm-release.sha256`, and builds against it.
Use it on Linux, where the system LLVM is often another version or has no MLIR. To use an
LLVM 22 that you have with MLIR, run `make LLVM_PREFIX=/path/to/llvm` instead. Homebrew's
`llvm@22` on macOS works with a plain `make`. If no usable LLVM is found, make stops before
CMake and says what to do. `make dist VERSION=v0.1.0` packs a release tarball
(`scripts/dist/build.sh`).

## Against go build

Measured on an Apple M3 Pro, build times on 2026-11-14, newest measurement of each. Every program's output is
checked against Go. Method and every number: [docs/benchmarks.md](docs/benchmarks.md).

| | marmot | go |
| --- | --- | --- |
| hello world with `println`, `-release` | **148 KB** | 1.68 MB |
| hello world with `fmt.Println`, `-release` | **665 KB** | 2.4 MB |
| run time, geometric mean of 43 programs, `-release` | **1.6x faster** | 1.0x |
| first build of `cmd/marmot` (325 packages), empty caches | **4.40 to 4.57 s** | 6.14 to 6.18 s |
| rebuild, nothing changed | **0.05 s** | 0.15 s |
| rebuild after a one line edit in the main package | **0.59 s** | 0.66 to 0.68 s |
| rebuild after a one line edit in a deep package | **0.72 to 0.76 s** | 1.18 to 1.23 s |

Of the 43 programs, 33 are faster than with Go and 10 slower: allocation heavy code and `defer`
in hot loops are where Go still wins.

## What you get

Errors show the source, the exact span, a label on every place involved, and a fix that
`marmot fix` can apply. Off a terminal they are the plain lines the go tool prints; under a
coding agent they are JSON, with the fixes as edits. Every error has a stable code that
`marmot explain` describes.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/shot-error-short-dark.png">
  <img alt="marmot build reporting error M0002, undefined fmt.Printn, with the source line, carets under the span, and the suggested fix fmt.Println as a diff" src="docs/img/shot-error-short-light.png" width="720">
</picture>

One command does what people usually install next to `go`:

| Command | What it does |
| --- | --- |
| `build`, `run`, `test` | Like the go command. Test failures are shown at their line. |
| `check` | fmt, vet, lint, gopls, vuln, tidy, cross builds, nil checks and dead code in one cached pass. |
| `fix` | Applies the suggested fixes of errors and findings, and keeps only what still builds. |
| `fmt` | gofmt and goimports. |
| `watch` | Builds, runs or tests again on every save. |
| `repl` | Go expressions and statements, as you type. |
| `bench`, `prof`, `size` | Benchmarks against `go test` with significance, pprof in the terminal, what a binary is made of. |
| `generate` | `//go:generate`, with each directive's outputs cached. |
| `bind` | Go bindings from a C header. |
| `mcp` | build, run, test, fix, check and explain for coding agents. |
| `explain`, `doctor` | What an error code means; what to fix in the installation. |

**cgo.** Packages that `import "C"` build unchanged. A C call is a direct native call on the
goroutine's stack: an empty C function costs 2.3 ns, against 33 to 57 ns with go's cgo (Linux
on x86-64, `-release`). Release builds optimize the C and the Go together.

**Checks.** `marmot check` runs a project's CI checks in one process over one package graph, and
caches results per package. On a workspace of 10 modules and 204 packages the full set takes
46 s from an empty cache (251 s for the same tools run one by one) and 0.7 s when nothing
changed.

## How it works

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/img/overview-dark.svg">
  <img alt="Go source is type checked and turned into SSA, lowered to MLIR, optimized by Go-aware passes, compiled by LLVM, and linked with the runtime into a native binary" src="docs/img/overview-light.svg">
</picture>

marmot keeps the parts of the Go toolchain that define the language: the `go/types` checker,
the SSA builder and Go's own standard library source. It replaces the parts that generate
code. A small `go` dialect keeps Go's meaning in MLIR long enough to remove bounds checks, keep
objects on the stack and call interface methods directly.

Dev builds use a fast code generator, then compile the same packages again with LLVM on idle
cores so later builds link optimized objects; the incremental front end compiles only changed
packages and their importers. Release builds optimize the whole program at once.

## Documentation

- [Usage](docs/usage.md): every command and flag, build modes, cgo and bindings, checks, error output.
- [Design](docs/design.md): how the compiler and the runtime are put together.
- [Benchmarks](docs/benchmarks.md): speed, size and build time, with the method.
- [Support](docs/support.md): platforms, what works, and known differences from Go.

The name: a marmot is a close relative of the gopher, and it starts with M, like MLIR.
