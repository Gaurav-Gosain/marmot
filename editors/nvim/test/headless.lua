-- Headless test of the mgo plugin: tree-sitter highlights and marmot lsp.
--
-- Run it from the repository root:
--
--   MARMOT_BIN=build/bin/marmot nvim --clean --headless -l editors/nvim/test/headless.lua
--
-- It needs the mgo parser (parser/mgo.so on the runtimepath, or in
-- MGO_PARSER_DIR), the go parser and the Go queries of nvim-treesitter
-- (in MGO_TS_SITE, default the site directory of nvim), and gopls on PATH.
-- It prints one line per check and exits 1 when a check fails.
local root = vim.fn.getcwd()
local plugin = root .. "/editors/nvim"
local site = os.getenv("MGO_TS_SITE") or (vim.fn.stdpath("data") .. "/site")
vim.opt.rtp:prepend(plugin)
vim.opt.rtp:append(site)
if os.getenv("MGO_PARSER_DIR") then
  vim.opt.rtp:prepend(os.getenv("MGO_PARSER_DIR"))
end
vim.cmd("runtime! ftdetect/*.lua")

local failed = 0
local function check(name, ok, detail)
  if ok then
    print("ok   " .. name)
  else
    failed = failed + 1
    print("FAIL " .. name .. (detail and (": " .. tostring(detail)) or ""))
  end
end

local marmot = os.getenv("MARMOT_BIN") or "marmot"
require("mgo").setup({ cmd = { vim.fn.fnamemodify(marmot, ":p"), "lsp" } })

-- A module with three files: a program, a match that misses a variant
-- (a marmot gen error) and a type error (a gopls error).
local dir = vim.fn.tempname()
vim.fn.mkdir(dir, "p")
local function put(name, lines)
  vim.fn.writefile(lines, dir .. "/" .. name)
end
put("go.mod", { "module example.com/m", "", "go 1.24" })
put("main.mgo", {
  "package main", -- 0
  "",
  'import "fmt"',
  "",
  "enum Shape {", -- 4
  "\tCircle{R float64}",
  "\tPoint",
  "}",
  "",
  "func area(s Shape) float64 {", -- 9
  "\tmatch s {",
  "\tcase Circle{R: r}:",
  "\t\treturn r * r",
  "\tcase Point:",
  "\t\treturn 0",
  "\t}",
  "}",
  "",
  "func run() error {", -- 18
  "\tn := fmt.Println(area(Point{}))?", -- 19
  "\t_ = n",
  "\treturn nil",
  "}",
  "",
  "func main() { _ = run() }",
})
put("bad.mgo", {
  "package main",
  "",
  "func bad(s Shape) int {",
  "\tmatch s {",
  "\tcase Circle:",
  "\t\treturn 1",
  "\t}",
  "\treturn 0",
  "}",
})
put("typo.mgo", { "package main", "", 'var y int = "s"' })

vim.cmd("edit " .. dir .. "/main.mgo")
local buf = vim.api.nvim_get_current_buf()
check("filetype is mgo", vim.bo[buf].filetype == "mgo", vim.bo[buf].filetype)

