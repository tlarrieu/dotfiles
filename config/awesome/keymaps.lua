local awful = require('awful')
local helpers = require('helpers')
local gears = require('gears')

local spawner = require('spawner')

local home = os.getenv('HOME')
local dotfiles = string.format('%s/git/dotfiles', home)
-- deck's kitty: an instance of its own, for its options to apply (kitty
-- takes them only starting one): its links (deck's, see markdown.go, and
-- the URLs kitty finds) styled by deck alone, not underlined anew on hover
local deck_kitty = {
  class = 'deck',
  ['instance-group'] = 'deck',
  override = { 'underline_hyperlinks=never', 'url_style=none' },
}
local dev = function()
  local f = io.open(string.format('%s/.project', home), 'r')
  if not f then return home end
  local value = f:read('*a'):gsub('~', home)
  f:close()
  return value
end
local accounting = string.format('%s/git/accounting', home)
local neorg = string.format('%s/.neorg', home)

local super = 'Mod4'
local alt = 'Mod1'
local ctrl = 'Control'
local shift = 'Shift'

local increment = 0.01

local view_tag = function(id) awful.screen.focused().tags[id]:view_only() end

local focus_client = function(direction)
  awful.client.focus.byidx(direction)
  if client.focus then client.focus:raise() end
end

local move_to_screen = function(client, screen)
  client:move_to_screen(screen)
  helpers.create_tag_and_attach_to(client, true)
end

-- [[ Keyboard ]] ==============================================================

