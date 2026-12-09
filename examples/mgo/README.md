# .mgo examples

Each directory holds one program in .mgo, the Go superset of marmot.
The file out.golden holds what the program prints.

| Example | Feature |
| --- | --- |
| try | `call?` returns the error of a call |
| shapes | `enum` with and without payloads, `match` |
| option | an `enum` with type parameters |
| calc | a calculator: `enum`, `match` and `?` together |
| cimport | `import NAME "c:HEADER"` imports a C header |
| vec | vector and matrix math: element-wise operators, swizzles, the matrix product |
| gofor | `go for`, with the plain Go it lowers to in plain/main.go |
| kernel | a `kernel func` with `shared var`, with the plain Go it lowers to in plain/main.go |
| saxpy | `go for` runs the iterations of a loop in parallel |
| mandelbrot | `go for` over the pixels of an image |
| gpusaxpy | a `kernel func` runs on the GPU with `gpu.Launch` |
| gpureduce | `shared var` and `t.Barrier()`: a block reduction |
| gpumatmul | a 16x16 tiled matrix product in shared memory |

Build and run an example with marmot:

```sh
MARMOT_MGO=1 marmot run ./examples/mgo/shapes
```

A file with a C header import builds from its output on disk, because
cgo reads files from disk. Run marmot gen before marmot run:

```sh
marmot gen ./examples/mgo/cimport
MARMOT_MGO=1 marmot run ./examples/mgo/cimport
```

Build an example with the go command:

```sh
marmot gen ./examples/mgo/shapes
go run ./examples/mgo/shapes
```

The directories vec/plain, gofor/plain and kernel/plain hold those
examples in plain Go, as marmot gen lowers them. Each prints the same
out.golden as its main.mgo:

```sh
go run ./examples/mgo/vec/plain
```

The GPU examples run as WGSL compute shaders in a browser with WebGPU.
Elsewhere they run on the CPU. Build one for the browser:

```sh
MARMOT_MGO=1 marmot build -target web -o out ./examples/mgo/gpumatmul
```

marmot gen writes main.mgo.go next to main.mgo. The outputs of these
examples are not checked in.
