local awful = require('awful')
local beautiful = require('beautiful')

local helpers = require('helpers')
local icons = require('icons')
local spawner = require('spawner')

-- [[ Focus ]] -----------------------------------------------------------------

client.connect_signal('focus', function(client)
  client.border_color = beautiful.border_focus
  -- Never leave the focused client behind another one (e.g. floating ones after a restart)
  client:raise()
end)
client.connect_signal('unfocus', function(client) client.border_color = beautiful.border_normal end)

client.connect_signal('request::activate', function(client, context)
  local skip = context == 'mouse_click' or
      context == 'ewmh' or
      context == 'autofocus.check_focus'

  if skip then return end

  helpers.center_mouse_in_client(client)
end)

-- [[ Dynamic tag names ]] -----------------------------------------------------

local update_icon = function(tag)
  local xs = {}
  for _, client in ipairs(tag:clients()) do xs[icons.fetch(client)] = true end

  local ys = {}
  for k in pairs(xs) do table.insert(ys, k) end

  tag.name = require('glyphs').number(tag.index) .. ' ' .. table.concat(ys, ' ') .. ' '
end

local handle = function(object)
  if type(object) == 'tag' then return update_icon(object) end
  if type(object) == 'client' then for _, tag in ipairs(object.screen.tags) do update_icon(tag) end end
end

local client_signals = {
  'property::name',
  'property::class',
  'property::instance',
  'unmanage',
  'manage',
  'focus'
}

for _, signal in ipairs(client_signals) do client.connect_signal(signal, handle) end

client.connect_signal('property::minimized', function(client)
  if client.name == 'meet.google.com is sharing a window.' then return end
  client.minimized = false
end)

awful.screen.connect_for_each_screen(function(screen)
  for _, signal in ipairs({ 'tagged', 'untagged' }) do
    awful.tag.attached_connect_signal(screen, signal, handle)
  end
  awful.tag.attached_connect_signal(screen, 'property::urgent', function(tag)
    tag:view_only()
  end)

  require('panel').init(screen)
end)

-- [[ deck ]] -------------------------------------------------------------------

-- deck titles its window by what it shows (~/git/dotfiles/deck, title.go): its list alone (deck), small (its
-- height_scale); its details too (deck · details), a floating window's usual height; a diff (deck · code: its Code,
-- Pending tabs), large; anything else, neovim reviewing (deck · review, then neovim's own title), large too. Brought
-- here meanwhile (see client::custom): its size kept
local deck_sizes = {
  ['deck'] = 'small',
  ['deck · details'] = 'regular',
  ['deck · code'] = 'large',
}

local resize_deck = function(c)
  if c.deck_size == 'large' then
    helpers.resize_large_and_center(c)
  elseif c.deck_size == 'regular' then
    helpers.resize_and_center(c, 1)
  else
    helpers.resize_and_center(c)
  end
end

client.connect_signal('client::custom', function(client, action)
  if action == spawner.actions.MOVE then
    client:move_to_screen(mouse.screen)
    if client.class == 'deck' and client.deck_size then
      resize_deck(client)
    elseif client.floating then
      helpers.resize_and_center(client)
    end
    if #client:tags() == 0 or client.screen ~= mouse.screen then
      helpers.create_tag_and_attach_to(client)
    else
      local tag = mouse.screen.selected_tag or helpers.create_tag(mouse.screen)
      client:tags({ tag })
    end
  elseif action == spawner.actions.JUMP then
    if #client:tags() == 0 or client.screen ~= mouse.screen then
      helpers.create_tag_and_attach_to(client)
    end
  else
    return
  end

  client:jump_to()
  client:emit_signal('request::activate')
end)

-- [[ Claude ]] ----------------------------------------------------------------

-- An agent window going away (closed by hand, or once the agent stopped)
-- leaves its worktree behind: drop it once its processes exited
client.connect_signal('unmanage', function(c)
  if c.instance ~= 'agent' then return end
  awful.spawn({ os.getenv('HOME') .. '/bin/deck', 'agent', 'sweep', '--wait', '10' })
end)

-- deck's window sized by its title (see above)
client.connect_signal('property::name', function(c)
  if c.class ~= 'deck' or not c.name then return end
  local size = deck_sizes[c.name] or 'large'
  -- (kitty's own title first, until deck's: not a review)
  if c.deck_size == size or c.deck_size == nil and size == 'large' then return end
  c.deck_size = size
  resize_deck(c)
end)
