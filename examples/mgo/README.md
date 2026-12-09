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
| saxpy | `go for` runs the iterations of a loop in parallel |
| mandelbrot | `go for` over the pixels of an image |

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

The directory vec/plain holds the vec example in plain Go, as marmot gen
lowers it. Both print the same out.golden:

```sh
go run ./examples/mgo/vec/plain
```

marmot gen writes main.mgo.go next to main.mgo. The outputs of these
examples are not checked in.
