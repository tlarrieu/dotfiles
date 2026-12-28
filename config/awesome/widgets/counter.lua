--- Panel counters fed by a tracker (deck track review-queue, merge-queue,
--- sentry-issues…): an icon and a count (a red ! when the tracker has no
--- repository to watch, its complaint on hover), right click refreshing
--- (and telling how it went). Hidden while there's nothing to count.
--- Panel widget factory: require('widgets.counter').make(options) returns a
--- PanelWidget.

local awful = require('awful')
local beautiful = require('beautiful')
local wibox = require('wibox')
local gears = require('gears')
local records = require('records')
local glyph = require('widgets.glyph')

local deck = os.getenv('HOME') .. '/bin/deck'

---@class CounterView What a counter shows of its tracker's records
---@field color string #rrggbb
---@field count integer
---@field text? string Shown instead of the count
---@field hover? string Told on hover
---@field url? string Opened on left click
---@field busy? boolean Poll at CounterOptions.poll.busy
---@field partial? string[] The tracker's arguments for a busy poll, when only some records need another look (a full one still every CounterOptions.poll.idle)

---@class CounterOptions
---@field script string The tracker, deck track's (with --cached, it prints its cache)
---@field signal string What the tracker emits once it refreshed
---@field app string Notifications app name
---@field icon string Glyph
---@field icon_size integer Points
---@field title string Notification title, as in "<title> refreshed"
---@field service? string What the tracker asks, as in "Could not reach <service>" (GitHub)
---@field describe fun(count: integer): string A refresh's notification text
---@field render fun(records: Record[], colors: table): CounterView
---@field poll? { idle: integer, busy?: integer } Seconds between refreshes (none: another counter polls the tracker), paused while it isn't set up (exit 2)
---@field quiet_when_unwatched? boolean Hide rather than show a red ! when the tracker has no repository to watch

local M = {}

---@param options CounterOptions
---@return PanelWidget
M.make = function(options)
  local command = { deck, 'track', options.script } -- (its tracker: deck track <script>)

  ---@type Widget
  local icon = glyph.make()
  ---@type Widget
  local count = wibox.widget({ valign = 'center', widget = wibox.widget.textbox })
  -- Icon and count in their own textboxes, both centered: sharing one line would
  -- sit the count on the bigger glyph's baseline
  ---@type Widget
  local label = wibox.widget({ icon, count, spacing = 5, layout = wibox.layout.fixed.horizontal })
  ---@type Widget
  local separator = wibox.widget({ widget = wibox.widget.textbox })
  ---@type Widget
  local widget = wibox.widget({
    label,
    { separator, left = 10, right = 10, layout = wibox.container.margin },
    visible = false,
    layout = wibox.layout.fixed.horizontal,
  })

  -- On hover: the view's words, or the tracker's complaint while it has no repository to watch
  ---@type Tooltip
  local tooltip = awful.tooltip({ margin_leftright = 12, margin_topbottom = 12 })
  local hovering = false
  ---@param words string?
  local hover = function(words)
    if words then tooltip.text = words end
    if words and not hovering then tooltip:add_to_object(label) end
    if hovering and not words then tooltip:remove_from_object(label) end
    hovering = words ~= nil
  end
  ---@type string?
  local url

  ---@param color string #rrggbb
  ---@param text string
  local paint = function(color, text)
    glyph.set(icon, ('<span font="%s %d" color="%s">%s</span>'):format(
      beautiful.icon_font, options.icon_size, color, options.icon))
    count.markup = ('<span color="%s">%s</span>'):format(color, text)
  end

  -- The tracker's complaint, without its name
  ---@param err string
  ---@return string
  local complaint = function(err)
    local prefix = options.script:gsub('%p', '%%%0') .. ': '
    return (err:gsub('^' .. prefix, ''):gsub('%s+$', ''))
  end

  ---@type Timer?
  local poller
  ---@type string[]?, number
  local partial, full_at = nil, -math.huge

  ---@type SpawnCallback
  local render = function(out, err, _, code)
    local colors = beautiful.colors
    separator.markup = ('<span color="%s">•</span>'):format(colors.fg.dimmer)

    -- No repository to watch (exit 2): say so, rather than look all clear
    -- Nor polling it meanwhile: the --cached reloads tell once it's set up
    if code == 2 then
      if poller and poller.started then poller:stop() end
      widget.visible = not options.quiet_when_unwatched
      paint(colors.red.base, '!')
      hover(complaint(err))
      url = nil
      return
    end
    if poller and not poller.started then poller:start() end

    local view = options.render(records.parse(out), colors)
    paint(view.color, view.text or tostring(view.count))
    widget.visible = view.count > 0
    hover(view.count > 0 and view.hover or nil)
    url = view.url
    partial = view.busy and view.partial or nil

    local poll = options.poll
    if poller and poll and poll.busy then
      local interval = view.busy and poll.busy or poll.idle
      if poller.timeout ~= interval then
        poller.timeout = interval
        poller:again()
      end
    end
  end

  -- Repaint from the cache, without calling GitHub (or the service)
  ---@type fun()
  local reload = function() awful.spawn.easy_async(gears.table.join(command, { '--cached' }), render) end

  -- Tell how a clicked refresh went, so we know GitHub (or the service) was actually asked
  ---@type SpawnCallback
  local report = function(out, err, _, code)
    local naughty = require('naughty')
    local counted = options.render(records.parse(out), beautiful.colors).count
    if code == 0 then
      naughty.notify({ app_name = options.app, title = options.title .. ' refreshed', text = options.describe(counted) })
    else
      naughty.notify({
        app_name = options.app,
        preset = naughty.config.presets.critical,
        title = options.title .. ' not refreshed',
        text = code == 2 and complaint(err)
            or ('Could not reach %s, showing the last known state (%d)'):format(options.service or 'GitHub', counted),
      })
    end
  end

  label:buttons(gears.table.join(
    awful.button({}, 1, function() if url then awful.spawn({ 'browser-kiosk', url }, false) end end),
    awful.button({}, 3, function() awful.spawn.easy_async(command, report) end)
  ))

  -- The tracker signals each refresh, whoever asked for it
  awesome.connect_signal(options.signal, reload)
  if options.poll then
    poller = gears.timer({
      timeout = options.poll.idle,
      autostart = true,
      call_now = true,
      callback = function()
        local args = gears.table.clone(command, false)
        if partial and os.time() - full_at < options.poll.idle then
          gears.table.merge(args, partial)
        else
          full_at = os.time()
        end
        awful.spawn.easy_async(args, function() end)
      end,
    })
  end
  gears.timer({ timeout = 60, autostart = true, callback = reload }) -- keep ages (and colors) current

  return { widget = widget, update = reload }
end

return M
