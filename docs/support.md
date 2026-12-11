# Support

## Platforms

| Platform | State |
| --- | --- |
| macOS on Apple Silicon | Main development platform. |
| Linux on x86-64 | Works, tested with the same suites. |
| Linux on arm64 | Builds. Not yet run under test. |
| Windows | Not supported. |
| WebAssembly (wasip1/wasm) | In progress. See [WebAssembly](#webassembly). |

## Language

The whole language is supported, including generics, closures, `defer`, `panic` and `recover`,
goroutines, channels, `select`, range over functions, and `unsafe`.

cgo works: packages that `import "C"` build unchanged, with calls both ways (`//export`,
also from C threads), the package's C and assembly files, `#cgo` flags and `pkg-config`, and
gc's pointer passing check. A call to C is a direct native call. Cross compiling cgo packages
needs the target's C headers (`marmot sysroot add`). See [cgo](usage.md#cgo).

purego works (v0.10.x and v0.11.x): `Dlopen`, `RegisterLibFunc` and `RegisterFunc` with a
function pointer type known at compile time or a type argument of generic code, `SyscallN` and
`NewCallback`. See
[purego](usage.md#purego).

Go assembly (`.s` files) is opt-in and works on Linux only. Set `MARMOT_GOASM=1`, and marmot
builds the assembly of module packages with the Go assembler. A package whose assembly marmot
cannot take builds as without the switch. See [Go assembly](usage.md#go-assembly).

Not supported: plugins and the race detector.

## Standard library

marmot compiles Go's own standard library source. Most packages work. Packages checked by the
test suite include:

`bufio`, `bytes`, `context`, `crypto/sha256`, `encoding/base64`, `encoding/hex`,
`encoding/json`, `errors`, `flag`, `fmt`, `io`, `log`, `log/slog`, `maps`, `math`, `math/big`,
`net`, `net/http`, `os`, `os/exec`, `path/filepath`, `reflect` (most of it), `regexp`, `slices`,
`sort`, `strconv`, `strings`, `sync`, `sync/atomic`, `testing`, `text/template`, `time`,
`unicode/utf8`.

Known gaps: `reflect.MakeFunc`, and parts of `runtime` that expose Go's own scheduler
internals. CPU profiles from `runtime/pprof` work (see [marmot prof](usage.md#tests-benchmarks-and-profiles)).
Heap profiles attribute samples to the right allocation sites only with `MARMOT_MSAMPLE=1` (see [usage](usage.md)).

## Test results

Every test builds a program with both compilers and compares output and exit status.

| Suite | Passing | Total |
| --- | --- | --- |
| Core language | 134 | 135 |
| Garbage collection | 13 | 13 |
| Goroutines and channels | 15 | 15 |
| Standard library | 249 | 249 |
| Memory safety | 50 | 50 |
| Struct layout | 49 | 49 |
| Small applications | 12 | 12 |
| Programs from Go's own test suite | 106 | 108 |
| Real open source modules | 34 | 34 |
| All suites | 729 | 735 |

The full list, feature by feature and package by package, is in
[support-matrix.md](support-matrix.md).

## Known differences from Go

These are cases where the Go specification allows more than one behavior and marmot does not
yet match what the standard Go compiler does.

| Area | Difference |
| --- | --- |
| Evaluation order | In a few statement shapes, a variable is read before a function call in the same statement, where Go reads it after. |
| NaN values | The exact bit pattern of a NaN result can differ. It is still a NaN. |
| Floating point | `math.Log` can differ in the last bit for some inputs on arm64. |
| Stack traces | Panic messages match Go. The stack trace that follows has a different layout. |
| String data | In `-release` builds, equal strings built at compile time may share their bytes. Only visible through `unsafe`. |

## WebAssembly

The wasm target (`-target wasip1/wasm`) is in progress. It compiles to 32-bit WebAssembly
(wasm32) and runs under a WASI runtime such as wasmtime. Planned limits: one thread
(GOMAXPROCS=1), no network, no `os/exec`, no cgo.

Known differences from Go's `GOOS=wasip1 GOARCH=wasm`, which uses 8-byte pointers:

| Area | Difference |
| --- | --- |
| Pointer size | Pointers and `unsafe.Pointer` are 4 bytes. `int`, `uint` and `uintptr` stay 8 bytes, as in Go, so integer behavior matches Go's wasm. A `uintptr` holding an address has its upper 4 bytes zero. |
| `unsafe.Sizeof`, `unsafe.Alignof`, `unsafe.Offsetof` | Pointers, maps, channels and functions are 4 bytes instead of 8, interfaces 8 instead of 16. Slices (24 bytes) and strings (16 bytes) keep Go's size: the 8-byte length that follows the pointer is aligned to 8. Structs of pointers and smaller fields shrink. |
| Struct layout | A field after a pointer can start 4 bytes earlier, so offsets differ. |
| `reflect` | `Type.Size`, `Type.Align` and `Type.FieldAlign` report the sizes above. |
| Struct copies of runtime types | A struct that mirrors a runtime struct with a `uintptr` in place of a pointer (as `sync.notifyList` does) is 4 bytes larger per such field than the runtime's; marmot's runtime pads its side to match the standard library's. |
| `//go:wasmimport` | Parameters and results follow Go: `int32`, `uint32`, `int64`, `uint64`, `float32`, `float64` as they are; `bool` as i32; `uintptr`, `unsafe.Pointer` and pointers as i32 (an address in the 32-bit memory); a `string` as its pointer and length. |
