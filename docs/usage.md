# Usage

marmot follows the `go` command where it can. Run it inside a Go module.

## Commands

| Command | What it does |
| --- | --- |
| `marmot build [packages]` | Compile packages and their dependencies into an executable. |
| `marmot run file.go` | Compile and run a program. |
| `marmot test [packages]` | Compile and run package tests, like `go test`. |
| `marmot fix [packages]` | Apply the suggested fixes of build errors, then of check findings (see [Fixes](#fixes)). |
| `marmot explain CODE` | Describe an error code. With no code, list all of them. |
| `marmot check [packages]` | Run vet, lint, format and the other code checks in one pass (see [Checks](#checks)). |
| `marmot verify [packages]` | Find operations that can panic at run time, and prove the others safe (see [Verify](#verify)). |
| `marmot watch [build\|run\|test]` | Build, run or test again after every change to a `.go` file, `go.mod` or `go.sum`. |
| `marmot repl` | Evaluate Go declarations, statements and expressions interactively. |
| `marmot mcp` | Serve build, run, test, fix and explain to coding agents over the Model Context Protocol. |
| `marmot lsp` | Serve the language server for `.mgo` files on stdin and stdout, as a proxy over gopls. `MARMOT_GOPLS` sets the gopls command. |
| `marmot play [dir]` | Serve a playground on this machine: an editor, Run, and the program at each compiler stage (see [Playground](#playground)). |
| `marmot fmt [packages]` | Format Go source and fix its imports, as goimports does. `-l` lists, `-d` shows a diff, `-check` fails when a file is not formatted. |
| `marmot generate [packages]` | Run `//go:generate` directives, restoring cached outputs when nothing they depend on changed. |
| `marmot size BINARY` | Size by section, package and function; `-why FUNC` shows a chain of calls from `main` to a function. |
| `marmot bench [package]` | Run benchmarks several times; `-vs go` compares with `go test`, `-compare FILE` with a saved run. |
| `marmot prof PROFILE` | Read a pprof profile: top functions, call tree (`-tree`), annotated source (`-list`). |
| `marmot sysroot add linux/arm64` | Fetch the C headers of a target and build marmot's runtime for it, to cross compile. |
| `marmot runtime add linux/arm64` | Build marmot's runtime for a target again (`sysroot add` does it for you). |
| `marmot install-std` | Compile the standard library into the build cache once, so that the first build of a program is fast. Run it after each install or upgrade, and once for each cross target (`-target`). |
| `marmot cgo show main.go` | List a file's C functions with their prototypes and call paths, its C types and exports. |
| `marmot doc [packages]` | Write a static documentation site for packages, with pages for people and files for coding agents (see [Package documentation](#package-documentation)). |
| `marmot bind HEADER` | Generate Go bindings (a plain cgo file) from a C header; see [Bindings from C headers](#bindings-from-c-headers). |
| `marmot doctor` | Check the installation and the environment and say what to fix. |
| `marmot env`, `marmot list`, `marmot mod` | Run `go env`, `go list` or `go mod` with the same arguments, for tools that run marmot in place of `go` (see [marmot in place of go](#marmot-in-place-of-go)). |
| `marmot completion SHELL` | Print shell completion for bash, zsh, fish or powershell. |
| `marmot cache` | Show the build cache size. `cache trim` and `cache clean` shrink or remove it. |
| `marmot version` | Print the version. |

## Build modes

There are two modes, because fast rebuilds and deep optimization pull in opposite directions.

| Mode | Command | Use it for |
| --- | --- | --- |
| dev (default) | `marmot build` | Day to day work. Each package is compiled on its own and cached. |
| release | `marmot build -release` | Shipping. The whole program is optimized together. Builds take longer. |

Three things keep dev builds fast. Each is on by default and has a switch:

| Part | What it does | Off with |
| --- | --- | --- |
| Fast code generator (tier 0) | Writes machine code directly, without LLVM. The code is not optimized. | `MARMOT_TIER0=0` |
| Background optimization (tier 1) | After a dev build returns, the packages it compiled are compiled again with LLVM at `-O2` on idle cores; later builds link those objects. A build without a change does not wait for that link: it copies the program it has, and a background process links the better one for the build after it. | `MARMOT_TIER1=0` |
| Incremental front end | Type checks and compiles only the changed packages and the packages that import them. | `MARMOT_INCREMENTAL=0` |

Release builds never use tier 0.

With tier 1 on, a dev build links the objects that tier 1 has finished so far.
So two dev builds of the same source can give different bytes.
For byte-identical output, set `MARMOT_TIER1=0` or build with `-release`.

## Common flags

| Flag | Meaning |
| --- | --- |
| `-o file` | Name of the output file. marmot creates its directory if the directory does not exist. |
| `-release` | Release mode: whole program optimization at `-O3`. |
| `-O level` | Optimization level: `0`, `1`, `2`, `3`, `s` or `z`. `z` gives the smallest binary. |
| `-s` | Leave out file and line tables. Smaller binary, but panics show no source lines. On wasm, `-s` also removes the whole name section. With `-release` alone, a wasm module keeps the function and global names and loses the data segment names. |
| `-trimpath` | Record no directory of the build machine: standard library files as `runtime/proc.go`, module files as the module path plus the file (`example.com/app/main.go`, with `@version` for a dependency), as `go build -trimpath` does. Use it for binaries you publish. |
| `-static` | Link a static Linux executable with musl (needs `marmot sysroot add -libc musl linux/ARCH`). |
| `-buildmode=pie` | Link a position independent Linux executable. The executable image then gets a random address (ASLR). The default Linux executable has a fixed address, as `go build` makes it, and starts faster. |
| `-target triple` | Build for another platform, for example `linux/amd64`. `-target web` builds for a web page (see [Web pages](#web-pages)). |
| `-tags a,b` | Build tags. |
| `-pgo-gen`, `-pgo file` | Profile guided optimization: build an instrumented binary, run it, then build again with the profile. |
| `-emit kind` | Stop early and write `mlir`, `llvm` or `obj` instead of an executable. |
| `-v`, `-x` | Print progress and timing, or the commands that run. |
| `-cover` | Build with coverage counters, as `go build -cover` does (see [Coverage](#coverage)). |
| `-allocs`, `-allocs-all` | Report the allocation sites of the main module (or of every package): heap or stack, and why (see [Allocation report](#allocation-report)). |
| `-gc precise`, `-gc none` | Garbage collector. The default is `precise`. With `none`, the program never collects garbage. |
| `-gpu`, `-gpu=sm_XX` | Run parallel loops and kernel funcs on an NVIDIA GPU when the machine has one at run time. The default code is PTX for sm_75. `MARMOT_GPU=0` at run time keeps the code on the CPU. A kernel func that cannot run on the GPU runs on the CPU. The build then prints a line with the kernel and the reason. |
| `-gpu=strict`, `-gpu=sm_XX,strict` | With `-gpu`: stop the build when a kernel func cannot run on the GPU. |
| `-gpu=fast`, `-gpu=sm_XX,fast` | With `-gpu`: run `gpu.Sin`, `Cos`, `Exp`, `Log`, `Tanh` and `Pow` with libdevice, the math library of the CUDA toolkit. marmot reads libdevice from the toolkit on the build machine (`CUDA_PATH`, `CUDA_HOME`, the `nvcc` on `PATH`, `/usr/local/cuda` or `/opt/cuda`). Results can differ from the CPU in the last bits, within the error bounds of the CUDA Math API. Without a toolkit, the kernels use Go's math code, and a strict build stops. |
| `-gpu-remarks` | With `-gpu`: print for each parallel loop if it became a GPU kernel, and the reason when it did not. The build does not use the object cache. |
| `-dialect llvm`, `-dialect go` | MLIR dialect level. The default is `go` with `-release` and `llvm` otherwise, or the value of `MARMOT_DIALECT`. |
| `-work` | Print the temporary work directory and keep it after the build. |
| `-color auto` | Color in human output: `auto`, `always` or `never`. `NO_COLOR` turns `auto` off. |

## Examples

Smallest possible binary:

```sh
marmot build -release -O z -s -o app ./cmd/app
```

Build for Linux from a Mac:

```sh
marmot build -target linux/amd64 -o app-linux ./cmd/app
```

Run the tests of the current module:

```sh
marmot test ./...
```

Apply the safe fixes of the build errors, then see what an error code means:

```sh
marmot fix ./cmd/app
marmot explain M0014
```

Format the module and fix its imports:

```sh
marmot fmt ./...
```

Rebuild and restart a server on every save:

```sh
marmot watch run ./cmd/server -port 8080
```

Try an expression:

```sh
echo 'strings.Fields("a b c")' | marmot repl
```

Compare benchmarks with `go test`, then look at a CPU profile:

```sh
marmot bench -vs go -cpuprofile cpu.out ./pkg
marmot prof -tree cpu.out
```

See what a binary is made of, and why a function is in it:

```sh
marmot size -why fmt.Sprintf ./app
```

Check the installation:

```sh
marmot doctor
```

## The build cache

Compiled packages are cached, so a rebuild with no changes does almost no work. The cache is
capped at 4 GB by default and old entries are removed automatically. Set `MARMOT_CACHE_MAX_MB` to
change the cap.

## Environment variables

| Variable | Meaning |
| --- | --- |
| `GOMAXPROCS` | Number of threads that run Go code, as in Go. |
| `GOGC` | Garbage collection target percentage, as in Go. The minimum heap goal of 4 MiB also scales with `GOGC`, as in Go. |
| `GOAMD64`, `GOARM64` | The lowest CPU that the program supports, as in Go. The defaults are `v1` and `v8.0` (`apple-m1` on macOS). `GOARM64` takes `v8.0` to `v9.5`, with `,lse` and `,crypto`. A value that Go does not accept stops the build. marmot makes the same code on every build machine. Set these variables in the environment: marmot does not read the values that `go env -w` stores. |
| `MARMOT_CACHE_MAX_MB` | Size cap of the build cache in megabytes. |
| `MARMOT_RELEASE=1` | Make `-release` the default. |
| `MARMOT_GOASM=1` | Build the Go assembly (`.s` files) of module packages. Linux only. See [Go assembly](#go-assembly). |
| `MARMOT_STATIC_NOCGO=1` | With `CGO_ENABLED=0` in the environment, link a static Linux executable with musl, as `go build` does. Run `marmot sysroot add -libc musl GOOS/GOARCH` first. Without the musl sysroot, the executable is dynamic and `-v` says why. |
| `MARMOT_MIXED=1` | Do not stop when `build/bin/marmot-backend` or a runtime library is older than its sources in the marmot root. Use it only for a deliberate mix, for example to bisect one side. `marmot doctor` shows the state of each product. |
| `MARMOT_OUTPUT` | Diagnostic output: `json`, `human` or `plain`. See below. |
| `NO_COLOR` | Turn off color in human output. |
| `MARMOT_ALLOC_REPORT=FILE` | Write the code generator's allocation decisions to FILE, one JSON object per line (see [Allocation report](#allocation-report)). |
| `MARMOT_TIER0=0` | Dev builds use LLVM instead of the fast code generator (the default). Slower builds, faster code. |
| `MARMOT_FAST_PARSE=0` | Dev builds read the compiler's intermediate text with the general MLIR parser instead of the fast reader (the default). Slower builds, same output. |
| `MARMOT_VERIFY=1` | Verify every module before code generation, also in dev builds (they skip it by default). |
| `MARMOT_TIER1=0` | Turn off background tier 1: after a dev build returns, the packages it compiled are compiled again with LLVM at -O2 on idle cores, and later builds link those objects. |
| `MARMOT_INSTANCE_PART=0` | Keep imported generic functions in the main module. By default, x86-64 development builds cache them separately when the main package fits in one module. This applies only to executable builds that use a package argument. Named files stay together. |
| `MARMOT_USER_PART=1` | Cache helpers and callbacks with generic instances in small packages of the main module. This experiment requires the instance part. On Linux, it can reuse helpers when an edit shifts their source lines. |
| `MARMOT_STD_AUTO=1` | Opt-in. A dev build starts `marmot install-std` in the background once per toolchain, so first builds of other programs link the standard library at -O2. It does not run under CI, without a terminal, with a keyed `MARMOT_` switch set, or with under 1 GB of free cache space. |
| `MARMOT_KEEP_RECURSION=0` | `-release` and `-O 2` builds let LLVM turn a function that calls itself into a loop. Code such as a recursive Fibonacci then runs faster. `runtime.Caller`, `runtime.Callers` and panic traces show one frame for the whole recursion, where gc shows one per level. By default each level keeps its frame, except on `GOOS=js` and `GOOS=wasip1`. There, `runtime.Callers` has no frames to show, and deep recursion fills the stack of the host. `MARMOT_KEEP_RECURSION=1` keeps the frames on wasm too. |
| `MARMOT_KEEP_SYMBOLS=1` | Keep the whole symbol table in the binary, local symbols included. Profilers and `nm` then show every function. The binary is larger. |
| `MARMOT_WASM_DWARF=1` | wasip1/wasm: keep the DWARF sections in the module. A wasm module has no DWARF by default, as with gc. Use this switch to debug in a browser with a DWARF extension (Chrome: C/C++ DevTools Support) or in a wasm debugger. The module is 20 to 40 percent larger. `-target workers` and `-target web` never keep DWARF. |
| `MARMOT_WASM_FRAMES=1` | Experimental. wasip1/wasm: the module keeps a frame stack for each goroutine. `runtime.Caller`, `runtime.Callers`, panics and goroutine dumps then show functions and lines on any host, as with gc. `MARMOT_WASM_FRAMES=fn` keeps only the function names. The module is about 20 percent larger. |
| `MARMOT_WASM_WHOLE=1` | Opt-in. wasip1/wasm: dev and -O 2 builds use the whole program front end. Unused methods are removed, so the module is smaller (about 30 percent for a Bubble Tea program). Builds are slower because no cached package is used. Native builds do not change. |
| `MARMOT_WASM_SIMD=1` | Opt-in. wasip1/wasm: the code uses 128-bit SIMD (simd128). Every current browser, Node.js and wasmtime run it. An engine without SIMD rejects the whole module. |
| `MARMOT_FLOATREF=1` | Opt-in. wasip1/wasm: a struct or array parameter of only floats and over 32 bytes, such as a 4x4 matrix, goes to the function as a pointer to a copy. The function can then load it into SIMD registers directly. `MARMOT_FLOATREF=all` does this on every target. Calls to C keep the C ABI. |
| `MARMOT_LD` | Linux: the linker of native executables. marmot uses `ld.lld` when it finds one (the default, `lld`). `bfd` selects clang's default linker, GNU ld. `mold` selects mold. `marmot doctor` shows the linker that marmot uses. Cross, `-static`, darwin and wasm links do not change. |
| `MARMOT_STACKMAPS_LLVM=1` | Experimental. Linux amd64, Linux arm64 and macOS arm64: builds with an `-O` level or `-release` record the frame words that hold live pointers at each call. The collector then skips the other frame words, so a dead pointer in a frame does not keep memory alive. A stack object that the code reaches after a call only through a pointer is scanned only when a scanned word points into it. The machine code does not change. On macOS the larger pc table moves the data segment, so only the page addresses in the code change. With `-release`, the pc table of 12 programs in `bench/programs` (`bintrees` to `fmtlog`) is 21 to 37 percent larger. Small programs show the largest increase. `MARMOT_STACKMAPS_CHECK=poison` at run time overwrites the skipped words, so a wrong map shows as a crash or a wrong result. |
| `MARMOT_STACKMAPS_LLVM_CANDS=0` | Experimental. With `MARMOT_STACKMAPS_LLVM=1`: the collector scans every stack object that the code used before a call. Use it to compare memory use with and without the stack object rule. |
| `MARMOT_ITABCACHE=1` | Opt-in. Each assertion to a non-empty interface (`x.(I)`, a type switch case `I`, a conversion between interface types) checks a cache of four itabs at its site before it calls the runtime. Each site adds 32 bytes of data and about 200 bytes of code. |
| `MARMOT_GPU_RESIDENT=1` | Opt-in. With `-gpu`, the slices of `go for` loops in an outer loop stay on the GPU from one pass to the next. marmot copies the written bytes back when the outer loop ends, or before other code in the loop uses memory. `-gpu-remarks` shows each residency region, and the reason when a loop gets none. |
| `MARMOT_GPU_METAL=0` | macOS: the kernels of package `gpu` run on the CPU device. By default they run on the GPU with Metal. `marmot gen` writes each kernel in the Metal Shading Language, and the program compiles it when it first launches the kernel. Without a Metal device, or with `MARMOT_GPU=0` at run time, the kernels run on the CPU. Kernel arithmetic does not fuse a multiply and an add on any device, the CPU device included. So Metal arithmetic gives the bits of the CPU device. Sin, Cos, Exp, Log, Tanh and Pow use Metal's precise functions. Their results can differ from the CPU device's, within the error bounds of the Metal Shading Language specification. With `MARMOT_GPU_EXACT=1`, these six functions give the bits of the CPU device. |
| `MARMOT_GPU_VULKAN=1` | Linux, opt-in: the kernels of package `gpu` run on the GPU with Vulkan 1.3. `marmot gen` writes each kernel as a SPIR-V module, and the program compiles it when it first launches the kernel. With `-gpu`, the kernels stay on CUDA. Without a usable Vulkan device, or with `MARMOT_GPU=0` at run time, the kernels run on the CPU. Set `MARMOT_GPU_VULKAN_DEVICE=N` to use device N in the order of `vulkaninfo`. By default, the program uses the first discrete GPU. Kernel arithmetic does not fuse a multiply and an add on any device, the CPU device included. So Vulkan arithmetic gives the bits of the CPU device. Division and `Sqrt` are exact. A device that cannot keep subnormal floats can flush them to zero. Sin, Cos, Exp, Log, Tanh and Pow use the GLSL.std.450 functions, within the error bounds of the Vulkan specification. With `MARMOT_GPU_EXACT=1`, these six functions give the bits of the CPU device. |
| `MARMOT_GPU_STRICT=1` | Same as `-gpu=strict`: a `-gpu` build stops when a kernel func cannot run on the GPU. |
| `MARMOT_GPU_FAST=1` | Same as `-gpu=fast`: the math functions of package `gpu` run with libdevice from the CUDA toolkit. |
| `MARMOT_GPU_EXACT=1` | Opt-in: `gpu.Sin`, `gpu.Cos`, `gpu.Exp`, `gpu.Log`, `gpu.Tanh` and `gpu.Pow` give the bits of the CPU device on Metal, Vulkan and WebGPU. `marmot gen` writes them as integer code that does each float64 step of Go's functions. The result does not depend on how the GPU rounds floats or flushes subnormals. Huge arguments, subnormals, infinities and NaNs also give the bits of the CPU device. Kernels that call these functions run slower. They need no 64-bit integers on the GPU (`shaderInt64`). CUDA and the CPU device give these bits without the switch. |
| `MARMOT_GPU_FMA=1` | Opt-in. With `-gpu`, `go for` loops on the GPU can fuse a multiply and an add into one instruction (FMA). Float results can then differ from the CPU in the last bits. |
| `MARMOT_ESC_CAPTURE=0` | A value stored into a variable that closures capture escapes always. By default it escapes only if a load of the variable escapes or a capturing closure escapes. Closures that stay in the frame and only read the variable then keep the value on the stack. |
| `MARMOT_DWARF=1` | Linux: keep DWARF line tables and the function symbols in the binary. gdb and lldb can then stop at file:line, and `perf report` shows function names and lines. The binary is larger. `MARMOT_DWARF=raw` does not compress the sections. Delve does not work with marmot binaries. |
| `MARMOT_MSAMPLE=1` | Opt-in. Native builds: the heap profile (`runtime.MemProfile`, the pprof heap and allocs profiles) samples allocations as gc does, at the line that allocates. Without it, the runtime samples only allocations that take its slow path, so a site can get too many samples or none. With `runtime.MemProfileRate = 1` it records every allocation. Build the runtime for it once with `make -C runtime/core msample` in the marmot root. |
| `MARMOT_MAPDIR=1` | Opt-in. Maps grow one table of at most 1024 slots at a time, as gc does since Go 1.24. A large map then never holds its old and new arrays together, so its peak memory is lower. Without it, a map is one table that is rebuilt whole when it is full. It turns `MARMOT_INIT_SNAPSHOT` off. |

### marmot.env

A `marmot.env` file in the root of the main module (the directory of `go.mod`) sets `MARMOT_` variables for every marmot command in that module. Write one `MARMOT_NAME=VALUE` per line. A line that starts with `#` is a comment. A variable that the environment sets keeps the value of the environment. marmot reports other lines and does not use them.

```
# marmot.env
MARMOT_RELEASE=1
```

`marmot doctor` shows each setting of the file. `marmot build -x` and `marmot test -x` print them before the commands.

## marmot in place of go

Some tools run the `go` command to build Go code. Give them the path of marmot instead. marmot builds the program. `marmot env`, `marmot list` and `marmot mod` run the go command with the same arguments, so the tool sees the same packages that marmot compiles. `marmot env` also prints two variables of its own: `MARMOT_ROOT`, the marmot root, and `MARMOT_WASM_EXEC`, the `wasm_exec.js` that a page loads with a js/wasm program that marmot built (gc's is `$(go env GOROOT)/lib/wasm/wasm_exec.js`). `marmot build` takes the go flags `-overlay`, `-mod`, `-trimpath`, `-buildvcs` and `-tags`. It accepts `-asmflags` and does not use it. With `GO111MODULE=off`, `marmot build` runs `go build`, because marmot does not build in GOPATH mode.

Next.js Go route handlers (`route.go`, Next.js 16.5 and later):

```
TURBOPACK_GO=$(command -v marmot) next build
```

Turbopack runs marmot with a cleared environment. Put settings such as `MARMOT_RELEASE=1` in [marmot.env](#marmotenv).

## Tests, benchmarks and profiles

On a terminal `marmot test` shows each failure first, at the line of its `t.Error` or `t.Fatal`
with the source, then every test and subtest with its status and time, then a summary. Off a
terminal the output is the same as `go test`. `marmot test -watch` runs the tests again after
every change.

`marmot test -target js/wasm`, or `marmot test` with `GOOS=js GOARCH=wasm` in the environment,
builds the tests for js/wasm and runs them under Node.js with `lib/wasm/wasm_exec_node.js`, as
`go test` runs gc's js/wasm tests. `marmot run` runs a js/wasm program the same way. Set `NODE`
to use a Node.js that is not on the path. The program writes to stdout and stderr, and it cannot
read files.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/shot-test-dark.png">
  <img alt="marmot test: a failing test shown at the line of its t.Errorf, then every test with its status and time, then the summary" src="img/shot-test-light.png" width="720">
</picture>

`marmot bench -vs go ./pkg` builds the package's benchmarks with marmot and with `go test`,
runs them alternately (`-count`, default 6), and prints the median and spread of each, the
change and whether it is significant (Mann-Whitney U, as benchstat does). Benchmarks are built
at `-O 2` unless you give a level or `-release`. A benchmark under 1 ns per iteration gets a
note: the optimizer probably removed work whose result was unused. `-cpuprofile FILE` profiles
the last run; read it with `marmot prof FILE`. `-bench REGEXP` selects the benchmarks, and
`-benchtime` sets the time or the iterations of each run, as `-test.benchtime` does. `-timeout`
limits each run of a benchmark binary (default 30m). `-save FILE` writes the raw results, which
`-compare FILE` reads in a later run.

`marmot prof` reads any pprof CPU or memory profile: the functions with the most cost (flat
and cumulative), the hottest path, `-tree` for the call tree as a text flame graph, `-list
REGEXP` for the source of matching functions with the cost of each line, `-sample
alloc_space` and friends for memory profiles, `-json` for programs. `-min PCT` leaves out the
tree nodes below PCT percent of the total (default 1).

`marmot prof -wakeups PROGRAM [arguments]` shows what a long running program costs while
idle: it runs the program, leaves out the first 10 seconds (`-settle`), and reports the next 60
(`-window`) as wakeups per second by cause (timer, goroutine readied, netpoll, GC, signal,
scheduler) and by source site, with file and line: a ticker's wakeups point at the code that made
it, with its period.

    $ marmot prof -wakeups -settle 2s -window 6s ./server
    server: 1.00 wakeups/s (6 in 6.0 s, after 2.0 s to settle)
    ...
         1.00/s      6  timer             main.poll (./main.go:9), every 1s

The program must be built by marmot (its runtime writes the trace, `MARMOT_TRACE=wakeups=FILE`);
`-trace FILE` reads a trace written earlier, `-json` gives the report as one object.

Programs built by marmot record CPU profiles with the standard `runtime/pprof` API
(`pprof.StartCPUProfile`), so the same profile can be read with `marmot prof` or `go tool
pprof`. On Linux each thread is sampled on its own CPU clock; on macOS the process timer is used.

## Execution trace and marmot top

A program built with `MARMOT_TRACE_V2=1` in the environment of `marmot build` has the execution
tracer. It writes the trace format of Go 1.26, so `go tool trace` and `golang.org/x/exp/trace`
read it. The program can start the tracer with `runtime/trace`, as with gc. To trace a program
from its start with no change to it, run it with `MARMOT_TRACE=v2=PATH`:

    MARMOT_TRACE_V2=1 marmot build -o app .
    MARMOT_TRACE=v2=app.trace ./app

- PATH must not exist. A child process gets the same variable, and it does not write over the trace
  of its parent.
- A PATH that ends in `/` names a directory. Each process writes its own file there, `trace.N`.
- `MARMOT_TRACE_PERIOD=MS` sets the length of a generation (1000 ms by default).
- The trace ends with the last generation that ended before the program exited.
- The tracer works in native builds without `-race` and `-static`.

`marmot top` shows a running program from its trace. The screen has these parts:

- A header with the live numbers of the window and a histogram of the heap per generation.
- A strip of goroutines, GC cycles and stop-the-world pauses per generation. A band marks the window.
- Goroutine lanes over the window, coloured by state and wait reason. A row is all goroutines, a
  group of goroutines with the same start function, or one goroutine of an open group.
- A detail pane for the selected row: time in each state, the sites that blocked the longest, and
  the goroutines with their state now.

A terminal of 150 by 40 or more shows the lanes and the detail pane side by side. A smaller
terminal stacks them.

    marmot top app.trace          # follow a trace that a program writes
    marmot top -- ./app ARGS      # run the program with the tracer on and follow it

When the output is not a terminal, `marmot top` reads the trace to its end and prints one frame as
text. With `--`, the output of the program goes to `output.log` beside the trace. For a program that uses
the terminal, such as a TUI, run it in one pane with `MARMOT_TRACE=v2=FILE` and `marmot top FILE` in
another.

| Key | Action |
|---|---|
| left, right | move the window by one generation |
| shift+left, shift+right | widen or narrow the window |
| f | follow the newest generation |
| space | pause the view |
| up, down, enter | select a group, open it into its goroutines |
| esc | clear the selected blocking site |
| q | quit |

| Mouse | Action |
|---|---|
| click on the strip or the histogram | move the end of the window to that generation |
| drag on the strip or the histogram | set the window to the generations under the drag |
| wheel on the strip | move the window by one generation; with shift, widen or narrow it |
| click on a row | select the row; a second click opens or closes a group |
| wheel on the lanes | scroll the rows |
| click on a blocking site | mark the rows whose goroutines blocked there; a second click clears it |
| pointer on the strip | show the numbers of the generation under the pointer |

| Flag | Default | Meaning |
|---|---|---|
| `-mem` | 64 | memory limit of marmot top in MiB; it also sets how many lane segments it keeps |
| `-frames` | 480 | generations to keep |
| `-segs` | from `-mem` | lane segments to keep |
| `-period` | 250 | generation length in ms for a program that marmot top runs |
| `-once` | off | read a trace file to its end and stop following it |

A trace grows by about 2.5 MB a minute for an interactive program at a 250 ms period.

## Race detector

`-race` builds the program with the data race detector, as `go build -race` does. Use it with
`marmot build`, `marmot run` and `marmot test`. It works for native linux/amd64 builds only, and
not with `-static`. Build the race runtime once first:

    make -C runtime/core race COMPILER_RT=DIR

DIR is the `compiler-rt` directory of an LLVM source tree. Get it from the `llvm-project` source
archive of an LLVM release (github.com/llvm/llvm-project/releases), or clone that repository.

A race build reports each data race on stderr in gc's format, with the stack of both accesses
and the place where the memory was allocated. The program exits with status 66 when it found a
race. Builds without `-race` do not change.

In a race build, package `gpu` runs each thread of a kernel on a goroutine of its own. The race
detector then reports two threads that use the same memory without a barrier between them, with
the line of each access.

gc's race tests (`runtime/race/testdata`) are listed in `tests/race/list.txt` with their status.
marmot finds the races of 348 of the 362 that run. No test reports a race that is not there.
These races are not found yet:

- A struct value that a goroutine sends on a channel while another goroutine writes a field
  of it (`TestRaceNestedStruct`).
- A write of a whole struct through a pointer against a write of one field
  (`TestRaceStructInd`).
- A value that a conversion to an interface reads while another goroutine writes it
  (`TestRaceIssue12664_2`, `_3`, `_4`).
- Reads and writes through `reflect.Value` (`Set`, `Int`, `reflect.Copy`:
  `TestRaceReflectRW`, `WW`, `CopyWW`).
- A buffer that `os.File.Read` or `ReadAt` fills while another goroutine reads it
  (`TestRaceIssue5567`, `TestRaceIssue51618`).
- `string(b)` against `copy` into the same byte slice (`TestRaceSlice4`).
- A method call through an embedded pointer field against a write of that field
  (`TestRaceMethodThunk3`).
- A read and a write of package variables by two goroutines that `go f()` starts directly
  (`TestRaceIntRWGlobalFuncs`).
- Two cleanups (`runtime.AddCleanup`) that write the same variable
  (`TestRaceBetweenCleanups`).

## Coverage

`-cover` builds the program with coverage counters, as `go build -cover` does. Use it with
`marmot build`, `marmot run` and `marmot test`.

- `-covermode` selects `set`, `count` or `atomic`. The default is `set`, and `atomic` with
  `-race`.
- `-coverpkg` names the packages to cover, as comma separated patterns. Without it, marmot covers
  the packages that the command names. `marmot test` covers the package under test. The program
  writes the data also when `-coverpkg` does not name its main package.
- Packages of the standard library are not covered.

A program built with `-cover` writes its coverage data to the directory in `GOCOVERDIR` when it
exits, also when it calls `os.Exit`. Create the directory first. A program that stops with a
panic writes no data, as with gc. Read the data with `go tool covdata`:

    $ mkdir covdata
    $ marmot build -cover -o app .
    $ GOCOVERDIR=covdata ./app
    $ go tool covdata percent -i=covdata

`marmot test -cover` prints the percentage of statements that the tests run. `-coverprofile
FILE` writes a profile that `go tool cover` reads:

    $ marmot test -coverprofile cover.out ./pkg
    $ go tool cover -html=cover.out

marmot runs the `cover` tool of the Go toolchain, so the blocks and the counts are the same as
with gc. The data files and the profile have the formats of gc.

## Binary size

`marmot size app` lists the sections of the executable, the code of each package and the
largest functions (names come from marmot's line table, or from the symbol table for other
binaries). `-pkg fmt` lists one package's functions; `-why fmt.Sprintf` prints a chain of direct
calls from `main` to the function, which says why it is linked in.

C code is listed by where it comes from: each cgo package's C files (`github.com/mattn/go-sqlite3
(C)`), the runtime core, static libraries of `#cgo LDFLAGS` (`libz.a`) and, with `-static`,
musl's C library. The link records this in a small table in the binary (cgo and `-static`
builds only, not with `-s`):

```
      1.1 MB   16.1%  github.com/mattn/go-sqlite3 (C)          ######
     69.9 KB    1.0%  runtime core (C)                         #
     50.0 KB    0.7%  libc (musl)                              #
```

## Allocation report

`marmot build -allocs` prints, for each allocation in the main module that goes to the heap,
where it is, what it allocates and why it could not stay in the stack frame. `-allocs-all`
does the same for every package, the standard library included. Packages are compiled again
for the report, so the build cache does not hide them.

```text
note[M0111]: heap allocation: composite of `point` (16 bytes) in example.com/ad.newPoint
 --> ./main.go:9:42
  |
9 | func newPoint(x, y int) *point { return &point{x, y} }
  |                                          ^^^^^^^^^^^ returned from the function

note[M0111]: heap allocation: make-slice of `[4]point` (64 bytes) in example.com/ad.main
  --> ./main.go:20:8
   |
20 |     ps := make([]point, 0, 4)
   |           ^^^^^^^^^^^^^^^^^^^ passed to append, which may keep it (line 22)

note[M0111]: heap allocation: box of `int` (8 bytes) in example.com/ad.main
  --> ./main.go:27:23
   |
27 |     fmt.Println(sum(ps), keep.x)
   |                          ^^^^^^ stored in the variadic arguments, which are passed to fmt.Println, which may keep it

6 allocation sites: 5 on the heap, 1 on the stack
```

The reason is the first use that makes the value escape: returned, stored in a global or in
memory that outlives the function, passed to a call that may keep it, captured by a closure,
sent on a channel, converted to an interface, or too large for the frame. A conversion or a
small `make` that does not escape still goes on the heap when frame buffers are off
(`MARMOT_STACKCONV=0`). The reason then says so. A heap allocation
inside a loop gets a note, since it happens once per iteration. Sites the back end may still
move to the stack are marked as such.

The kinds are `new`, `composite`, `var` (a local whose address escapes), `varargs`, `closure`,
`make-slice`, `make-map`, `make-chan`, `box` (a value converted to an interface) and `convert`
(string and byte or rune slice conversions). With `-json` each site is a diagnostic with code
M0111, followed by a summary line `{"kind": "allocs", "sites", "heap", "heapInLoops",
"stack", "region", "static"}`.

`MARMOT_ALLOC_REPORT=FILE` writes the raw decisions of any build, stack sites included, one
JSON object per line:

```json
{"fn":"example.com/ad.newPoint","pos":"/src/ad/main.go:9:47","kind":"composite","type":"point","bytes":16,"where":"heap","reason":"returned from the function (line 9)","final":true}
```

`where` is `stack`, `heap`, `region` (in the caller's region, freed when the caller is done) or
`static`. `final` is false when the back end may still change the decision.

## Numeric directives

Two directives change how marmot compiles one function, and one directive
changes how it compiles one loop. gc ignores them, so the same source builds
with go.

`//marmot:fastmath` takes a comma-separated list of flags:

| Flag | Effect |
| --- | --- |
| `contract` | A multiply and an add can become one fused multiply-add (FMA) instruction, with one rounding instead of two. The Go specification allows this fusion. |
| `reassoc` | Float additions and multiplications can be reordered, so a reduction such as `s += x[i] * y[i]` vectorizes. The result can differ from the source order in the last bits. |

The flags apply to the float operations of the function and of the calls
that are inlined into it. Callers and functions that are not inlined keep
Go's order. marmot reports an unknown flag as an error.

`//marmot:target x86-64-v3` (or `x86-64-v3 x86-64-v4`) compiles the function
for each named x86-64 level in addition to the build's level. Each call
runs the copy for the highest level that the CPU supports. A build for that
level or a higher one (`GOAMD64=v3`) makes no copies. Other architectures
ignore the directive. Tracebacks, `runtime.Callers` and profiles show the
function's own name.

An x86-64 build for the default level (`GOAMD64=v1`) makes these copies
without a directive for each function that uses `bits.OnesCount`,
`math.Floor`, `math.Ceil`, `math.Trunc` or `math.RoundToEven`. gc
uses a CPU check for the same functions. The `x86-64-v2` copy uses the
POPCNT and ROUNDSD instructions. A function that uses `math.FMA` gets an
`x86-64-v3` copy, which uses the FMA instruction. The other copies compute
`math.FMA` in software, as gc does on a CPU without FMA. The result is the
same. Set `MARMOT_X86_LEVEL=1` when you run a program to use the baseline
copies on any CPU.

```go
//marmot:fastmath contract,reassoc
//marmot:target x86-64-v3
func dot(x, y []float32) float32 {
	var s float32
	for i := range x {
		s += x[i] * y[i]
	}
	return s
}
```

`//marmot:unroll N` on the line before a `for` statement asks LLVM to
unroll that loop N times (N from 1 to 64). The loop body then runs N
iterations per pass, with one loop test and one counter update for all of
them. `//marmot:unroll 1` stops LLVM from unrolling the loop. The directive
applies to the next loop only, not to the loops inside it. marmot reports a
directive that is not on the line before a `for` statement as an error.

```go
//marmot:unroll 4
for p := range kc {
	// one k step of a matrix kernel
}
```

Packages `vec` and `linalg` of this repository use these directives in their
kernels.

### Prefetch

`cpu.Prefetch(addr, rw, locality)` from package
`github.com/Gaurav-Gosain/marmot/cpu` asks the processor to load the cache
line at `addr` before the program uses it. On amd64 and arm64, marmot
compiles the call to one prefetch instruction. With gc, and on other
architectures, the call does nothing.

| Argument | Values |
| --- | --- |
| `addr` | A `uintptr`. The address can be past the end of a slice or invalid: a prefetch never faults. |
| `rw` | `cpu.Read` or `cpu.Write`. |
| `locality` | 3 loads the line into all cache levels, 2 into L2 and L3, 1 into L3 only, and 0 marks it for one use. |

`rw` and `locality` must be constants. marmot reports other values as an
error.

```go
base := uintptr(unsafe.Pointer(unsafe.SliceData(b)))
cpu.Prefetch(base+uintptr(i+64)*4, cpu.Read, 3)
```

### Pause

`cpu.Pause()` tells the processor that the goroutine is in a spin-wait
loop, such as a loop that polls an atomic flag. On amd64, marmot compiles
the call to one PAUSE instruction, and on arm64 to one YIELD instruction.
These are the instructions that gc's runtime uses in its own spin loops.
With gc, and on other architectures, the call does nothing. `cpu.Pause` does
not yield the goroutine to the scheduler.

```go
for flag.Load() == 0 {
	cpu.Pause()
}
```

### Byte dot products

`cpu.DotI8(a, b)` and `cpu.DotU8I8(a, b)` multiply 32 bytes of `a` by 32
bytes of `b` and sum the products into eight `int32` lanes. They are the
inner step of quantized matrix products. Lane `l` holds the sum of the
products of elements `2l`, `2l+1`, `16+2l` and `17+2l`.

| Function | Operands | Result |
| --- | --- | --- |
| `DotI8(a, b *[32]int8) [8]int32` | Signed by signed. | The exact sums. |
| `DotU8I8(a *[32]uint8, b *[32]int8) [8]int32` | Unsigned by signed. | Each sum of two adjacent products is limited to the `int16` range first. No sum is limited when each element of `a` is at most 127. |
| `DotI8Acc(acc *[8]float32, a, b *[32]int8, scale float32)` | Signed by signed. | Adds the lanes of `DotI8`, times `scale`, to `acc`. |
| `DotU8I8Acc(acc *[8]float32, a *[32]uint8, b *[32]int8, scale float32)` | Unsigned by signed. | Adds the lanes of `DotU8I8`, times `scale`, to `acc`. |

The Go bodies define the results, and gc compiles them as they are. marmot
expands each call to a few vector instructions. In a function compiled for
x86-64-v3 (see `//marmot:target`), `DotU8I8` becomes `pmaddubsw` and
`DotI8` becomes two `pmaddwd`. Use the `Acc` forms in loops: they keep
`acc` in one vector register.

```go
//marmot:fastmath contract
//marmot:target x86-64-v3
func dot(x, y []BlockQ8_0, scale []float32) float32 {
	var acc [8]float32
	for i := range x {
		cpu.DotI8Acc(&acc, &x[i].Qs, &y[i].Qs, scale[i])
	}
	return acc[0] + acc[1] + acc[2] + acc[3] + acc[4] + acc[5] + acc[6] + acc[7]
}
```

## cgo

Packages that `import "C"` build unchanged: cmd/cgo itself reads the preamble and maps the C
declarations (types, functions, variables, enums, `#define` constants, `C.CString` and the
other helpers, errno results), and `#cgo CFLAGS`, `CPPFLAGS`, `LDFLAGS` and `pkg-config`
lines are honored, with the same flag allowlist as `go build` (`CGO_CFLAGS_ALLOW` and friends
extend it). `CGO_CPPFLAGS`, `CGO_CFLAGS` and `CGO_LDFLAGS` in the environment come before the
flags of the package, as in the go command. The package's `.c`, `.s` and `.S` files are compiled with clang and cached, and
`//export` lets C call Go, also from threads that C created.

A call to C is a direct native call on the goroutine's own stack, with no argument copying
and no stack switch. While a C function runs, its goroutine gives up its processor, so a C
call that blocks does not hold up other goroutines. C functions that are known to return
quickly skip that step: functions that call no other function (found when the package is
compiled), functions of the C library such as `strlen`, `memcpy` and the `math.h` functions,
and functions marked with both `#cgo noescape` and `#cgo nocallback`
(marmot reads these two together as "short and does not block"; do not mark a function that
can sleep or wait). `marmot build -release` also compiles the C code to bitcode and
optimizes it together with the Go code, so small C functions inline into their Go callers.

Go pointers passed to C are checked as with gc (`GODEBUG=cgocheck=0` turns the check off):
Go memory passed to C may not hold Go pointers unless they are pinned with `runtime.Pinner`.
A failed check prints gc's message and, under it, which C call and argument it was, the type
and offset of the Go pointer, and the fix.

For C errors in the preamble or in a package's `.c` files, marmot reports the position from clang.
It includes a suggested fix when clang supplies one (M0030).
Type errors use the C names that appear in the source, such as `C.int` and `C.add`.
Suggestions include conversions such as `C.int(x)` or a pair of calls to `C.CString` and `C.free`.
See [Fixes](#fixes) for the conditions for automatic edits.

Programs without `import "C"` are built exactly as before, and the standard library is always
built without cgo (`net` and `os/user` behave as with `CGO_ENABLED=0`).

`marmot cgo show FILE.go` shows what cgo makes of a file: each C function it calls with its C
prototype and how the call is made, the C types and variables it uses as Go defines them, its
`//export` functions as C sees them, and the package's `#cgo` flags:

```
main.go (package example.com/app): 3 C functions, 1 C types, 0 C variables, 1 exports

C functions
  int add(int p0, int p1)   fast: calls nothing, no scheduler hand-off
  int nap(int p0)           bracketed: releases its P while C runs (it may block or call Go)
  int fail(void)            bracketed: releases its P while C runs (it may block or call Go); keeps errno (r, err := C.fail(...))
```

A fast call is a direct call (2 ns on Linux): the C function calls nothing, so it cannot block or
call back into Go. `-go` prints the file's Go code as marmot compiles it, with the declarations
of its C calls; `-c` prints its C wrappers; `-json` the report.

A cross build needs one setup step per target. `marmot sysroot add linux/arm64` (or
`linux/amd64`) fetches the target's C headers once: the glibc and kernel headers of Debian
stable, checked against Debian's package index, into marmot's cache (about 20 MB). Then it
builds marmot's C runtime for the target into `build/lib` with clang and make. After that
`marmot build -target linux/arm64 .` compiles the program and the C of its cgo packages for
the target with nothing else installed. `marmot sysroot list` shows the sysroots, `marmot
runtime list` shows the runtimes, and `marmot sysroot remove` deletes a sysroot. If the
runtime build fails, correct the problem and run `marmot runtime add linux/arm64`.
`MARMOT_SYSROOT` points at another sysroot instead (a copy of the target's `usr/include` and
`usr/lib`).

`-static` links a fully static Linux executable, with musl in place of glibc:

```sh
marmot sysroot add -libc musl linux/arm64     # builds musl 1.2.5 and the runtime with clang, once
marmot build -static -target linux/arm64 -o app .
```

The musl sysroot is musl compiled from its release source (checked against its SHA256) with
the kernel headers of the glibc sysroot, which is added first when missing. The command then
builds the runtime for musl (`marmot runtime add -libc musl linux/arm64` does only that step). The executable
needs no C library on the target machine, cgo packages included; their C is compiled against
musl. It links with `ld.lld` (`lld` from Homebrew on macOS). `-static` is for Linux targets
only.

## purego

Programs that call C through [purego](https://github.com/ebitengine/purego) (`Dlopen`,
`RegisterLibFunc`, `RegisterFunc`, `SyscallN`, `NewCallback`) build unchanged, without cgo
and without a C compiler, with purego v0.10.x and v0.11.x. marmot replaces purego's assembly
and runtime hooks: calls go through the runtime as cgo calls do, and C can call the Go
functions of `NewCallback`, also from its own threads. Argument and result handling is
purego's own code, so a call behaves as with gc.

`RegisterFunc` and `RegisterLibFunc` need the function pointer's type at compile time:
`purego.RegisterLibFunc(&puts, lib, "puts")` with `var puts func(string) int32`, or a field of
a struct of such functions. marmot has no `reflect.MakeFunc`, so it builds the function where
the call is. In generic code whose pointer has a type parameter's type (gopsutil's
`dlFunc[T]`), marmot builds the function for every function type used as a type argument of a
generic from a package that imports purego, and purego finds it by type. A pointer passed in an
interface panics with an explanation.
Other purego versions are a build error naming the supported ones.


## Go assembly

By default, marmot does not build `.s` files. A package with a pure Go fallback builds from it
(the `purego` and `noasm` build tags). A package without a fallback fails to link.

Set `MARMOT_GOASM=1` to build the assembly of module packages. This includes packages with a pure
Go fallback: marmot builds them from their assembly files instead.

```sh
MARMOT_GOASM=1 marmot build ./cmd/app
```

marmot runs the Go assembler on each `.s` file and links its machine code unchanged. A Go
function without a body calls its assembly through an adapter that passes the arguments on the
stack, as gc does.

marmot takes the assembly of a package only when each function in it:

- calls no Go code,
- refers only to symbols of its own assembly and to variables of its own package,
- has a stack frame of at most 3584 bytes, arguments included.

Otherwise the package builds as without the switch, and marmot prints the reason.

A package with a pure Go fallback also keeps its fallback when it imports a package of its own
module that keeps its fallback. marmot does not mix the two sides in one module.

Limits:

- Linux on x86-64 and arm64 only. On other targets the switch has no effect, and marmot prints a note.
- Standard library packages keep the versions marmot ships.
- Assembly that includes `go_asm.h` is not supported yet.

`MARMOT_GOASM=1` also sets `MARMOT_ESC_NOESCAPEARGS=1`. With it, a Go value passed to an assembly
function marked `//go:noescape` can stay on the stack, as with gc.

## Bindings from C headers

`marmot bind` reads a C header through clang and writes a Go file of bindings: plain cgo that
also builds with `go build`. The same header and config always give the same bytes, gofmt'd,
with the header's comments as doc comments.

```sh
marmot bind -o zlib/zlib.go zlib.h          # reads zlib/bind.toml if it exists
marmot bind -pkg-config libcurl -o curl/curl.go curl/curl.h
```

How C maps to Go:

| C | Go |
| --- | --- |
| `const char *` parameter | `string` (copied, freed after the call) |
| pointer and length (`const void *buf, size_t len`) | `[]byte` |
| an opaque struct, or a typedef of a pointer to one | a handle type (`*DB`) whose functions become methods |
| the handle's free function (`[close]`) | a `Close` method |
| `int` status result (`[status]`) | `error`, with the library's message (`Error.Code` keeps the number) |
| `T **out`, `int *out` (`[out]`), handle out parameters of status functions | extra results |
| `const char *` result | `string` (copied) |
| enum | typed constants with a `String` method |
| `#define` with a literal or constant expression | `const` |
| complete struct | an alias of the C struct |

What bind cannot decide is not guessed: a `char *` or `void *` result whose owner is unknown, a
pointer to a scalar that may be an out parameter or an array, callbacks, and variadic functions
are left out and listed in the report on standard error (`-report FILE` writes it to a file).
Settle them in `bind.toml`. bind reads the `bind.toml` next to the output file, or the file that
`-config FILE` names:

```toml
package = "sqlite3"
header = "sqlite3.h"
ldflags = ["-lsqlite3"]        # or pkg-config = "sqlite3"
prefixes = ["sqlite3_", "SQLITE_"]
include = ["sqlite3_open", "sqlite3_close", "sqlite3_prepare_v2", "sqlite3_step", "SQLITE_*"]

[types]                        # Go names of C types
sqlite3 = "DB"
sqlite3_stmt = "Stmt"

[close]                        # free functions: Close methods
sqlite3 = "sqlite3_close"
sqlite3_stmt = "sqlite3_finalize"

[status]                       # int results that report errors
functions = ["sqlite3_open", "sqlite3_close", "sqlite3_prepare_v2"]
ok = ["SQLITE_OK"]
message = "sqlite3_errstr"

[out]                          # out parameters become results
sqlite3_prepare_v2 = ["ppStmt", "pzTail"]

[owned]                        # pointer results the caller frees, and with what
sqlite3_expanded_sql = "sqlite3_free"
```

## Web pages

`marmot build -target web` builds a program for a web page. It writes three files to a directory
(`-o`, default `web`):

| File | Contents |
| --- | --- |
| `app.wasm` | The program, as 32-bit WebAssembly. |
| `app.mjs` | The JavaScript that loads `app.wasm`, starts `main` and holds the browser objects. |
| `index.html` | A page with one canvas that fills the window. It is written only when the directory has none. |

```sh
marmot build -target web -release ./web/examples/triangle
python3 -m http.server -d web      # or any static file server
```

The page must come from a server: browsers do not load WebAssembly from `file://` pages. A page
of your own runs the program with `run`:

```html
<canvas id="view"></canvas>
<script type="module">
  import { run } from "./app.mjs";
  run();
</script>
```

`run({output: (fd, line) => ...})` sends standard output and standard error to a function in
place of the console.

`main` runs as a goroutine, so it can wait for the browser. A program that draws each frame
calls `web.OnFrame` (package `github.com/Gaurav-Gosain/marmot/web`) and returns from `main`;
the function then runs once for each animation frame.

### Input

`web.Events()` returns the input events of the program's canvas since the last call, oldest
first. A frame function calls it once a frame:

```go
web.OnFrame(func(t float64) {
	for _, e := range web.Events() {
		switch e.Kind {
		case web.PointerDown:
			drop(e.X, e.Y)
		case web.KeyDown:
			if e.Key == " " {
				paused = !paused
			}
		}
	}
	draw()
})
```

| Field | Contents |
| --- | --- |
| `Kind` | `PointerDown`, `PointerMove`, `PointerUp`, `PointerCancel`, `Wheel`, `KeyDown` or `KeyUp`. |
| `X`, `Y` | The position in the canvas in device pixels, the units of `web.CanvasSize`. `0, 0` is the top left corner. |
| `Button` | The button that went down or up: `0` main (left, a finger, a pen), `1` middle, `2` secondary (right). `-1` for other kinds. |
| `Buttons` | The buttons that are down: `1` main, `2` secondary, `4` middle. |
| `PointerID`, `PointerType` | Which pointer: each finger has its own ID. The type is `mouse`, `touch` or `pen`. |
| `DX`, `DY` | The scroll of a `Wheel` event in pixels. `DY > 0` scrolls down. |
| `Key`, `Code` | The key as the browser names it (`"a"`, `"ArrowLeft"`, `" "`) and its place on the keyboard (`"KeyA"`, `"Space"`). |
| `Shift`, `Ctrl`, `Alt`, `Meta`, `Repeat` | The modifier keys, and a key that repeats while it is held. |

The first call of `web.Events` makes the canvas take input. A click gives it the keyboard, a drag
on a touch screen does not scroll the page, and the right button does not open a menu. A drag
that starts on the canvas goes on when the pointer leaves it. Pointer moves that the program has
not taken yet are merged, so a slow frame gets one move per pointer. A program that never calls
`web.Events` leaves the canvas as the page made it. In a build for another target, `web.Events`
returns nil.

### WebGPU

Package `web/wgpu` follows the API of `github.com/cogentcore/webgpu/wgpu`. A program written
for it builds for the web after one change of the import path. The differences:

| cogentcore/webgpu | web/wgpu |
| --- | --- |
| `SurfaceDescriptor` from a window | `SurfaceDescriptor{Selector: "canvas"}`: a CSS selector for the canvas |
| depth and stencil attachments | not yet available |

Calls that wait for the GPU (`RequestAdapter`, `RequestDevice`, `MapAsync`,
`OnSubmittedWorkDone`) block the goroutine and let the browser run.

### WebGL

Package `web/webgl` is WebGL 2. `webgl.GetContext("canvas")` returns the context of a canvas.
The methods follow `WebGL2RenderingContext` with a capital first letter:

| WebGL | Go |
| --- | --- |
| numbers | Go integer and float types |
| `DOMString` | `string` |
| `ArrayBufferView`, `BufferSource` | `[]byte` (read and written in place, not copied) |
| `Float32List`, `Int32List`, `Uint32List` | `[]float32`, `[]int32`, `[]uint32` |
| objects (`WebGLBuffer`, `WebGLUniformLocation`) | handle types (`webgl.Buffer`, `webgl.UniformLocation`) |
| an `any` result (`getShaderParameter`) | `float64`, with `true` as 1 |
| constants | `webgl.COLOR_BUFFER_BIT` and the other WebGL names |

A handle stays valid until its `Release` method runs. Call `Release` on handles that the
program gets often, such as a uniform location that it looks up each frame. Members with an image
source or a list of strings are not available.

The package is generated from WebGL's Web IDL by `internal/webidl`.
`go generate ./web/webgl` generates it again.

### js/wasm

`marmot build -target js/wasm`, or `marmot build` with `GOOS=js GOARCH=wasm` in the
environment, builds a program for the js/wasm target of gc. This target is experimental. Package
`syscall/js` is the package of gc, so a program written for `GOOS=js` builds without changes.
A page loads the program with `wasm_exec.js`, as with gc. `marmot env MARMOT_WASM_EXEC` prints
the path of the marmot copy. A build script that copies the file of gc changes only that path:

```sh
GOOS=js GOARCH=wasm marmot build -o main.wasm .
cp "$(marmot env MARMOT_WASM_EXEC)" .
```

`marmot run` and `marmot test` run a js/wasm program under Node.js. See
[Tests, benchmarks and profiles](#tests-benchmarks-and-profiles). Under Node.js the program can
use the file system, as with gc's `go_js_wasm_exec`: `os.Open`, `os.CreateTemp`, `t.TempDir` and
the output of Examples work. Paths are relative to the working directory. In a browser, file calls
return "not implemented", as with gc.

A large program can use all of its goroutine stack. It then stops with a stack overflow report.
For such a program, set `MARMOT_STACKSIZE=1M`.

On wasm, each goroutine has a 64 KiB stack. About 50,000 goroutines fit in the 4 GiB of memory.
A program that starts more goroutines stops with an out of memory error.
A local variable or buffer of more than 4 KiB goes to the heap, so that one frame does not fill
the stack. Native builds keep values of up to 64 KiB in the frame.
On wasm, one function keeps at most 7 KiB of these values in its frame. The rest go to the heap.
A smaller stack, such as `MARMOT_STACKSIZE=16k`, lets more goroutines start.
The deep calls of a dev build can then overflow it.

On wasip1/wasm, a goroutine that switches or that the collector scans saves its call chain
in a buffer of its own. The buffer grows with the depth of the calls, up to 4 MiB. The
engine's own call stack is smaller, about 1 MB in Node.js. So a goroutine that recurses that
deep stops with the engine's stack overflow message first, for example
`RangeError: Maximum call stack size exceeded` in Node.js. This was checked in Node.js only.

### Cloudflare Workers

`marmot build -target workers -o DIR .` writes `app.wasm`, `worker.mjs` and `wrangler.jsonc`
into DIR. Deploy DIR with `npx wrangler deploy`. Package
`github.com/Gaurav-Gosain/marmot/workers` has the API: `Serve` for net/http handlers, `OnSchedule` for cron triggers, `Env`, `KV`, `D1`, `Listen`
for WebSockets, and a database/sql driver in `workers/d1`.

Worker variables whose names start with `MARMOT_`, and `GOGC` and `GOMEMLIMIT`, go into the
program's environment before `main` runs. Set them under `vars` in `wrangler.jsonc`.

| Variable | Default | Effect |
|---|---|---|
| `MARMOT_STACKSIZE` | `256K` | Goroutine stack size. Set a larger value for a program that stops with a stack overflow. |
| `MARMOT_MAX_BODY` | `1M` | Largest request body that the Worker reads whole before the handler runs. A larger body, or a body with no `Content-Length`, streams into `r.Body`. |
| `GOGC`, `GOMEMLIMIT` | as in Go | Garbage collector settings, as in Go. |

The requests of one isolate share the Go program. A request can wait for another request, for example on a lock or a channel.
While such a request has no KV, D1 or fetch call of its own, the Worker checks it at most every 50 ms.
Each second of this wait uses about 1 ms of CPU time.

A request body of any size reaches the handler. The Worker does not send status 413.
To limit a body, wrap it in the handler: `r.Body = http.MaxBytesReader(w, r.Body, 10<<20)`.
Cloudflare refuses request bodies larger than 100 MB.

The method, the URL and the header values of a request point into one buffer of a few kilobytes.
A string from the request that you keep after the response keeps this buffer in memory.
To keep such a string for a long time, copy it with `strings.Clone`.

A response that the handler writes and ends without a wait goes out whole, with a `Content-Length` header.
A response streams to the client when the handler calls `Flush`, sets `Transfer-Encoding`, or waits before its end.
A wait is, for example, a sleep, a KV call or a read of a streamed body.

A timer that a handler starts, such as `time.AfterFunc`, runs on time if it is due less than 25 seconds after the response.
A timer that is due later runs at the next request.
In the Durable Object of `workers.Listen`, a timer runs on time whenever it is due: the object's alarm starts it.
For periodic work in a Worker, use `OnSchedule`.

When a client goes away, the request's context in Go ends. This needs the compatibility flag `enable_request_signal`.
`marmot build` writes it into a new `wrangler.jsonc`. For an older project, add `"compatibility_flags": ["enable_request_signal"]` to `wrangler.jsonc`.
Without the flag, the handler of a client that went away runs until it ends.
`wrangler dev` and a local `workerd` do not pass a client's disconnect on to the Worker. Test this behavior on workers.dev.

To run Go on a schedule, add cron triggers to `wrangler.jsonc`: `"triggers": { "crons": ["*/5 * * * *"] }`.
Then call `workers.OnSchedule` once in `main`. Its function gets each run, with the cron and the scheduled time.
KV, D1, fetch and timers work as in a request. The context ends when the run ends.
An error or a panic in the function makes the run fail. A second call to `OnSchedule` panics.
To test a trigger locally, run `npx wrangler dev --test-scheduled` and open `/__scheduled?cron=*+*+*+*+*`.

After a fatal error, the isolate does not run Go again. Each later request gets status 500 with
the error. Each WebSocket closes with code 1011.

D1 has no interactive transactions. Use `Batch` to run statements as one atomic unit.
`BeginTx` returns an error. An integer beyond 2^53 does not go to D1 or come back from it as
an integer.

A query reads all its rows into one buffer. A scan into `*int64`, `*int`, `*bool`, `*float64` or
`*string` allocates no memory. A string that you scan points into that buffer. The buffer stays
in memory while you keep the string. To keep a few strings of a large result, copy them with
`strings.Clone`.

## Cached code generation

`marmot generate ./...` runs `//go:generate` directives like `go generate`, and remembers what
each one wrote, keyed by the directive, its environment, the generator binary and the
package's other files. When none of those changed, the outputs are restored instead of running
the generator. `-n` lists directives and whether they are cached; `-force` runs everything.
`marmot watch -generate` runs it before every build.

## Watch mode

`marmot watch` builds the current package now and again after every change. `marmot watch run
./cmd/server -port 8080` stops the program and starts the new build after each change;
`marmot watch test ./...` runs the tests again. The screen is cleared before each round on a
terminal (`-clear=false` keeps the scrollback); `-interval` sets how often files are checked.
Rebuilds go through the build cache, so only what changed is compiled again.

## The REPL

`marmot repl` reads Go one entry at a time. An expression prints its value, a statement runs, a
`func` or `type` declaration is kept for later entries. Packages of the standard library are
imported when you use them (`strings.ToUpper("a")` just works); `import "example.com/x"` adds
others. Tab or the right arrow accepts the completion shown in grey; history is kept in
`~/.marmot_history`. Commands: `:type EXPR`, `:doc NAME`, `:time`, `:imports`, `:reset`,
`:quit`.

Each entry is compiled and run as a whole program with the entries before it, and only the new
output is shown. Earlier statements run again each time, so their side effects repeat. An entry
that does not compile or panics is not kept. `marmot repl -time` prints how long each entry
takes to build and run.

## Playground

`marmot play` serves a page on this machine with an editor for a Go program: the sample, or the
`main.go` of the directory that you name. Run shows the output and the exit status of the
program. The page also shows the program at each stage of the compiler: x/tools SSA, MLIR, LLVM
IR and machine code, for dev, `-O 2` and `-release` builds. Programs run unconfined with a time
limit, so keep the server on the loopback.

| Flag | Meaning |
| --- | --- |
| `-addr host:port` | Address to serve on. The default is `127.0.0.1:7375`. |
| `-open` | Open the page in the browser. |
| `-service` | Serve only the compile API (`POST /compile`, `GET /healthz`). There is no page, and programs never run. |
| `-allow-origin origin` | With `-service`: the `Access-Control-Allow-Origin` of `/compile`. |
| `-json` | Do not serve. Compile one program once and print the JSON reply of the compile API. |
| `-mode dev`, `-mode O2`, `-mode release` | With `-json`: the build mode. The default is `O2`. |
| `-stages a,b` | With `-json`: the stages to show. The default is all stages. |
| `-target web` | With `-json`: build a program for a web page, as `marmot build -target web` does. |

## Checks

`marmot check` runs the checks a project usually runs one by one in CI, in one process over one
package graph. With no packages it checks every module of the `go.work`, or the current module.

| Check | Reports | Fails the run |
| --- | --- | --- |
| `fmt` | files gofmt or goimports would change | yes |
| `mgo` | errors of `.mgo` files that `marmot gen` reports, and checked-in `NAME.mgo.go` files that `marmot gen` would write differently. Only modules with `.mgo` files have this check | yes |
| `vet` | the analyzers of the installed `go vet` | yes |
| `lint` | the golangci-lint standard set (staticcheck, errcheck, govet, ineffassign, unused) and the gosec file permission rules; reads a v2 `.golangci.yml` | yes |
| `gopls` | what `gopls check` reports | yes |
| `vuln` | vulnerabilities the code calls, as govulncheck finds them | yes |
| `tidy` | a `go.mod` or `go.sum` that `go mod tidy` would change | yes |
| `cross` | type errors on other targets: `-targets`, `scripts/platforms.txt` or `platforms.txt`, else linux, darwin and windows on amd64 and arm64 | yes |
| `modernize` | what the `go fix` modernizers would change | no |
| `exhaustive` | switches that miss values of an enum or types of a sealed interface (a switch with a `default` is left alone); runs only when `-only` names it or `.golangci.yml` enables `exhaustive` | no |
| `nil` | dereferences of pointers and writes to maps that can be nil | no |
| `deadcode` | functions no program or test reaches | no |

`-only` picks checks; `-changed [REF]` checks only the packages whose files changed since REF
(by default `origin/main`, else `main`):

    marmot check -changed -only vet,lint

`-watch` runs the checks again after every save and prints only the findings that are new and
those that went away. `-staged` checks what git has staged rather than the working tree, for a
pre-commit hook (`marmot check -staged` in `.git/hooks/pre-commit`); nothing in the repository
changes. `-details` shows each finding with its source and its suggested fix. `-offline` uses no
network, so the vulnerability check does not run.

Results are cached per package, keyed by its files and what its dependencies export, so an
unchanged tree answers at once and an edit reanalyzes only what it affects (`-nocache` turns this
off). On a workspace of 10 modules and 204 packages, the full set takes 46 s from an empty cache
(251 s for the same tools run one by one), 0.7 s when nothing changed and about 1 s after an
edit, and stays under 2 GB of memory.

In JSON mode each finding is a `diagnostic` object with `check` and `analyzer` fields (codes
M0100 to M0110), then one `{"kind":"check","check":"lint","status":"failed","findings":3,...}`
object per check, then the `result` line. The analyzers live in `marmot-check`, installed next
to `marmot` (`make check-tool`).

### Fixes

`marmot fix` first applies automatic fixes for build errors.
When the build succeeds, it applies fixes from the `fmt` and `modernize` checks.
Each phase stops when no further edits apply or after 20 rounds.

**Build fixes.** The command rebuilds after each round and reports any remaining errors.
It keeps the edits even if the next build fails.
If two suggestions overlap, it tries the first one and checks the file again in the next round.
It skips a fix if the build did not record the source bytes.
A line directive in any input can redirect a diagnostic to another file.
The command skips fixes from text diagnostics in both the original and the referenced directories.

**Check fixes.** The command checks types before editing source files and after each round.
With `-test`, it also runs the tests of the changed packages.
If verification fails, the command restores the originals and retries one directory at a time.
An upgrade checks all module files before writing any of them.
The command restores the module files if the initial type check fails.

To preview one round of check fixes, run this command.

    marmot fix -diff -only modernize

The command has no preview for build fixes.
Use `-code` separately from `-diff`, `-test`, `-only` and `-upgrade`.

| Flag | Effect |
| --- | --- |
| `-code M0004,M0005` | Apply only fixes for these build errors. |
| `-all` | Include suggestions that can be incorrect, such as typo corrections. Review the changes. |
| `-only fmt,modernize` | Run only the specified checks and apply their fixes. |
| `-diff` | Print patches for check fixes. Leave source and module files unchanged. |
| `-test` | Apply only check fixes that pass the package tests. |
| `-upgrade go1.N` | Raise older Go versions in the main modules before applying check fixes. |

**File safety.** The command edits only files in the main module or workspace modules.
It skips generated files, files without write permission bits and files in GOROOT, vendor directories or the module cache.
It skips files with several hard links and files whose link count it cannot check.
For a symbolic link, it checks both paths and edits the target.
If a module file fails these checks, the upgrade stops before any module changes.

The command checks the source digest and compares the bytes again before writing.
An invalid range or overlapping edits within a fix stop the batch.
Avoid saving files while the command runs. A concurrent save after the final comparison can still be lost.

The command usually renames a temporary file in the same directory.
When a rename cannot preserve metadata, it saves a backup and writes in place.
It keeps backups during verification. If restoration fails, the error names the original file and the backup.
Compare the two files before you recover the original text from the backup.

## Verify

`marmot verify [packages]` looks at every operation of the named packages (default: the
workspace) that can panic at run time: index and slice bounds, nil dereferences and writes to nil
maps, division by zero, negative shifts and sizes, failed type assertions, and the others. Each one
is proved safe, or reported with code `M0120`. `marmot check -verify` runs the same check with the
others. Results are cached per package.

Two kinds of finding:

- **manifest**: the operation panics for an input that the code's own guards let through (the code
  tests `len(b) < 2` and then reads `b[2]`), or on every input that reaches it, or a call gives a
  function of the same package arguments that make it panic. The message names the condition
  (`when len(b) == 2`) and the guard is shown in the snippet.
- **latent**: the operation panics for some inputs of its function, a precondition its callers must
  meet (`func At(s []int, i int) int { return s[i] }`). Shown with `-latent`; in JSON mode, for the
  files with uncommitted changes.

Findings are notes for now. Each carries a `verify` object in JSON: the obligation, the panic
kind, the class, the condition, the status (`counterexample`, `latent`), the input that panics
when confirmed, and the assumptions the result depends on (always `no-races`).

`-confirm=sandbox` runs the package's functions with generated inputs to confirm findings: under
gc, three times, and under marmot (a difference between the two is reported as a likely marmot
bug). The runs are sandboxed (no network, no writes outside a temporary directory, no new
processes: `sandbox-exec` on macOS, `bwrap` on Linux; without one nothing runs), and functions
whose calls reach files, processes or the network are skipped unless `-confirm=effects`.
`-search` also searches every function for inputs that make it panic. `-tests` writes a
regression test per confirmed panic reachable through the API to `zz_marmot_verify_test.go` in its
package. With `MARMOT_VERIFY_SMT=on` and `z3` on `PATH`, a solver also tries what the first engine
leaves open.

`-write-policy` writes `.marmot/verify.json`, the policy. The policy records, for each function,
the operations proved, the operations left open, and the assumptions. Commit the policy and have a
person review it. When the policy exists, each run compares against it. A function that proves
fewer operations, leaves more open, or gains an assumption is an error (exit 1). Add an assumption
to `allowAssumptions` to allow it in every function. `-write-policy` on some packages replaces the
baseline of those packages only. A new function has no baseline. The policy knows a function by
its full name, so a renamed function also has no baseline until you write the policy again.

### Optimization checkers

A `-release` build checks some optimization decisions again while it compiles: values kept in
the stack frame, pointer-free variables, and copies of big values. Each checker has its own rules
and shares no code with the optimization. `MARMOT_PASSCHECK` selects the checkers: `escape`,
`noptr`, `bigval`, `all`, or `0` for none.

When a checker rejects a decision in a function, marmot compiles that function again without
this kind of optimization. The build then prints a warning that names the function and the
decision:

```text
marmot: warning: the escape checker rejects a stack decision: ... in example.com/app.parse (parse.go:41). marmot compiles example.com/app.parse without this optimization. This is a compiler bug. Report it at https://github.com/Gaurav-Gosain/marmot/issues.
```

A build prints at most 10 of these warnings, then the number of other functions. The program is
correct, but the function can be slower. Each build prints the warning again until the bug is
fixed. Some decisions cross functions, for example a capture by value. A reject of such a decision
stops the build with an internal error. Set `MARMOT_PASSCHECK_STRICT=1` to stop the build on
every reject.

### Exploring schedules

`marmot test -explore` runs the tests that use `testing/synctest` under many schedules: one
goroutine of a bubble runs at a time, and at every channel operation, select, `go` statement and
`sync` lock or unlock a seeded strategy picks which runs next. `-explore=random:N` (the default is
`random:1000`) or `-explore=pct:N` (probabilistic priorities, better at bugs that need a few
specific preemptions). It stops at the first failing schedule (a failed test, a panic, or a
deadlock of the bubble) and prints how to run it again: `marmot test -run TestX -schedule=random:17`.
In JSON the failing test line carries `"schedule"`.

## Package documentation

`marmot doc` writes a static site for the packages that you name. Each package gets an HTML page, a markdown page (`pkg.md`) and an entry in `llms.txt` and `index.json`. Each symbol shows its source and the packages of the site that use it.

```
marmot doc -o site ./...
marmot doc -o site ./... std
marmot doc -serve localhost:6060 ./...
```

The second command adds the standard library to the site. With `-serve`, marmot serves the site and writes it again when a file changes.

| Flag | Meaning |
| --- | --- |
| `-o dir` | Output directory. The default is `doc`. |
| `-title text` | Site title. The default is the module path. |
| `-examples` | Compile each example that is a complete program to WebAssembly. Its page then has a Run button. |
| `-examples=patterns` | Compile the examples of the matching packages only, for example `-examples=./...`. Use this for a site that includes `std`. |
| `-j n` | Number of examples that compile at the same time. The default is 4. |
| `-tags a,b` | Build tags. |
| `-play URL` | Link each example that is a complete program to the playground at this URL, for example `/play`. |
| `-play-pkgs patterns` | Packages outside the standard library that the playground can import, as comma-separated patterns. |
| `-v` | Print the packages that have errors. |

Example files in `.mgo` show the `.mgo` source first, with the Go that it lowers to next to it.

### Publish a module site

1. Write the site: `marmot doc -examples -o site ./...`.
2. Copy the `site` directory to a static host, for example GitHub Pages, Cloudflare Pages or an S3 bucket.

All links are relative. The site works at any base path, for example `https://example.com/pkg/`. The pages also open from the disk without a server. The Run button needs HTTP, because the browser loads the example modules with `fetch`.

Each module gets its own `llms.txt` at `MODULE/llms.txt`. Point coding agents to it, or to `index.json` for the whole site.

## Coding agents

`marmot mcp` is a Model Context Protocol server on stdin and stdout. Its tools `build`, `run`,
`test`, `check`, `fix` and `explain` take a directory and return the JSON output described
below. To register it with Claude Code: `claude mcp add marmot -- marmot mcp`. `-timeout`
limits one tool call (default 5m).

## Error messages

Every error has a stable code (`M0002`) that `marmot explain` describes. There are three output
modes:

| Mode | When | What it looks like |
| --- | --- | --- |
| human | stderr is a terminal | `error[CODE]: message`, then `--> file:line:col`, the source with carets under the exact span and a label saying what is wrong there, labels on related spans, `= note:` and `= help:` lines, and fixes as `help:` with a diff. At most 10 errors, sorted by file and line, then a summary. |
| plain | stderr is not a terminal | `file:line:col: message` lines, as the go tool prints them. Tools and tests parse this form; it does not change. |
| json | `--json`, `MARMOT_OUTPUT=json`, or a coding agent environment | JSON Lines on stderr, described below. |

A human mode error that involves several places:

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="img/shot-error-interface-dark.png">
  <img alt="marmot build: error M0014, Square does not implement Shape, with labels on the interface and on the method with a pointer receiver, a note, and the fix that adds & as a diff" src="img/shot-error-interface-light.png" width="720">
</picture>

A failed link is error M0018 for every linker (ld.lld, wasm-ld, GNU ld, ld64). The message names
the missing or duplicate symbols, and lld's references point at the Go source lines. A missing C
function that marmot calls itself, for example `floorf`, is a marmot bug: the error has a report
bundle. For another C function, the help names the `#cgo LDFLAGS` or `#cgo pkg-config` line to add.

`MARMOT_OUTPUT=human`, `plain` or `json` overrides the choice. `--color=auto|always|never` sets
color in human mode; `auto` respects `NO_COLOR` and `TERM=dumb`.

JSON is the default when one of these variables is set (to anything but `0`) and `MARMOT_OUTPUT`
is not: `CLAUDECODE`, `AI_AGENT`, `CODEX_SANDBOX`, `GEMINI_CLI`, `CURSOR_AGENT`, `OPENCODE`,
`GOOSE_TERMINAL`.

### JSON schema, version 1

Each line is one object with `"schema": 1` and a `kind`. A command writes zero or more
`diagnostic` lines and ends with one `result` line.

```json
{"schema":1,"kind":"diagnostic","severity":"error","code":"M0002","message":"undefined: fmt.Printn",
 "span":{"file":"/src/app/main.go","line":15,"col":6,"endLine":15,"endCol":12},
 "help":["a func with a similar name exists: fmt.Println"],
 "fixes":[{"title":"use fmt.Println","edits":[{"file":"/src/app/main.go",
   "span":{"file":"/src/app/main.go","line":15,"col":6,"endLine":15,"endCol":12},"newText":"Println"}]}],
 "context":{"function":"func main()","lines":[{"line":15,"text":"\tfmt.Printn(\"x\")"}]},
 "explain":"marmot explain M0002"}
{"schema":1,"kind":"result","command":"build","ok":false,"errors":1,"warnings":0,"durationMs":310,"exitCode":1}
```

`diagnostic` fields:

| Field | Meaning |
| --- | --- |
| `severity` | `error`, `warning` or `note`. |
| `label` | What is wrong at the primary span, readable on its own. |
| `code` | Stable code, `M0000` when there is no more specific one. |
| `message` | The message, as in plain mode. |
| `span` | Primary location. Lines and columns are 1-based, columns count bytes, `endCol` is exclusive. Absent location: `file` is empty. |
| `labels` | Secondary spans, each `{span, text}`. |
| `notes`, `help` | Lists of strings. |
| `fixes` | Suggested fixes, each `{title, applicability, edits}`; an edit is `{file, span, newText}` and replaces the span (an empty span inserts). `applicability` is `machine-applicable` (safe to apply unseen), `maybe-incorrect` (likely, check it) or `has-placeholders` (never apply as is). Treat the edits of a fix as a group. |
| `related` | Other locations, each `{span, message}`, for example the declaration of a called function. |
| `context` | What you would open the file for: `function` (enclosing signature), `lines` (source around the span, `{line, text}`), `types` (one line definitions of the types the message names). |
| `bundle` | Internal compiler errors only: a directory with the inputs for a bug report. |
| `rendered` | The human form without color, exactly what a person would see. |
| `fullMessage` | Present when `message` was shortened (long type names elided). |
| `explain` | The command that describes the code. |

New fields may be added within schema 1; parsers must ignore fields they do not know.

Other commands use the same envelope (`schema`, `kind`) with their own kinds:

| Command | Kinds |
| --- | --- |
| `marmot test -json` | `test` per test, `diagnostic` per failure, `result` |
| `marmot fix -json` | `fix` for applied edits, `rolledBack` for restored check fixes, `diff` for patches, `diagnostic` and `result` |
| `marmot fmt -json` | `format` per changed file (`file`, `written`), `result` |
| `marmot generate -json` | `generate` per directive (`command`, `cached`, `outputs`), `result` |
| `marmot watch -json` | `watch` events (`build`, `done`) around each round's own output |
| `marmot size -json` | one `size` object: `sections`, `packages`, `functions`; `-why` gives `why` with `chain` |
| `marmot bench -json` | `bench` per benchmark and unit, with the summaries, `delta` and `p` |
| `marmot prof -json` | one `profile` object: `functions`, `lines`, and `tree` with `-tree` |
| `marmot doctor -json` | `doctor` per check (`check`, `status`, `detail`, `fix`), `result` |

`result` fields: `command`, `ok`, `errors`, `warnings`, `output` (the file written, on success),
`durationMs`, `exitCode`.

If `marmot fix` rejects a stale, invalid or overlapping edit, the result includes `fixError`.
Its `file` field names the affected file.
Its `reason` field is `stale`, `overlap` or `invalid`.

In JSON mode, marmot lists all distinct errors in a stable order.
The `file` and `line` fields of a `fix` record refer to the edited source, even with line directives.
`marmot explain --json CODE` writes `{code, title, text,
wrong, right, fix}` to stdout: the description, code with the mistake, the same code fixed, and
the usual fix.

`marmot test --json` writes one `{"kind":"test", "package", "name", "status", "durationMs",
"file", "line", "message", "output", "schedule"}` line per test and subtest, a `diagnostic`
(code `M0022`) per failure with its source context, and the result. `schedule` is set on a test
that failed under an explored schedule (`marmot test -explore`); `-schedule=` with that value
runs it again.

### Runtime errors

A program built by marmot reports a panic or fatal error in the same three modes, chosen when
it happens: `MARMOT_OUTPUT=json` writes one object, `{"schema":1, "kind":"panic", "code":"M0020",
"message", "valueType", "chain", "goroutine", "frames":[{"func", "file", "line", "col",
"inlined", "user"}], "goroutines":{"total", "running", "runnable", "waiting"}, "exitCode":2}`
(`kind` `fatal` and code `M0021` for fatal errors). On a terminal the report lists the program's
frames with their source lines and folds library frames. Otherwise the trace is the plain Go
form. `marmot run` in json mode passes `MARMOT_OUTPUT=json` to the program.

## Contributor notes

`scripts/precommit.sh` checks what is staged for the next commit (`marmot check -staged` on
`cmd` and `internal`, with the repository's `.golangci.yml`): fmt, vet, lint, gopls, tidy and
cross fail it, modernize and nil only report. Run it by hand, or opt in to it as a git hook:

    ln -s ../../scripts/precommit.sh .git/hooks/pre-commit

The first run fills the caches (about 15 s); later commits take about a second. `git commit
--no-verify` skips the hook; `PRECOMMIT_ONLY` and `PRECOMMIT_PACKAGES` narrow what it checks.

### linux/arm64 programs on an Apple silicon Mac

The runtime has code for each target: signal handling, preemption and the stack
switch. To run linux/arm64 programs without arm64 Linux hardware, use a Linux virtual
machine on an Apple silicon Mac. With OrbStack, four commands build and run one:

    orb create debian marmot-arm64
    marmot sysroot add linux/arm64
    marmot build -target linux/arm64 -o prog.arm64 .
    orb run -m marmot-arm64 ./prog.arm64

The machine sees the Mac's home directory at the same path, so the program runs from the
directory where you built it. The sysroot is the glibc of Debian stable, so use a glibc
distribution such as Debian. For a static program that runs on any distribution, use
`marmot sysroot add -libc musl linux/arm64` and `marmot build -static`. Put environment
variables on the `orb run` line, for example
`orb run -m marmot-arm64 env MARMOT_ASYNCPREEMPT=1 GOMAXPROCS=1 ./prog.arm64`.
