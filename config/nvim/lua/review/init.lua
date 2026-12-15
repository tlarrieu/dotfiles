-- Comments on a pull request's code, from its diff. :Review <number>, :Review <owner/repo>#<number> opens it (see open,
-- :Review in lua/plug/git.lua: CodeDiff pr, as GitHub has it, nothing checked out; deck's r does, see deck/review.go), then, in either pane (the old code on the left, the
-- new on the right): o on a line, or lines (visual), comments on them; O on the whole file. Written in a float (:w
-- posts it, q leaves it, :q! drops what's written), the comment goes in my pending review on GitHub (see
-- github_draft_comment in scripts/lib/github.sh): only I see it, until the review is submitted. Those in it shown: a
-- bar along their lines, a card after them (see lua/review/card.lua); a file's, a card before its first line. o on a
-- line of one of my drafts, O on a file with one, edits it (emptied, :w deletes it, see github_edit_draft); a visual
-- selection, a new comment still. <c-n>, <c-p>: to my next draft, my previous, file after file.

local codediff = require('codediff.api')
local card = require('review.card')

local github_sh = vim.fn.expand('~/scripts/lib/github.sh')
-- The panes stay aligned (scrolled together, row for row) by codediff's fillers, virtual lines where one side has no
-- lines the other has. A card's as many rows go in the other pane too, as fillers, at the same row: in the middle of a
-- block of fillers, the block split, its rows after the card's moved to ns_tail. Neovim draws a line's virtual lines
-- namespace by namespace, in the order they were made: codediff's, then ns, then ns_tail
local ns_filler = require('codediff.ui.highlights').ns_filler
local ns = vim.api.nvim_create_namespace('review')
local ns_tail = vim.api.nvim_create_namespace('review.tail')

-- Each tab's pull request, by its tabpage: { repo, number, drafts, pending }, its drafts my pending review's threads
-- ({ id, body, path, line, start, side }, see github_pending_review), pending what it answered as it opened (see open)
local reviews = {}
-- The pull request open opens, its diff's tab not open yet (see CodeDiffOpen below)
local opening

local notify = function(message, level)
  vim.notify(message, level or vim.log.levels.INFO, { title = 'Review' })
end

-- One of scripts/lib/github.sh's functions, on_done(out) once it's done, on_done(nil, why) when it fails
local github = function(fn, args, on_done)
  local cmd = vim.list_extend({ 'bash', '-c', '. "$0"; "$@"', github_sh, fn }, args)
  vim.system(cmd, { text = true }, function(res)
    vim.schedule(function()
      local out = vim.trim(res.stdout or '')
      if res.code == 0 then return on_done(out) end
      on_done(nil, out ~= '' and out or vim.trim(res.stderr or '') ~= '' and vim.trim(res.stderr) or 'failed')
    end)
  end)
end

-- A diff's revisions, the base and the head (nil: not a diff of commits). A file added has no base, one deleted no head:
-- the diff's head still, as its pull request's review keeps it (see open), its base nil
local revisions = function(tab)
  local session = codediff.get_session(tab)
  if not session then return end
  local commit = function(rev) return type(rev) == 'string' and rev:match('^%x+$') and rev or nil end
  local base, head = commit(session.original.revision), commit(session.modified.revision)
  local review = reviews[tab]
  if review and head then review.head = head end
  head = head or review and review.head
  if not head then return end
  return base, head, session
end

-- A draft's first line (a single line's: its own, GitHub telling it as its start too; on the whole file, 0: before
-- its first)
local first_line = function(draft)
  if draft.file then return 0 end
  return draft.start ~= vim.NIL and draft.start or draft.line
end

