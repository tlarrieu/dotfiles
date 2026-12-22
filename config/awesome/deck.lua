-- deck (~/git/dotfiles/deck): its window brought here, on what's asked of it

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

-- deck brought here, then sent SIGUSR1 (`again`, when it's focused here
-- already); not running: started, as `command`
local bring = function(command, again)
  local deck = spawner.find({ class = 'deck' })
  if not deck then
    spawner.spawn(spawner.terminal(command, M.kitty))
    return
  end
  local focused = deck == client.focus and deck.screen == mouse.screen
  deck:emit_signal('client::custom', spawner.actions.MOVE)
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
-- take, as Show does
M.project = function(dir)
  local run = string.format('%s/deck', os.getenv('XDG_RUNTIME_DIR') or '/tmp')
  os.execute(string.format("mkdir -p -m 700 '%s'", run))
  local f = io.open(run .. '/show', 'w')
  if not f then return end
  local c = client.focus
  f:write(dir, '\n', c and c.class == 'deck' and c.screen == mouse.screen and 'next\n' or '')
  f:close()
  bring('deck')
end

return M
