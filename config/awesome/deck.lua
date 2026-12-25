-- deck (~/git/dotfiles/deck): its window brought here, on what's asked of it

local awful = require('awful')
local spawner = require('spawner')

local M = {}

-- Its kitty: an instance of its own, for its options to apply (kitty
-- takes them only starting one): its links (deck's, see markdown.go, and
-- the URLs kitty finds) styled by deck alone, not underlined anew on hover
M.kitty = {
  class = 'deck',
  ['instance-group'] = 'deck',
  override = { 'underline_hyperlinks=never', 'url_style=none' },
}

-- Its pid, as it tells it (see pidFile in deck/next.go), nil when it's gone
local pid = function()
  local f = io.open(string.format('%s/deck.pid', os.getenv('XDG_RUNTIME_DIR') or '/tmp'), 'r')
  if not f then return end
  local value = tonumber(f:read('*l'))
  f:close()
  if not value then return end
  local comm = io.open(string.format('/proc/%d/comm', value), 'r')
  if not comm then return end
  local name = comm:read('*l')
  comm:close()
  return name == 'deck' and value or nil
end

-- host: the window `beside` (a rule, as spawner.find takes it) is on, its
-- tag with it; nil: none of it, deck brought here instead
local host = function(beside)
  local c = beside and spawner.find(beside)
  if not c then return end
  local tags = c:tags()
  if #tags == 0 then return end
  return c, tags
end

-- deck brought here (on a tag of its own: tiled, it would share this one),
-- then sent SIGUSR1 (`again`, when it's focused here
-- already); not running: started, as `command`. `beside`: to that window's
-- tag and screen rather than here (the finances dashboard's, say)
local bring = function(command, again, beside)
  local deck = spawner.find({ class = 'deck' })
  local with, tags = host(beside)
  if not deck then
    local start = spawner.terminal(command, M.kitty)
    if not tags then return spawner.spawn(start) end
    awful.spawn(start, {}, function(c) -- (after its rules: off the tag they gave it)
      c:move_to_screen(with.screen)
      c:tags(tags)
      c:jump_to()
    end)
    return
  end
  local focused = deck == client.focus and deck.screen == (with and with.screen or mouse.screen)
  if tags then
    deck:move_to_screen(with.screen)
    deck:tags(tags)
    awful.screen.focus(with.screen)
    deck:jump_to()
  else
    deck:emit_signal('client::custom', spawner.actions.JUMP)
  end
  local to = pid()
  if to then awesome.kill(to, awesome.unix_signal[focused and again or 'SIGUSR1']) end
end

-- What needs me, most urgent first; focused already: the one after the row
-- selected, around (see watchNext in deck/next.go)
M.next = function() bring('deck --next', 'SIGUSR2') end

-- The agent it's told to show (see Show in deck/agents/show.go)
M.show = function() bring('deck') end

-- The project at `dir`: the agent there, started if there's none (see
-- deck/project.go); focused already: the next one there. Left for deck to
-- take, as Show does. `beside`: the window deck joins, its tag (see bring)
M.project = function(dir, beside)
  local run = string.format('%s/deck', os.getenv('XDG_RUNTIME_DIR') or '/tmp')
  os.execute(string.format("mkdir -p -m 700 '%s'", run))
  local f = io.open(run .. '/show', 'w')
  if not f then return end
  local c = client.focus
  local again = c and c.class == 'deck' and (beside ~= nil or c.screen == mouse.screen)
  f:write(dir, '\n', again and 'next\n' or '')
  f:close()
  bring('deck', nil, beside)
end

return M
