-- A comment, as a card of virtual lines (see lua/review/init.lua): its markdown wrapped to a width, on a background of
-- its own (ReviewCard), a rule on its left; inline code, bold, links lit; code blocks (```lang, ```suggestion: the
-- file's language) colored by treesitter on a background of their own (ReviewCodeBlock), cut, not wrapped. GitHub
-- breaking lines where they're broken, each line of the comment starts a line of the card.

local M = {}

local emoji = require('review.emoji')

local width_of = vim.fn.strdisplaywidth

-- A line's inline markdown: { text, groups } tokens, groups nil when plain
local inline = function(line)
  local tokens, i = {}, 1
  local plain = function(text) if text ~= '' then tokens[#tokens + 1] = { emoji.shown(text) } end end -- (its emojis as GitHub shows them)
  while i <= #line do
    local at = line:find('[`*%[]', i)
    if not at then
      plain(line:sub(i))
      break
    end
    plain(line:sub(i, at - 1))
    local rest = line:sub(at)
    local whole, _, code = rest:match('^((`+)(.-[^`])%2)')
    local bold = rest:match('^%*%*(.-)%*%*')
    local label, url = rest:match('^%[([^%]]+)%]%(([^)]*)%)')
    if whole then
      code = code:match('^ (.*) $') or code
      tokens[#tokens + 1] = { code, { 'ReviewCode' } }
      i = at + #whole
    elseif bold and bold ~= '' then
      tokens[#tokens + 1] = { bold, { '@markup.strong' } }
      i = at + #bold + 4
    elseif label then
      tokens[#tokens + 1] = { label, { '@markup.link' } }
      i = at + #label + #url + 4
    else
      plain(line:sub(at, at))
      i = at + 1
    end
  end
  return tokens
end

-- tokens wrapped to width: rows of { text, groups } chunks, the first after prefix, the others after as many spaces.
-- Breaks at spaces alone (inline code's too: not between it and a comma after it, say), those ending or starting a
-- row dropped; a word longer than a row, cut
local wrap = function(tokens, width, prefix)
  prefix = prefix or ''
  local indent = width_of(prefix)
  local words, word = {}, nil -- (each word: its pieces, tokens' parts, no space between them)
  for _, token in ipairs(tokens) do
    for space, part in token[1]:gmatch('(%s*)(%S*)') do
      if space ~= '' then
        words[#words + 1] = { space = true, { ' ', token[2] } }
        word = nil
      end
      if part ~= '' then
        if not word then
          word = {}
          words[#words + 1] = word
        end
        word[#word + 1] = { part, token[2] }
      end
    end
  end
  local rows = {}
  local row, used, fresh = { { prefix } }, indent, true
  local newline = function()
    while #row > 0 and row[#row].space do table.remove(row) end
    rows[#rows + 1] = row
    row, used, fresh = { { (' '):rep(indent) } }, indent, true
  end
  for _, w in ipairs(words) do
    if w.space then
      if not fresh and used < width then
        row[#row + 1] = { ' ', w[1][2], space = true }
        used = used + 1
      end
    else
      local total = 0
      for _, piece in ipairs(w) do total = total + width_of(piece[1]) end
      if used + total > width and not fresh then newline() end
      for _, piece in ipairs(w) do
        local pw = width_of(piece[1])
        while used + pw > width and width > indent do -- (longer than a row: cut)
          local head = vim.fn.strcharpart(piece[1], 0, width - used)
          row[#row + 1] = { head, piece[2] }
          piece = { vim.fn.strcharpart(piece[1], vim.fn.strchars(head)), piece[2] }
          pw = width_of(piece[1])
          newline()
        end
        if piece[1] ~= '' then
          row[#row + 1] = piece
          used, fresh = used + pw, false
        end
      end
    end
  end
  newline()
  return rows
end

-- A language for treesitter: a fence's (a language, an extension), else the file's; nil none known (or no parser)
local language = function(fence, path)
  local ft = fence ~= '' and fence ~= 'suggestion' and (vim.filetype.match({ filename = 'x.' .. fence }) or fence)
      or vim.filetype.match({ filename = path })
  local lang = ft and vim.treesitter.language.get_lang(ft) or ft
  return lang and pcall(vim.treesitter.language.add, lang) and lang or nil
end

-- A code block's lines, colored by treesitter (lang nil: as is): rows of { text, groups } chunks
local colored = function(lines, lang)
  local groups = {}
  if lang then
    local text = table.concat(lines, '\n')
    local ok, parser = pcall(vim.treesitter.get_string_parser, text, lang)
    if ok and parser and pcall(parser.parse, parser, true) then
      parser:for_each_tree(function(tree, ltree)
        local query = vim.treesitter.query.get(ltree:lang(), 'highlights')
        if not query then return end
        for id, node in query:iter_captures(tree:root(), text, 0, -1) do
          local name = query.captures[id]
          if not name:match('^_') and name ~= 'spell' and name ~= 'nospell' then
            local group = '@' .. name .. '.' .. ltree:lang()
            local sr, sc, er, ec = node:range()
            for r = sr, er do
              groups[r] = groups[r] or {}
              for c = (r == sr and sc or 0), (r == er and ec or #(lines[r + 1] or '')) - 1 do groups[r][c] = group end
            end
          end
        end
      end)
    end
  end
  local rows = {}
  for r, line in ipairs(lines) do
    -- (bytes from to c - 1, 0 based, one chunk: c starts another, or ends the line)
    local row, of, from = {}, groups[r - 1] or {}, 0
    for c = 1, #line do
      if c == #line or of[c] ~= of[from] then
        row[#row + 1] = { line:sub(from + 1, c), of[from] and { of[from] } or nil }
        from = c
      end
    end
    rows[r] = row
  end
  return rows
end

-- A row cut to width (code: not wrapped), "…" ending it then
local cut = function(row, width)
  local out, used = {}, 0
  for _, chunk in ipairs(row) do
    local w = width_of(chunk[1])
    if used + w > width then
      out[#out + 1] = { vim.fn.strcharpart(chunk[1], 0, math.max(width - used - 1, 0)) .. '…', chunk[2] }
      return out, width
    end
    out[#out + 1] = chunk
    used = used + w
  end
  return out, used
end

-- body's card, width wide (path: the file commented on, a suggestion's language; heading: what it's on, its first
-- line, dimmed): virtual lines
function M.render(body, width, path, heading)
  local inner = math.max(width - 4, 10) -- (the rule and a space on the left, two spaces on the right)
  local lines = {}
  local frame = function(row, back)
    local line = { { '▏', 'ReviewCardLine' }, { ' ', 'ReviewCard' } }
    local used = 0
    for _, chunk in ipairs(row) do
      line[#line + 1] = { chunk[1], vim.list_extend({ back }, chunk[2] or {}) }
      used = used + width_of(chunk[1])
    end
    line[#line + 1] = { (' '):rep(math.max(inner - used, 0)), back }
    line[#line + 1] = { '  ', 'ReviewCard' }
    lines[#lines + 1] = line
  end
  local text = vim.split(vim.trim((body or ''):gsub('\r\n', '\n')), '\n')
  frame(heading and { { heading, { '@comment' } } } or {}, 'ReviewCard')
  local i = 1
  while i <= #text do
    local line = text[i]
    local fence = line:match('^%s*```+%s*(%S*)')
    if fence then
      local code = {}
      i = i + 1
      while i <= #text and not text[i]:match('^%s*```') do
        code[#code + 1] = (text[i]:gsub('\t', '  '))
        i = i + 1
      end
      if fence == 'suggestion' then frame({ { 'Suggested change', { '@comment' } } }, 'ReviewCard') end
      for _, row in ipairs(colored(code, language(fence, path))) do
        frame(vim.list_extend({ { ' ' } }, (cut(row, inner - 2))), 'ReviewCodeBlock')
      end
    else
      local quote = line:match('^%s*>%s?(.*)')
      local heading = line:match('^#+%s+(.*)')
      local lead, marker, item = line:match('^(%s*)([-*+]%s+)(.*)')
      if not marker then lead, marker, item = line:match('^(%s*)(%d+[.)]%s+)(.*)') end
      if quote then
        local tokens = inline(quote)
        for _, t in ipairs(tokens) do t[2] = vim.list_extend({ '@markup.quote' }, t[2] or {}) end
        for _, row in ipairs(wrap(tokens, inner - 2)) do
          frame(vim.list_extend({ { '▎ ', { 'ReviewCardLine' } } }, row), 'ReviewCard')
        end
      elseif heading then
        local tokens = inline(heading)
        for _, t in ipairs(tokens) do t[2] = vim.list_extend({ '@markup.strong' }, t[2] or {}) end
        for _, row in ipairs(wrap(tokens, inner)) do frame(row, 'ReviewCard') end
      elseif marker then
        local bullet = marker:match('^[-*+]') and '• ' or marker
        for _, row in ipairs(wrap(inline(item), inner, lead .. bullet)) do frame(row, 'ReviewCard') end
      elseif vim.trim(line) == '' then
        frame({}, 'ReviewCard')
      else
        for _, row in ipairs(wrap(inline(line), inner)) do frame(row, 'ReviewCard') end
      end
    end
    i = i + 1
  end
  frame({}, 'ReviewCard')
  return lines
end

return M
