-- deck's code blocks, colored as neovim colors them (see code.go): read from
-- stdin, a JSON array of { code, lang } (lang: a fence's language, a
-- filetype, or a file's name), written to stdout, { blocks, added, removed }:
-- each block's lines, with ANSI colors (24-bit); a diff's added lines'
-- background, its removed ones' ("#rrggbb", "" none). The colorscheme: neovim's
-- (chromatic, in its light or dark mode), the parsers and their queries:
-- the editor's; nothing else of its config loaded (fast). Treesitter's
-- highlights, else (no parser) the legacy syntax's; not known: as is
local data = vim.fn.stdpath('data')
vim.opt.runtimepath:prepend(vim.fn.stdpath('config'))
for _, dir in ipairs(vim.fn.globpath(data .. '/site/pack/*/*', 'nvim-treesitter/runtime', false, true)) do
  vim.opt.runtimepath:append(dir)
end
vim.opt.termguicolors = true
pcall(vim.cmd.colorscheme, 'chromatic')
-- The editor's own filetypes (*.jbuilder: ruby, *.tsx: typescript…), as it opens files
pcall(require, 'config.filetypes')

-- filetype: lang's (a language's name, a file's), nil not known. A name
-- alone taken as a language (a parser's, a syntax file's), not a path
local filetype = function(lang)
  if not lang or lang == '' then return nil end
  local ft = vim.filetype.match({ filename = lang }) or vim.filetype.match({ filename = 'x.' .. lang })
  if ft or not lang:match('^[%w_]+$') then return ft end
  local ok, added = pcall(vim.treesitter.language.add, lang)
  if ok and added then return lang end
  if #vim.api.nvim_get_runtime_file('syntax/' .. lang .. '.vim', false) > 0 then return lang end
  return nil
end

-- hl: a group's colors, resolved (@capture.lang falling back on @capture,
-- as neovim does), false none
local groups = {}
local hl = function(name)
  if groups[name] ~= nil then return groups[name] end
  local found, group = false, name
  while group do
    local h = vim.api.nvim_get_hl(0, { name = group, link = false })
    if h.fg or h.bold or h.italic then
      found = h
      break
    end
    group = group:match('^(.*)%.[^.]*$')
  end
  groups[name] = found
  return found
end

-- on, off: the escapes turning a group's colors on, off (off: those alone,
-- the line's own style, a quote's faintness say, kept)
local on = function(h)
  local s = {}
  if h.fg then
    s[#s + 1] = string.format('38;2;%d;%d;%d', bit.rshift(h.fg, 16), bit.band(bit.rshift(h.fg, 8), 255), bit.band(h.fg, 255))
  end
  if h.bold then s[#s + 1] = '1' end
  if h.italic then s[#s + 1] = '3' end
  return '\27[' .. table.concat(s, ';') .. 'm'
end
local off = function(h)
  local s = {}
  if h.fg then s[#s + 1] = '39' end
  if h.bold then s[#s + 1] = '22' end
  if h.italic then s[#s + 1] = '23' end
  return '\27[' .. table.concat(s, ';') .. 'm'
end

-- marks: each byte's colors, by line (0-based columns)
local captured = function(buf, lang, lines, marks)
  local ok, parser = pcall(vim.treesitter.get_parser, buf, lang)
  local query = ok and parser and vim.treesitter.query.get(lang, 'highlights')
  if not query then return false end
  local tree = parser:parse()[1]
  for id, node in query:iter_captures(tree:root(), buf, 0, -1) do -- (the latest capture on top, as neovim draws them)
    local name = query.captures[id]
    local h = not name:match('^_') and name ~= 'spell' and name ~= 'nospell' and hl('@' .. name .. '.' .. lang)
    if h then
      local sr, sc, er, ec = node:range()
      for r = sr, er do
        local line = lines[r + 1]
        if line then
          for c = (r == sr and sc or 0), (r == er and ec or #line) - 1 do marks[r + 1][c] = h end
        end
      end
    end
  end
  return true
end

local syntax = function(buf, ft, lines, marks)
  vim.api.nvim_buf_call(buf, function()
    vim.cmd('syntax enable')
    vim.bo.syntax = ft
    for r = 1, #lines do
      for c = 0, #lines[r] - 1 do
        local id = vim.fn.synIDtrans(vim.fn.synID(r, c + 1, 1))
        local h = id > 0 and hl(vim.fn.synIDattr(id, 'name'))
        if h then marks[r][c] = h end
      end
    end
  end)
end

local out = {}
for _, b in ipairs(vim.json.decode(io.read('*a'))) do
  local lines = vim.split(b.code, '\n', { plain = true })
  local marks = {}
  for i = 1, #lines do marks[i] = {} end
  local ft = filetype(b.lang)
  if ft then
    local buf = vim.api.nvim_create_buf(false, true)
    vim.api.nvim_buf_set_lines(buf, 0, -1, false, lines)
    local lang = vim.treesitter.language.get_lang(ft) or ft
    -- (failing, as is: the others colored still, the backgrounds told)
    local ok, done = pcall(captured, buf, lang, lines, marks)
    if not (ok and done) then
      for i = 1, #lines do marks[i] = {} end
      pcall(syntax, buf, ft, lines, marks)
    end
    vim.api.nvim_buf_delete(buf, { force = true })
  end
  local colored = {}
  for r, line in ipairs(lines) do
    local s, cur = {}, nil
    for c = 0, #line - 1 do
      local h = marks[r][c] or nil
      if h ~= cur then
        if cur then s[#s + 1] = off(cur) end
        if h then s[#s + 1] = on(h) end
        cur = h
      end
      s[#s + 1] = line:sub(c + 1, c + 1)
    end
    if cur then s[#s + 1] = off(cur) end
    colored[r] = table.concat(s)
  end
  out[#out + 1] = colored
end
-- back: a group's background, "" none
local back = function(name)
  local h = vim.api.nvim_get_hl(0, { name = name, link = false })
  return h.bg and string.format('#%06x', h.bg) or ''
end
io.write(vim.json.encode({ blocks = out, added = back('diffAdded'), removed = back('diffRemoved') }))