-- Tree-sitter.
local ok_parser, parser = pcall(vim.treesitter.get_parser, buf, "mgo")
check("mgo parser loads", ok_parser and parser ~= nil, parser)
if ok_parser and parser then
  local tree = parser:parse()[1]
  check("main.mgo parses without errors", not tree:root():has_error())
  local ok_q, q = pcall(vim.treesitter.query.get, "mgo", "highlights")
  check("highlights query compiles", ok_q and q ~= nil, q)
  local function captures(row, col)
    local names = {}
    for _, c in ipairs(vim.treesitter.get_captures_at_pos(buf, row, col)) do
      names[#names + 1] = c.capture
    end
    return table.concat(names, " ")
  end
  local function has(row, col, want)
    local got = captures(row, col)
    check(("capture %s at %d:%d"):format(want, row, col), (" " .. got .. " "):find(" " .. want .. " ", 1, true) ~= nil, got)
  end
  has(4, 0, "keyword.type") -- enum
  has(4, 5, "type.definition") -- Shape
  has(5, 1, "type") -- Circle
  has(6, 1, "constant") -- Point
  has(10, 1, "keyword.conditional") -- match
  has(19, 32, "keyword.exception") -- ?
  has(19, 10, "function.method.call") -- Println, from the inherited Go queries
  local ok_f, f = pcall(vim.treesitter.query.get, "mgo", "folds")
  check("folds query compiles", ok_f and f ~= nil, f)

  -- kernel func, shared var and go for, in a buffer outside the module.
  local gb = vim.api.nvim_create_buf(true, true)
  vim.api.nvim_buf_set_lines(gb, 0, -1, false, {
    "package main", -- 0
    "",
    "kernel func scale(t gpu.Thread, a float32, x []float32) {", -- 2
    "\tshared var tile [64]float32", -- 3
    "\ttile[t.Local.X] = a * x[t.Global.X]",
    "\tt.Barrier()",
    "}",
    "",
    "func run(x []float32) {", -- 8
    "\tgo for i := range len(x) {", -- 9
    "\t\tx[i]++",
    "\t}",
    "\tshared := 1", -- 12
    "\t_ = shared",
    "}",
  })
  vim.bo[gb].filetype = "mgo"
  local gp = vim.treesitter.get_parser(gb, "mgo")
  check("kernel, shared var and go for parse without errors", not gp:parse()[1]:root():has_error())
  local function gcaps(row, col)
    local names = {}
    for _, c in ipairs(vim.treesitter.get_captures_at_pos(gb, row, col)) do
      names[#names + 1] = c.capture
    end
    return " " .. table.concat(names, " ") .. " "
  end
  local function ghas(row, col, want, yes)
    local got = gcaps(row, col)
    local found = got:find(" " .. want .. " ", 1, true) ~= nil
    check(("%s capture %s at %d:%d"):format(yes and "has" or "no", want, row, col), found == yes, got)
  end
  ghas(2, 0, "keyword.modifier", true) -- kernel
  ghas(2, 12, "function", true) -- scale
  ghas(3, 1, "keyword.modifier", true) -- shared
  ghas(9, 1, "keyword.coroutine", true) -- go
  ghas(9, 4, "keyword.repeat", true) -- for
  ghas(12, 1, "keyword.modifier", false) -- shared as a variable
end

-- LSP.
local attached = vim.wait(30000, function()
  return #vim.lsp.get_clients({ bufnr = buf, name = "marmot_mgo" }) > 0
end, 100)
check("marmot lsp attaches", attached)

local function request(method, row, col)
  local params = {
    textDocument = vim.lsp.util.make_text_document_params(buf),
    position = { line = row, character = col },
  }
  local res = vim.lsp.buf_request_sync(buf, method, params, 30000)
  if not res then
    return nil
  end
  for _, r in pairs(res) do
    if r.result then
      return r.result
    end
  end
end

if attached then
  -- Wait until gopls has loaded the package: hover answers then.
  local hover
  vim.wait(60000, function()
    hover = request("textDocument/hover", 19, 11) -- Println
    return hover ~= nil
  end, 500)
  local text = hover and hover.contents and (hover.contents.value or vim.inspect(hover.contents)) or ""
  check("hover on fmt.Println", text:find("Println", 1, true) ~= nil, text:sub(1, 120))

  local def = request("textDocument/definition", 19, 18) -- area
  local loc = def and (def[1] or def)
  local line = loc and ((loc.range or loc.targetRange or {}).start or {}).line
  local uri = loc and (loc.uri or loc.targetUri) or ""
  check("definition of area in main.mgo line 9", line == 9 and uri:find("main.mgo$") ~= nil, vim.inspect(loc))

  -- Formatting comes from marmot fmt through the language server.
  vim.api.nvim_buf_set_lines(buf, 4, 5, false, { "enum   Shape {" })
  vim.lsp.buf.format({ bufnr = buf, async = false, name = "marmot_mgo", timeout_ms = 10000 })
  local l4 = vim.api.nvim_buf_get_lines(buf, 4, 5, false)[1]
  check("format through marmot lsp", l4 == "enum Shape {", l4)

  vim.cmd("edit " .. dir .. "/bad.mgo")
  local bad = vim.api.nvim_get_current_buf()
  vim.cmd("edit " .. dir .. "/typo.mgo")
  local typo = vim.api.nvim_get_current_buf()
  local function diag_text(b)
    local out = {}
    for _, d in ipairs(vim.diagnostic.get(b)) do
      out[#out + 1] = d.message
    end
    return table.concat(out, " | ")
  end
  vim.wait(60000, function()
    return #vim.diagnostic.get(bad) > 0 and #vim.diagnostic.get(typo) > 0
  end, 500)
  check("gen diagnostic in bad.mgo (match misses Point)", diag_text(bad):find("Point", 1, true) ~= nil, diag_text(bad))
  check("gopls diagnostic in typo.mgo (type error)", diag_text(typo):find("cannot use", 1, true) ~= nil, diag_text(typo))
end

print(failed == 0 and "PASS" or ("FAIL " .. failed))
vim.cmd(failed == 0 and "qall!" or "cquit 1")