-- A buffer's fillers, by anchor (the line they come after, 0: before the first): { count, marks }
local fillers = function(buf)
  local at = {}
  for _, m in ipairs(vim.api.nvim_buf_get_extmarks(buf, ns_filler, 0, -1, { details = true })) do
    local d = m[4]
    if d.virt_lines and #d.virt_lines > 0 then
      local anchor = d.virt_lines_above and m[2] or m[2] + 1
      at[anchor] = at[anchor] or { count = 0, marks = {} }
      at[anchor].count = at[anchor].count + #d.virt_lines
      table.insert(at[anchor].marks, { id = m[1], row = m[2], details = d })
    end
  end
  return at
end

-- The row after line (its fillers left out: those before it counted)
local row_after = function(at, line)
  local row = line
  for anchor, f in pairs(at) do
    if anchor < line then row = row + f.count end
  end
  return row
end

-- Where row is in a buffer of count lines: the anchor it's after, and how many of that anchor's fillers before it
local place_of = function(at, count, row)
  local seen = 0          -- (rows before line m)
  for m = 0, count do
    local here = m + seen -- (the row line m ends)
    local fill = at[m] and at[m].count or 0
    if row <= here + fill then return m, math.max(row - here, 0) end
    seen = seen + fill
  end
  return count, at[count] and at[count].count or 0
end

-- Fillers split (see above), each buffer's: their marks as codediff made them, put back before marking again
local split = {}

local restore = function(buf)
  for _, s in ipairs(split[buf] or {}) do
    local m = vim.api.nvim_buf_get_extmark_by_id(buf, ns_filler, s.id, { details = true })
    if m and m[3] and #(m[3].virt_lines or {}) == s.kept then -- (codediff's still, not made anew since)
      vim.api.nvim_buf_set_extmark(buf, ns_filler, m[1], 0,
        { id = s.id, virt_lines = s.virt_lines, virt_lines_above = s.above, priority = m[3].priority })
    end
  end
  split[buf] = nil
  vim.api.nvim_buf_clear_namespace(buf, ns, 0, -1)
  vim.api.nvim_buf_clear_namespace(buf, ns_tail, 0, -1)
end

-- A card's rows, in the other pane: fillers, as codediff draws them (after the gutter, pad wide: the card's lines are
-- drawn from the window's left edge, see render)
local filler_rows = function(n, pad)
  local text = require('codediff.config').options.diff.filler_text or ''
  local line = text ~= '' and text:rep(math.ceil(300 / vim.fn.strdisplaywidth(text))) or ''
  local rows = {}
  for i = 1, n do rows[i] = { { (' '):rep(pad) }, line ~= '' and { line, 'CodeDiffFiller' } or nil } end
  return rows
end

-- A pane's window, if shown: its width, its gutter's (signs, numbers)
local sizes = function(pane)
  local win = pane.winid and vim.api.nvim_win_is_valid(pane.winid) and pane.winid
  if not win then return end
  return vim.api.nvim_win_get_width(win), vim.fn.getwininfo(win)[1].textoff
end

-- What a buffer gets after anchor: rows (virtual lines), j fillers of the anchor's before them
local insert = function(plan, buf, anchor, j, rows, key)
  plan[buf] = plan[buf] or {}
  plan[buf][anchor] = plan[buf][anchor] or { j = j, items = {} }
  local at = plan[buf][anchor]
  at.j = math.min(at.j, j) -- (two, at different rows in a block of fillers: both at the first)
  table.insert(at.items, { key = key, rows = rows })
end

