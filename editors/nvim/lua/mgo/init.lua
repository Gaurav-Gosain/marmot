-- mgo.nvim: editor support for .mgo files, the Go superset of marmot.
--
-- setup() does three things:
--   1. Tree-sitter: it uses the mgo parser for highlights, folds and
--      indents. The parser comes from parser/mgo.so on the runtimepath.
--      :MgoInstallParser builds it from editors/tree-sitter-mgo with the
--      tree-sitter CLI. With nvim-treesitter (main branch), :TSInstall mgo
--      builds it too. The queries in queries/mgo inherit the Go queries,
--      so the go parser and its queries must be installed.
--   2. LSP: it starts marmot lsp (a proxy over gopls) for mgo buffers,
--      with MARMOT_MGO=1, through vim.lsp.config and vim.lsp.enable.
--   3. Buffer defaults: Go comments and tabs.
local M = {}

-- The directory of this plugin (editors/nvim) and of the grammar next to it.
local plugin_dir = vim.fs.dirname(vim.fs.dirname(vim.fs.dirname(debug.getinfo(1, "S").source:sub(2))))
local grammar_dir = vim.fs.normalize(plugin_dir .. "/../tree-sitter-mgo")

M.grammar_dir = grammar_dir

local function parser_ok()
  return pcall(vim.treesitter.language.add, "mgo")
end

--- Builds parser/mgo.so in the data directory with the tree-sitter CLI.
function M.install_parser()
  if vim.fn.executable("tree-sitter") == 0 then
    vim.notify("mgo: tree-sitter CLI not found. Install it, or run :TSInstall mgo.", vim.log.levels.ERROR)
    return
  end
  local out_dir = vim.fn.stdpath("data") .. "/site/parser"
  vim.fn.mkdir(out_dir, "p")
  local out = out_dir .. "/mgo.so"
  vim.notify("mgo: building " .. out)
  vim.system({ "tree-sitter", "build", "-o", out, grammar_dir }, { text = true }, function(res)
    vim.schedule(function()
      if res.code ~= 0 then
        vim.notify("mgo: tree-sitter build failed:\n" .. (res.stderr or ""), vim.log.levels.ERROR)
        return
      end
      vim.notify("mgo: parser installed. Reopen the .mgo buffers.")
    end)
  end)
end

-- nvim-treesitter (main branch) reads its parser table on the TSUpdate
-- event. The entry builds the parser from the grammar directory.
local function register_nvim_treesitter()
  vim.api.nvim_create_autocmd("User", {
    pattern = "TSUpdate",
    callback = function()
      local ok, parsers = pcall(require, "nvim-treesitter.parsers")
      if ok and type(parsers) == "table" then
        parsers.mgo = {
          install_info = { path = grammar_dir },
          requires = { "go" },
          tier = 3,
        }
      end
    end,
  })
end

--- @param opts table|nil
---   cmd       command of the language server (default { "marmot", "lsp" })
---   env       extra environment of the language server
---   lsp       false to not start the language server
---   highlight false to not start tree-sitter in mgo buffers
function M.setup(opts)
  opts = opts or {}
  register_nvim_treesitter()
  vim.api.nvim_create_user_command("MgoInstallParser", M.install_parser, {
    desc = "Build the tree-sitter parser for .mgo files",
  })

  if opts.lsp ~= false then
    vim.lsp.config("marmot_mgo", {
      cmd = opts.cmd or { "marmot", "lsp" },
      cmd_env = vim.tbl_extend("force", { MARMOT_MGO = "1" }, opts.env or {}),
      filetypes = { "mgo" },
      root_markers = { "go.work", "go.mod", ".git" },
    })
    vim.lsp.enable("marmot_mgo")
  end

  local warned = false
  local function attach(buf)
    vim.bo[buf].commentstring = "// %s"
    vim.bo[buf].expandtab = false
    vim.bo[buf].tabstop = 4
    vim.bo[buf].shiftwidth = 4
    if opts.highlight == false then
      return
    end
    if parser_ok() then
      pcall(vim.treesitter.start, buf, "mgo")
      vim.wo.foldmethod = "expr"
      vim.wo.foldexpr = "v:lua.vim.treesitter.foldexpr()"
      local has_ts, ts = pcall(require, "nvim-treesitter")
      if has_ts and type(ts.indentexpr) == "function" then
        vim.bo[buf].indentexpr = "v:lua.require'nvim-treesitter'.indentexpr()"
      end
    else
      -- Go syntax is close enough until the parser is built.
      vim.bo[buf].syntax = "go"
      if not warned then
        warned = true
        vim.notify("mgo: no tree-sitter parser for mgo. Run :MgoInstallParser.", vim.log.levels.WARN)
      end
    end
  end

  vim.api.nvim_create_autocmd("FileType", {
    pattern = "mgo",
    callback = function(ev) attach(ev.buf) end,
  })
  for _, buf in ipairs(vim.api.nvim_list_bufs()) do
    if vim.api.nvim_buf_is_loaded(buf) and vim.bo[buf].filetype == "mgo" then
      attach(buf)
    end
  end
end

return M