local keyboard = {
  clients = {
    spawner.key({ alt }, 'Return', function(client) client.fullscreen = not client.fullscreen end),
    spawner.key({ super }, 'é', spawner.soft_kill),
    spawner.key({ super, shift }, 'é', function(client) client:kill() end),
    spawner.key({ super, ctrl }, 'c', function(client)
      awful.tag.viewprev()
      client:move_to_tag(client.screen.selected_tag)
    end),
    spawner.key({ super, ctrl }, 'r', function(client)
      awful.tag.viewnext()
      client:move_to_tag(client.screen.selected_tag)
    end),
    spawner.key({ super }, 'n', function(client) helpers.create_tag_and_attach_to(client, true) end),
    spawner.key({ super, ctrl }, 'e', function(client) move_to_screen(client, 1) end),
    spawner.key({ super, ctrl }, 'i', function(client) move_to_screen(client, 2) end),
  },

  root = {
    spawner.key({ super }, 'Tab', awful.tag.history.restore),
    spawner.key({ super }, 'c', awful.tag.viewprev),
    spawner.key({ super }, 'r', awful.tag.viewnext),

    spawner.key({ super }, '"', function() view_tag(1) end),
    spawner.key({ super }, '«', function() view_tag(2) end),
    spawner.key({ super }, '»', function() view_tag(3) end),
    spawner.key({ super }, '(', function() view_tag(4) end),
    spawner.key({ super }, ')', function() view_tag(5) end),
    spawner.key({ super }, '@', function() view_tag(6) end),
    spawner.key({ super }, '+', function() view_tag(7) end),
    spawner.key({ super }, '-', function() view_tag(8) end),
    spawner.key({ super }, '/', function() view_tag(9) end),
    spawner.key({ super }, '*', function() view_tag(10) end),
    spawner.key({ super }, 't', function() focus_client(1) end),
    spawner.key({ super, ctrl }, 't', function() awful.client.swap.byidx(1) end),
    spawner.key({ super }, 's', function() focus_client(-1) end),
    spawner.key({ super, ctrl }, 's', function() awful.client.swap.byidx(-1) end),
    spawner.key({ super }, 'd', function() awful.tag.incmwfact(increment) end),
    spawner.key({ super }, 'v', function() awful.tag.incmwfact(-increment) end),
    spawner.key({ super }, 'e', function() awful.screen.focus(1) end),
    spawner.key({ super }, 'i', function() awful.screen.focus(2) end),
    spawner.key({ super, shift }, 'r', awesome.restart),

    -- [[ Togglers ]] ----------------------------------------------------------

    spawner.key({ super, shift }, 't', require('context').toggle),
    spawner.key({ super, shift }, 'Return', spawner.shell(string.format('%s/coloriage/coloriage toggle', dotfiles))),
    spawner.key({ super, ctrl, shift }, 'Return',
      spawner.shell(string.format('cd %s/coloriage && ./coloriage random', dotfiles))),

    -- [[ Applications ]] ------------------------------------------------------

    spawner.key({ super }, '.', {
      app = spawner.terminal('nvim', { class = 'config', directory = dotfiles }),
      props = { class = 'config' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'w', {
      app = spawner.shell('work'),
      props = { class = 'work' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'w', {
      app = spawner.shell('work'),
      props = { class = 'work' },
      signal = spawner.actions.JUMP,
      callback = spawner.shell('work restart'),
    }),
    spawner.key({ super, ctrl }, 'g', {
      app = spawner.shell('email'),
      props = { name = 'neomutt' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'x', {
      app = function()
        return spawner.terminal('nvim', {
          class = 'dev',
          directory = dev(),
        })
      end,
      props = { class = 'dev' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'x', {
      app = spawner.shell('notebooklm'),
      props = { instance = 'notebooklm.google.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'a', {
      app = spawner.shell('github'),
      props = { instance = 'github.com__pulls' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'à', {
      app = spawner.shell('slack-or-whatsapp'),
      props = { any_of = { { instance = 'app.slack.com' }, { instance = 'web.whatsapp.com' } } },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'b', {
      app = 'meet',
      props = { instance = 'meet' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'b', {
      app = 'meet.new',
      props = { instance = 'meet' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'd', {
      app = spawner.shell('documentation'),
      props = { instance = 'documentation' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, ctrl }, 'a', {
      app = spawner.shell('linear'),
      props = { instance = 'linear.app' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'c', {
      app = spawner.shell('calendar'),
      props = { instance = 'calendar.google.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'g', {
      app = spawner.shell('gmail'),
      props = { instance = 'www.gmail.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'è', {
      app = spawner.terminal(string.format('nvim %s/postgres.sql', home), { class = 'postgres' }),
      props = { class = 'postgres' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super }, ',', {
      app = spawner.terminal(string.format('nvim %s/.scratchpad.md', home), { class = 'scratchpad' }),
      props = { class = 'scratchpad' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super, shift }, ',', {
      app = spawner.shell('excalidraw'),
      props = { instance = 'www.excalidraw.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'e', {
      app = spawner.shell('metabase'),
      props = { instance = 'metabase' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, 'i', {
      app = function()
        return spawner.terminal(
          string.format('nvim %s/index.norg', require('context').get()),
          { class = 'wiki', directory = neorg }
        )
      end,
      props = { class = 'wiki' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super, shift }, 'a', {
      app = spawner.terminal('ft edit', { class = 'accounting', directory = accounting }),
      props = { class = 'accounting' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super, shift }, '.', {
      app = spawner.terminal('newsboat', { class = 'newsboat' }),
      props = { class = 'newsboat' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super }, '$', {
      app = spawner.terminal(nil, { class = 'quake' }),
      props = { class = 'quake' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super, shift }, 'h', {
      app = spawner.terminal('watch monitor', { class = 'monitor' }),
      props = { class = 'monitor' },
      signal = spawner.actions.MOVE,
    }),

    spawner.key({ super }, 'l', 'rofi-layouts'),
    spawner.key({ super }, ' ', spawner.shell('~/scripts/rofi-main')),
    spawner.key({ alt }, ' ', 'rofi-search'),
    spawner.key({ super, shift }, 'Tab', 'rofi-keyboard'),
    spawner.key({ super, ctrl }, 'Tab', 'rofi-monitors'),
    spawner.key({}, 'F12', 'rofi-wifi'),
    spawner.key({ super }, 'k', 'rofi-emojis'),
    spawner.key({ super }, 'f', 'rofi-nerdfont'),
    spawner.key({ super, shift }, 'Escape', 'rofi-bluetooth'),
    spawner.key({ super }, 'Escape', 'rofi-pass'),
    spawner.key({ super }, 'q', 'rofi-power'),
    -- What needs me, most urgent first (deck's focus view, u): deck brought
    -- here on the top one, its details open; deck focused already: on the
    -- one after the row selected, around (SIGUSR1, SIGUSR2: see watchNext
    -- in deck/next.go)
    awful.key({ super }, 'u', function()
      local deck = spawner.find({ class = 'deck' })
      if not deck then
        spawner.spawn(spawner.terminal(string.format('%s/deck/deck --next', dotfiles), deck_kitty))
        return
      end
      local focused = deck == client.focus and deck.screen == mouse.screen
      deck:emit_signal('client::custom', spawner.actions.MOVE)

      local f = io.open(string.format('%s/deck.pid', os.getenv('XDG_RUNTIME_DIR') or '/tmp'), 'r')
      if not f then return end
      local pid = tonumber(f:read('*l'))
      f:close()
      if not pid then return end
      local comm = io.open(string.format('/proc/%d/comm', pid), 'r')
      if not comm then return end
      local name = comm:read('*l')
      comm:close()
      if name ~= 'deck' then return end

      if pid then awesome.kill(pid, awesome.unix_signal[focused and 'SIGUSR2' or 'SIGUSR1']) end
    end),
    -- deck (~/git/dotfiles/deck): agents, local work and pull requests, live.
    -- It keeps running: hidden when focused (see immortal in rules.lua),
    -- brought here otherwise
    spawner.key({ ctrl }, ' ', {
      app = spawner.terminal(string.format('%s/deck/deck', dotfiles), deck_kitty),
      props = { class = 'deck' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super }, 'Return', spawner.shell('rofi-theme')),

    spawner.key({ super, ctrl }, 'b', {
      app = 'browser-with-context',
      props = { class = 'Chromium', role = 'browser' },
      signal = spawner.actions.JUMP,
    }),

    spawner.key({ super, shift }, 'u', {
      app = spawner.terminal('pulsemixer', { class = 'mixer' }),
      props = { class = 'mixer' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super, shift }, 's', 'mpc-library'),
    spawner.key({ super, ctrl, shift }, 's', 'mpc-playlist'),
    spawner.key({ super }, 'm', {
      app = 'music',
      props = { instance = 'music.youtube.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({ super }, 'y', {
      app = 'youtube',
      props = { instance = 'www.youtube.com' },
      signal = spawner.actions.JUMP,
    }),
    spawner.key({}, 'XF86AudioPause', 'mpc toggle'),
    spawner.key({}, 'XF86AudioPlay', 'mpc toggle'),
    spawner.key({}, 'XF86AudioNext', 'mpc next'),
    spawner.key({}, 'XF86AudioPrev', 'mpc prev'),
    spawner.key({ super }, 'BackSpace', 'mpc toggle'),
    spawner.key({ super }, 'o', {
      app = spawner.terminal('vifm', { class = 'vifm' }),
      props = { class = 'vifm' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super, shift }, 'o', 'thunar'),
    spawner.key({ super, shift }, 'q', 'wallpaper'),
    spawner.key({ super }, 'h', {
      app = spawner.terminal('gtgf', { class = 'gtgf' }),
      props = { class = 'gtgf' },
      signal = spawner.actions.MOVE,
    }),
    spawner.key({ super }, '%', spawner.terminal('ytdl', { class = 'download' })),
    spawner.key({ super }, 'ç', spawner.shell('open (xsel --clipboard -o)')),
    spawner.key({ super }, "'", spawner.terminal()),
    spawner.key({ super, shift }, "'", spawner.terminal(nil, { class = 'kitty-light' })),
    spawner.key({ super }, 'p', 'screenshot.sh gui'),
    spawner.key({ super, shift }, 'p', 'screenshot.sh screen')
  }
}

-- [[ Mouse ]] =================================================================

local mouse = {
  clients = {
    spawner.button({}, 1, function(client)
      client:emit_signal('request::activate', 'mouse_click', { raise = true })
    end),
    spawner.button({ super }, 1, function(client)
      client:emit_signal('request::activate', 'mouse_click', { raise = true })
      awful.mouse.client.move(client)
    end),
    spawner.button({ super }, 4, function(_)
      spawner.grab_mouse_until_released()
      awful.tag.viewnext()
    end),
    spawner.button({ super }, 5, function(_)
      spawner.grab_mouse_until_released()
      awful.tag.viewprev()
    end)
  },

  root = {
    spawner.button({ super }, 4, awful.tag.viewnext),
    spawner.button({ super }, 5, awful.tag.viewprev),
  }
}

return {
  config = function()
    root.keys(keyboard.root)
    root.buttons(mouse.root)

    awful.rules.rules = gears.table.join(awful.rules.rules, {
      {
        rule = {},
        properties = { keys = keyboard.clients, buttons = mouse.clients }
      }
    })
  end
}
