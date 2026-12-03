# mgo.nvim

Neovim support for .mgo files, the Go superset of marmot:

- The filetype mgo for *.mgo files.
- Tree-sitter highlights, folds and indents from editors/tree-sitter-mgo.
- The language server `marmot lsp`, with MARMOT_MGO=1. It gives
  diagnostics, hover and go to definition through gopls.

Neovim 0.11 or later is necessary.
gopls must be on PATH.

## Install with lazy.nvim

```lua
{
  dir = "~/path/to/marmot/editors/nvim",
  ft = "mgo",
  opts = {
    -- The marmot binary that serves the language server.
    cmd = { "marmot", "lsp" },
  },
  config = function(_, opts) require("mgo").setup(opts) end,
}
```

## Install the parser

The highlights need the mgo parser and the go parser.
Do one of these steps:

- Run `:MgoInstallParser`. It builds the parser with the tree-sitter CLI.
- With nvim-treesitter (main branch), run `:TSInstall go mgo`.

## Options

| Option | Default | Meaning |
| --- | --- | --- |
| `cmd` | `{ "marmot", "lsp" }` | The command of the language server |
| `env` | `{}` | More environment for the language server |
| `lsp` | `true` | Set to false to not start the language server |
| `highlight` | `true` | Set to false to not start tree-sitter |

## Test

```sh
MARMOT_BIN=build/bin/marmot nvim --clean --headless -l editors/nvim/test/headless.lua
```
