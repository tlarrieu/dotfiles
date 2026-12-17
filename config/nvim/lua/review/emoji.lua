-- GitHub's emoji shortcodes (deck/emoji.tsv, see scripts/emoji-gen), as deck has them too (deck/emoji.go):
-- :name: in a card shown as GitHub shows it (see shown); in a comment's float (see attach), : and two letters complete
-- them (nvim-cmp), a :name: typed whole (its closing :) written as its emoji. Either way, light-toned when it takes a
-- skin tone (GitHub's own, :+1:, being toneless)

local M = {}

-- (the dotfiles' deck/, beside config/nvim: the config's link resolved)
local path = vim.fn.fnamemodify(vim.fn.resolve(vim.fn.stdpath('config')), ':h:h') .. '/deck/emoji.tsv'

-- The emojis, read once needed (none: the file missing): { name, glyph, light }, in order, and by name
local list, named
local load = function()
  if list then return list, named end
  list, named = {}, {}
  local file = io.open(path)
  if not file then return list, named end
  for line in file:lines() do
    local name, glyph, light = line:match('^([^\t]+)\t([^\t]+)\t([^\t]+)$')
    if name then
      local e = { name = name, glyph = glyph, light = light ~= '-' and light or nil }
      list[#list + 1], named[name] = e, e
    end
  end
  file:close()
  return list, named
end

-- What's written for e, picked or typed whole
local insert = function(e) return e.light or e.glyph end

-- Before a shortcode: a line's start, a space, an opening bracket or quote (not a word's: 10:30:45, a:b:c)
local opens = function(c) return c == '' or c:match('[%s%(%[{"\']') ~= nil end

-- text, its shortcodes as GitHub shows them (a known name, not in a word)
M.shown = function(text)
  if not text:find(':', 1, true) then return text end
  local _, by = load()
  return (text:gsub('():([%w_+%-]+):()', function(at, name, after)
    local e = by[name]
    if not e or text:sub(after, after):match('[%w_]') or text:sub(at - 1, at - 1):match('[%w_]') then return end
    return e.glyph
  end))
end

-- The completion source: : and what follows (two characters at least, see attach), each emoji as it's written
local source = {}
source.new = function() return setmetatable({}, { __index = source }) end
source.get_trigger_characters = function() return { ':' } end
source.get_keyword_pattern = function() return [[\%(^\|[[:space:](\[{"']\)\@<=:[a-z0-9_+-]*]] end
source.complete = function(_, _, callback)
  local items = {}
  for _, e in ipairs((load())) do
    items[#items + 1] = { label = insert(e) .. ' :' .. e.name .. ':', filterText = ':' .. e.name .. ':', insertText = insert(e) }
  end
  callback(items)
end

local registered = false

-- buf, a comment's float: emojis completed, a :name: typed whole written as its emoji (see above)
M.attach = function(buf)
  local ok, cmp = pcall(require, 'cmp')
  if ok then
    if not registered then
      cmp.register_source('github_emoji', source.new())
      registered = true
    end
    cmp.setup.buffer({
      sources = cmp.config.sources({
        { name = 'github_emoji', keyword_length = 3 }, -- (its : and two characters)
        { name = 'buffer', option = { get_bufnrs = vim.api.nvim_list_bufs, keyword_pattern = [[\k\+]] } },
      }),
    })
  end
  vim.api.nvim_create_autocmd('TextChangedI', {
    buffer = buf,
    callback = function()
      local row, col = unpack(vim.api.nvim_win_get_cursor(0))
      local before = vim.api.nvim_get_current_line():sub(1, col)
      local at, name = before:match('():([a-z0-9_+%-]+):$')
      if not at or not opens(before:sub(at - 1, at - 1)) then return end
      local _, by = load()
      local e = by[name]
      if not e then return end
      vim.api.nvim_buf_set_text(buf, row - 1, at - 1, row - 1, col, { insert(e) })
      vim.api.nvim_win_set_cursor(0, { row, at - 1 + #insert(e) })
    end,
  })
end

return M
