# tree-sitter-mgo

A tree-sitter grammar for .mgo files, the Go superset of marmot.
The grammar extends [tree-sitter-go](https://github.com/tree-sitter/tree-sitter-go).
It adds these nodes:

| Node | Source |
| --- | --- |
| `try_expression` | `data := os.ReadFile(p)?` |
| `enum_declaration`, `enum_variant` | `enum Shape { Circle{R float64}, Point }` |
| `match_statement`, `match_case` | `match s { case Circle{R: r}: ... }` |
| `c_import_path`, `c_header`, `c_options` | `import z "c:zlib.h?pkg-config=zlib"` |
| `kernel_declaration` | `kernel func saxpy(t gpu.Thread, a float32, x, y []float32) { ... }` |
| `shared_var_declaration` | `shared var tile [256]float32` |
| `go_for_statement` | `go for i := range len(y) { ... }` |

All other nodes are the nodes of tree-sitter-go.
A `kernel_declaration` holds a `function_declaration`, a `shared_var_declaration` holds a `var_declaration`, and a `go_for_statement` holds a `for_statement`.
`enum`, `match`, `kernel` and `shared` stay valid Go names, as in the compiler.

The queries in queries/ inherit the Go queries of nvim-treesitter.
They are links to the queries of the Neovim plugin in ../nvim.

## Generate and test

The generated parser in src/ is checked in.
Generate it again after you change grammar.js:

```sh
npm install --ignore-scripts
tree-sitter generate
tree-sitter test
```

The tests in test/corpus/go are the corpus of tree-sitter-go.
The mgo grammar must parse each Go test the same way.