-- The drafts of the file shown, marked: a bar along their lines, a card after their last, the window's whole width
-- (in the other pane, as many fillers, at the same row); those on the whole file, a card before its first line
local render = function(tab)
  local review = reviews[tab]
  local _, head, session = revisions(tab)
  if not review or not head then return end
  local panes = { RIGHT = session.modified, LEFT = session.original }
  for _, pane in pairs(panes) do
    if pane.bufnr and vim.api.nvim_buf_is_valid(pane.bufnr) then restore(pane.bufnr) end
  end
  local path = session.modified.path or session.original.path
  local at, plan = {}, {}
  for side, pane in pairs(panes) do
    if pane.bufnr and vim.api.nvim_buf_is_valid(pane.bufnr) then at[side] = fillers(pane.bufnr) end
  end
  for n, draft in ipairs(review.drafts) do
    local pane = panes[draft.side]
    local other = panes[draft.side == 'RIGHT' and 'LEFT' or 'RIGHT']
    local buf = pane.bufnr
    if draft.path == path and at[draft.side] and draft.line <= vim.api.nvim_buf_line_count(buf) then
      for line = math.max(first_line(draft), 1), draft.line do
        vim.api.nvim_buf_set_extmark(buf, ns, line - 1, 0,
          { sign_text = '▍', sign_hl_group = 'ReviewDraft', priority = 100 })
      end
      local rows = card.render(draft.body, sizes(pane) or 80, path, draft.file and 'On the whole file' or nil)
      local key = ('%06d %s %d'):format(draft.line, draft.side, n)
      insert(plan, buf, draft.line, 0, rows, key)
      local _, gutter = sizes(other)
      local other_at = at[draft.side == 'RIGHT' and 'LEFT' or 'RIGHT']
      if gutter and other_at then
        local row = row_after(at[draft.side], draft.line)
        local anchor, j = place_of(other_at, vim.api.nvim_buf_line_count(other.bufnr), row)
        insert(plan, other.bufnr, anchor, j, filler_rows(#rows, gutter), key)
      end
    end
  end
  for buf, anchors in pairs(plan) do
    local buf_at = buf == panes.RIGHT.bufnr and at.RIGHT or at.LEFT
    for anchor, p in pairs(anchors) do
      table.sort(p.items, function(x, y) return x.key < y.key end)
      local lines = {}
      for _, item in ipairs(p.items) do vim.list_extend(lines, item.rows) end
      local f = buf_at[anchor]
      if f and p.j < f.count then -- (fillers after the card's rows: moved to ns_tail)
        local kept, tail = p.j, {}
        for _, m in ipairs(f.marks) do
          local vl = m.details.virt_lines
          local keep = math.min(kept, #vl)
          vim.list_extend(tail, vl, keep + 1)
          split[buf] = split[buf] or {}
          table.insert(split[buf], { id = m.id, kept = keep, virt_lines = vl, above = m.details.virt_lines_above })
          vim.api.nvim_buf_set_extmark(buf, ns_filler, m.row, 0, {
            id = m.id,
            virt_lines = vim.list_slice(vl, 1, keep),
            virt_lines_above = m.details.virt_lines_above,
            priority = m.details.priority
          })
          kept = kept - keep
        end
        vim.api.nvim_buf_set_extmark(buf, ns_tail, math.max(anchor - 1, 0), 0,
          { virt_lines = tail, virt_lines_above = anchor == 0 })
      end
      vim.api.nvim_buf_set_extmark(buf, ns, math.max(anchor - 1, 0), 0,
        { virt_lines = lines, virt_lines_above = anchor == 0, virt_lines_leftcol = true })
    end
  end
end

-- The tab whose diff shows buf
local tab_of = function(buf)
  for tab in pairs(reviews) do
    local session = vim.api.nvim_tabpage_is_valid(tab) and codediff.get_session(tab)
    if session and (session.modified.bufnr == buf or session.original.bufnr == buf) then return tab end
  end
end

-- My draft on line of path's side, to edit: the one ending there first, then the one on the fewest lines
local draft_at = function(review, path, side, line)
  local found
  for _, draft in ipairs(review.drafts) do
    if draft.id and not draft.file and draft.path == path and draft.side == side
        and first_line(draft) <= line and line <= draft.line then
      local closer = not found
          or (draft.line == line) ~= (found.line == line) and draft.line == line
          or (draft.line == line) == (found.line == line)
          and draft.line - first_line(draft) < found.line - first_line(found)
      if closer then found = draft end
    end
  end
  return found
end

-- The float a comment's written in: titled what it's on (body: a draft's, edited), post(text, done) on :w, done(true)
-- closing it (false: kept, nothing lost). Edited, emptied, :w deletes it; unchanged, closes
local write = function(title, body, post)
  local buf = vim.api.nvim_create_buf(false, true)
  vim.bo[buf].buftype, vim.bo[buf].bufhidden = 'acwrite', 'wipe'
  vim.api.nvim_buf_set_name(buf, 'review://comment/' .. buf)
  if body then
    vim.api.nvim_buf_set_lines(buf, 0, -1, false, vim.split(body, '\r?\n'))
    vim.bo[buf].modified = false
  end
  local width = math.min(100, vim.o.columns - 8)
  local height = math.min(12, vim.o.lines - 6)
  local win = vim.api.nvim_open_win(buf, true, {
    relative = 'editor',
    width = width,
    height = height,
    row = math.floor((vim.o.lines - height) / 2) - 1,
    col = math.floor((vim.o.columns - width) / 2),
    border = 'single',
    title = ' ' .. title .. ' ',
    title_pos = 'center',
  })
  vim.wo[win].wrap, vim.wo[win].linebreak, vim.wo[win].breakindent, vim.wo[win].spell = true, true, true, true
  vim.wo[win].number, vim.wo[win].relativenumber, vim.wo[win].signcolumn = false, false, 'no'
  vim.wo[win].foldcolumn, vim.wo[win].statuscolumn = '0', ''
  -- Markdown, rendered by markview, once the window is as it'll stay: markview renders as it attaches (entering the
  -- buffer, else), a code block as wide as the window wasn't wrapping then (its padding wrapped since, rows of it),
  -- concealing (backticks, fences) in the windows showing it then alone (none: the pane's conceallevel kept)
  vim.bo[buf].filetype = 'markdown'
  pcall(function() require('markview.actions').attach(buf) end)
  require('review.emoji').attach(buf) -- (emojis completed: see lua/review/emoji.lua)
  local close = function()
    if not vim.api.nvim_buf_is_valid(buf) then return end
    vim.bo[buf].modified = false
    if vim.api.nvim_win_is_valid(win) then vim.api.nvim_win_close(win, true) end
  end
  local posting = false
  vim.api.nvim_create_autocmd('BufWriteCmd', {
    buffer = buf,
    callback = function()
      local text = vim.trim(table.concat(vim.api.nvim_buf_get_lines(buf, 0, -1, false), '\n'))
      if text == '' and not body then return notify('Nothing written', vim.log.levels.WARN) end
      if body and text == vim.trim(body) then return close() end
      if posting then return end
      posting = true
      notify(text == '' and 'Deleting…' or 'Posting…')
      post(text, function(ok)
        posting = false
        if ok then close() end
      end)
    end,
  })
  vim.keymap.set('n', 'q', '<cmd>quit<cr>', { buffer = buf, desc = 'Leave the comment (:q! drops what is written)' })
  if not body then vim.cmd.startinsert() end
end

-- A pane's rows above its first line (a file's card, codediff's fillers there), all shown when its first line is at
-- the top: neovim shows those of the first line only when scrolled up to (<c-y>), none when the file's opened, or the
-- window scrolled up to it otherwise (gg, k, <c-u>…). wins: those windows alone (else the tab's panes)
local reveal = function(tab, wins)
  local s = codediff.get_session(tab)
  if not s then return end
  for _, win in ipairs(wins or { s.original.winid, s.modified.winid }) do
    if win and vim.api.nvim_win_is_valid(win) and (win == s.original.winid or win == s.modified.winid) then
      vim.api.nvim_win_call(win, function()
        local view = vim.fn.winsaveview()
        if view.topline ~= 1 then return end
        local above = vim.api.nvim_win_text_height(win, { start_row = 0, end_row = 0 }).all
            - vim.api.nvim_win_text_height(win, { start_row = 0, end_row = 0, start_vcol = 0 }).all
        if view.topfill >= above then return end
        -- Its cursor kept in sight, 'scrolloff' lines after it too: moved up if they'd go under (the other pane's,
        -- left where it was by the scroll), else neovim would scroll the rows above out again
        local height = vim.api.nvim_win_get_height(win)
        local so = math.min(vim.api.nvim_get_option_value('scrolloff', { win = win }), math.floor((height - 1) / 2))
        local lnum = view.lnum
        while lnum > 1 and vim.api.nvim_win_text_height(win, { start_row = 0, end_row = lnum - 1 }).all + so > height do
          lnum = lnum - 1
        end
        -- (scrollbind off meanwhile: the other pane synced to this one, its own rows above hidden again)
        local bind = vim.wo[win].scrollbind
        vim.wo[win].scrollbind = false
        vim.fn.winrestview({ topline = 1, topfill = above, lnum = lnum, col = lnum == view.lnum and view.col or 0 })
        vim.wo[win].scrollbind = bind
      end)
    end
  end
end

-- path's line in the diff (side: its pane, LEFT the old code's; file: its card shown, above its first line), its file
-- selected first if it's another (once drawn: its cards too, see render, its autocommand made first, run first)
local show = function(tab, path, side, line, file)
  local go = function()
    local s = codediff.get_session(tab)
    if not s then return end
    local win = side == 'LEFT' and s.original.winid or s.modified.winid
    win = win and vim.api.nvim_win_is_valid(win) and win or s.modified.winid
    if not win then return end
    vim.api.nvim_set_current_win(win)
    line = math.max(math.min(line, vim.api.nvim_buf_line_count(vim.api.nvim_win_get_buf(win))), 1)
    vim.api.nvim_win_set_cursor(win, { line, 0 })
    vim.cmd('normal! zt') -- (the other pane scrolled with it; a card after the line, in sight)
    if file then -- (its card, above the first line: the rows there all shown)
      vim.fn.winrestview({ topline = 1 })
      reveal(tab)
    end
  end
  local session = codediff.get_session(tab)
  if not session then return end
  if path == (session.modified.path or session.original.path) then return go() end
  local group = vim.api.nvim_create_augroup('ReviewShow' .. tab, { clear = true })
  vim.api.nvim_create_autocmd('User', {
    group = group,
    pattern = 'CodeDiffRender',
    callback = function(ev)
      if not (ev.data and ev.data.tabpage == tab and ev.data.path == path) then return end
      pcall(vim.api.nvim_del_augroup_by_id, group)
      vim.schedule(go)
    end,
  })
  if not codediff.select_file(path, { tabpage = tab }) then pcall(vim.api.nvim_del_augroup_by_id, group) end
end

-- <c-n>, <c-p>: to my next draft, my previous, from the cursor (wrapping around), file after file in the diff's order
-- (a file's own first, on the same line in the order written; the cursor where the last step left it: from that
-- draft): the pane of its side, its first line at the top (a file's: its card, above it)
local step = function(tab, forward)
  local review, session = reviews[tab], codediff.get_session(tab)
  if not review or not session then return end
  local drafts = {}
  for i, d in ipairs(review.drafts) do
    if d.id then drafts[#drafts + 1] = { draft = d, n = i } end
  end
  if #drafts == 0 then return vim.api.nvim_echo({ { 'No comment of mine on it yet' } }, false, {}) end
  local order = {}
  for i, file in ipairs(codediff.get_files(tab)) do order[file.path] = order[file.path] or i end
  local key = function(path, line, n) return { order[path] or math.huge, path, line, n } end
  local before = function(a, b)
    for i = 1, 4 do
      if a[i] ~= b[i] then return a[i] < b[i] end
    end
    return false
  end
  for _, x in ipairs(drafts) do x.key = key(x.draft.path, first_line(x.draft), x.n) end
  table.sort(drafts, function(x, y) return before(x.key, y.key) end)
  local path = session.modified.path or session.original.path
  local line = vim.fn.line('.')
  local index
  local last = review.stepped -- (the draft the last step went to, its id; where it left the cursor)
  if last and last.path == path and last.line == line then
    for i, x in ipairs(drafts) do
      if x.draft.id == last.id then index = i + (forward and 1 or -1) end
    end
  end
  if not index then -- (from the cursor: a draft on its line, after it going forward, before it going back)
    local here = key(path, line, forward and math.huge or 0)
    for i = forward and 1 or #drafts, forward and #drafts or 1, forward and 1 or -1 do
      if forward and before(here, drafts[i].key) or not forward and before(drafts[i].key, here) then
        index = i
        break
      end
    end
  end
  local wrapped = not index or not drafts[index]
  if wrapped then index = forward and 1 or #drafts end
  local target = drafts[index].draft
  review.stepped = { id = target.id, path = target.path, line = math.max(first_line(target), 1) }
  show(tab, target.path, target.side, first_line(target), target.file)
  vim.api.nvim_echo({ { ('Comment %d of %d%s'):format(index, #drafts,
    wrapped and (forward and ', back to the first' or ', back to the last') or '') } }, false, {})
end

-- A draft of mine edited (what: what it's on, the float's title), emptied: deleted
local edit = function(tab, review, draft, what)
  local pr = ('%s#%d'):format(review.repo, review.number)
  write(what .. ', my draft', draft.body or '', function(text, done)
    github('github_edit_draft', { draft.id, text }, function(_, err)
      if err then
        notify(pr .. ': draft not ' .. (text == '' and 'deleted: ' or 'saved: ') .. err, vim.log.levels.ERROR)
        return done(false)
      end
      if text == '' then
        for i, d in ipairs(review.drafts) do
          if d == draft then
            table.remove(review.drafts, i)
            break
          end
        end
      else
        draft.body = text
      end
      render(tab)
      reveal(tab)
      notify(pr .. ': ' .. what .. ', draft ' .. (text == '' and 'deleted' or 'saved'))
      done(true)
    end)
  end)
end

-- A new comment, written, in my pending review: on draft's lines (path, side, start, line: see github_draft_comment;
-- file: on the whole file), what it's on the float's title
local post = function(tab, review, head, draft, what)
  local pr = ('%s#%d'):format(review.repo, review.number)
  local start = draft.start ~= vim.NIL and tostring(draft.start) or ''
  write(what, nil, function(text, done)
    github('github_draft_comment', { review.repo, tostring(review.number), head, draft.path, draft.side, start,
      draft.file and '' or tostring(draft.line), text }, function(id, err)
      if err then
        notify(pr .. ': not commented: ' .. err, vim.log.levels.ERROR)
        return done(false)
      end
      draft.id, draft.body = id, text
      table.insert(review.drafts, draft)
      render(tab)
      reveal(tab)
      notify(pr .. ': ' .. what .. ', commented in my pending review')
      done(true)
    end)
  end)
end

-- The diff shown in the current tab, a pull request's (see open): its review, its head, its session; else nil, told
local reviewing = function()
  local tab = vim.api.nvim_get_current_tabpage()
  local review = reviews[tab]
  if not review then return notify('Not a pull request\'s diff (see :Review <number>)', vim.log.levels.WARN) end
  local _, head, session = revisions(tab)
  if not head then return notify('No file of the pull request shown', vim.log.levels.WARN) end
  -- GitHub's path: the file's in the pull request (renamed, its new one; deleted, its old one)
  return tab, review, head, session, session.modified.path or session.original.path
end

-- o: a comment on lines first to last of the pane the cursor's in; a line of a draft of mine (fresh: not asked, a
-- visual selection's), that draft edited
local comment = function(first, last, fresh)
  local tab, review, head, session, path = reviewing()
  if not tab then return end
  local win = vim.api.nvim_get_current_win()
  local side = win == session.modified.winid and 'RIGHT' or win == session.original.winid and 'LEFT' or nil
  if not side then return notify('In either pane of the diff', vim.log.levels.WARN) end
  local draft = not fresh and draft_at(review, path, side, last)
  if draft then first, last = first_line(draft), draft.line end
  local lines = first ~= last and ('%d-%d'):format(first, last) or tostring(last)
  local what = ('%s:%s, %s'):format(vim.fn.fnamemodify(path, ':t'), lines, side == 'LEFT' and 'old code' or 'new code')
  if draft then return edit(tab, review, draft, what) end
  post(tab, review, head,
    { path = path, side = side, line = last, start = first ~= last and first or vim.NIL }, what)
end

-- O: a comment on the whole file shown; my draft on it already, that draft edited
local file_comment = function()
  local tab, review, head, _, path = reviewing()
  if not tab then return end
  local what = vim.fn.fnamemodify(path, ':t') .. ', the whole file'
  for _, draft in ipairs(review.drafts) do
    if draft.file and draft.id and draft.path == path then return edit(tab, review, draft, what) end
  end
  post(tab, review, head, { path = path, side = 'RIGHT', line = 0, start = vim.NIL, file = true }, what)
end

-- My pending review's drafts, marked (out, err: github_pending_review's, fetched as the diff opened, see open)
local mark_drafts = function(tab, out, err)
  local review = reviews[tab]
  if not review then return end
  if err then return notify('My pending review not fetched: ' .. err, vim.log.levels.WARN) end
  local ok, state = pcall(vim.json.decode, out)
  if not ok then return end
  review.drafts = state.drafts or {}
  for _, draft in ipairs(review.drafts) do
    if draft.file then draft.line, draft.start, draft.side = 0, vim.NIL, 'RIGHT' end -- (see first_line)
  end
  render(tab)
  reveal(tab)
end

local M = {}

-- Pull request number of repo (nil: the current directory's, as gh sees it), its diff opened, its review with it
M.open = function(repo, number)
  if not repo then
    local res = vim.system({ 'gh', 'repo', 'view', '--json', 'nameWithOwner', '-q', '.nameWithOwner' }, { text = true })
        :wait()
    repo = vim.trim(res.stdout or '')
    if res.code ~= 0 or repo == '' then return notify('Which repository? (gh repo view failed)', vim.log.levels.ERROR) end
  end
  local review = { repo = repo, number = number, drafts = {} }
  opening = review
  -- Its merge ref's parents diffed (base...head): what CodeDiff pr diffs too, without the ls-remote it starts with (its
  -- patterns matched here, not by the remote: a big repository's every ref sent, seconds of it). Prefetched (deck
  -- does, see deck/prefetch.go), at the head GitHub has (my pending review telling it, its drafts marked once open):
  -- opened at once. Else fetched first; no merge ref (conflicts, say), CodeDiff pr, its head's ref and its base's
  local ref = ('refs/codediff/pull-requests/origin/%d/merge'):format(number)
  local parents = function(on_done)
    vim.system({ 'git', 'rev-parse', ref .. '^1', ref .. '^2' }, { text = true }, function(res)
      vim.schedule(function()
        local base, head = (res.stdout or ''):match('^(%x+)\n(%x+)')
        on_done(res.code == 0 and base, head)
      end)
    end)
  end
  local diff = function(base, head)
    if opening ~= review then return end -- (another opened since)
    if not base then return vim.cmd('CodeDiff pr ' .. number) end
    review.head = head -- (its first file maybe deleted: no head of its own, see revisions)
    vim.cmd(('CodeDiff %s...%s'):format(base, head))
  end
  local fetch = function()
    notify(('Fetching pull request #%d…'):format(number))
    vim.system({ 'git', 'fetch', '--no-tags', '--no-write-fetch-head', 'origin',
      ('+refs/pull/%d/merge:%s'):format(number, ref) }, { text = true }, function(res)
      vim.schedule(function()
        if res.code ~= 0 then return diff(nil) end
        parents(diff)
      end)
    end)
  end
  local prefetched, github_head
  local decide = function()
    if prefetched == nil or github_head == nil then return end
    if prefetched and prefetched.head == github_head then return diff(prefetched.base, prefetched.head) end
    fetch()
  end
  parents(function(base, head)
    prefetched = base and { base = base, head = head } or false
    decide()
  end)
  github('github_pending_review', { repo, tostring(number) }, function(out, err)
    review.pending = { out, err }
    local ok, state = pcall(vim.json.decode, out or '')
    github_head = ok and type(state) == 'table' and type(state.head) == 'string' and state.head or false
    decide()
  end)
end

vim.api.nvim_create_autocmd('User', {
  pattern = 'CodeDiffOpen',
  callback = function(ev)
    local tab = ev.data and ev.data.tabpage
    if not (opening and tab) then return end
    reviews[tab], opening = opening, nil
    local desc = 'Comment (in my pending review), or edit my draft there'
    codediff.set_keymap(tab, 'n', 'o', function() comment(vim.fn.line('.'), vim.fn.line('.'), false) end, { desc = desc })
    codediff.set_keymap(tab, 'x', 'o', function()
      local a, b = vim.fn.line('v'), vim.fn.line('.')
      vim.api.nvim_feedkeys(vim.keycode('<esc>'), 'nx', false)
      comment(math.min(a, b), math.max(a, b), true)
    end, { desc = desc })
    codediff.set_keymap(tab, 'n', 'O', file_comment, { desc = 'Comment on the whole file, or edit my draft on it' })
    codediff.set_keymap(tab, 'n', '<c-n>', function() step(tab, true) end, { desc = 'My next comment' })
    codediff.set_keymap(tab, 'n', '<c-p>', function() step(tab, false) end, { desc = 'My previous comment' })
    local pending = reviews[tab].pending
    mark_drafts(tab, pending[1], pending[2])
  end,
})

-- The diff drawn again (another file selected, say), a pane's file loaded, a window resized: the drafts marked again
vim.api.nvim_create_autocmd('User', {
  pattern = { 'CodeDiffRender', 'CodeDiffVirtualFileLoaded' },
  callback = function(ev)
    local data = ev.data or {}
    local tab = data.tabpage or data.buf and tab_of(data.buf)
    if not (tab and reviews[tab]) then return end
    render(tab)
    vim.schedule(function() reveal(tab) end) -- (once codediff's put the cursor where it does)
  end,
})

-- A pane scrolled, its first line at the top: the rows above it shown too (see reveal), unless scrolled down on
-- purpose (<c-e>, the wheel: the rows above hidden one by one). Checked once the keys typed have all run (a mapping's:
-- <c-u>zz, its zz hiding them again)
local typed = ''
vim.on_key(function(_, key)
  if key and key ~= '' then typed = key end
end, vim.api.nvim_create_namespace('review.typed'))
local down = { [vim.keycode('<c-e>')] = true, [vim.keycode('<ScrollWheelDown>')] = true }
vim.api.nvim_create_autocmd('WinScrolled', {
  callback = function()
    local tab = vim.api.nvim_get_current_tabpage()
    if not reviews[tab] or down[typed] then return end
    vim.schedule(function()
      if reviews[tab] and vim.api.nvim_tabpage_is_valid(tab) and not down[typed] then reveal(tab) end
    end)
  end,
})

vim.api.nvim_create_autocmd({ 'WinResized', 'VimResized' }, {
  callback = function()
    for tab in pairs(reviews) do
      if vim.api.nvim_tabpage_is_valid(tab) then render(tab) end
    end
  end,
})

vim.api.nvim_create_autocmd('User', {
  pattern = 'CodeDiffClose',
  callback = function()
    vim.schedule(function()
      for tab in pairs(reviews) do
        if not vim.api.nvim_tabpage_is_valid(tab) or not codediff.get_session(tab) then reviews[tab] = nil end
      end
    end)
  end,
})

return M
