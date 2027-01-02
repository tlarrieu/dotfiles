--- Power gauges (battery, earbuds…), a hexagon as full as they are, fed by upower
--- Panel widget factory: require('widgets.gauge').make(icon, device_pattern)
--- returns a PanelWidget. A single `upower --monitor` serves all the gauges.

local awful = require('awful')
local beautiful = require('beautiful')
local wibox = require('wibox')
local glyph = require('widgets.glyph')

---@class Gauge: PanelWidget
---@field pattern string upower device path fragment (battery_, headset_…)

---@type Gauge[]
local gauges = {}

---@type integer|string? Pid of the shared monitor (an error string if it failed)
local monitor_pid = nil

-- Repaint the gauges whose device upower reports a change for
local start_monitor = function()
  monitor_pid = awful.spawn.with_line_callback('upower --monitor', {
    ---@param line string
    stdout = function(line)
      for _, gauge in ipairs(gauges) do
        if line:find(gauge.pattern, 1, true) then gauge.update() end
      end
    end,
  })

  awesome.connect_signal('exit', function()
    if type(monitor_pid) == 'number' then awesome.kill(monitor_pid, awesome.unix_signal.SIGTERM) end
  end)
end

local M = {}

-- A gauge for the first upower device matching `device_pattern`, hidden when
-- there's none (or it reports no percentage)
---@param icon string Glyph shown before the hexagon
---@param device_pattern string upower device path fragment (battery_, headset_…)
---@return Gauge
M.make = function(icon, device_pattern)
  local device, level = glyph.make(), glyph.make()
  ---@type Widget
  local text = wibox.widget({ valign = 'center', widget = wibox.widget.textbox })

  ---@type Widget
  local widget = wibox.widget({
    { device, level, text, spacing = 5, layout = wibox.layout.fixed.horizontal },
    left = 6,
    right = 6,
    visible = false,
    layout = wibox.container.margin
  })

  local shell_cmd = ([[
    upower --enumerate |
      grep %s -m 1 |
      xargs upower -i |
      awk '/percentage/ { print $2 }' |
      tr -d %%
  ]]):format(device_pattern)

  ---@type SpawnCallback
  local paint = function(out)
    local value = tonumber(out)

    if not value then
      widget.visible = false
      return
    end

    value = math.floor(value + 0.5)
    local colors = beautiful.colors
    local color = value <= 10 and colors.red.base
        or value <= 20 and colors.yellow.base
        or colors.fg.base
    for box, shown in pairs({ [device] = icon, [level] = glyph.progress(value) }) do
      glyph.set(box, ('<span font="%s 16" color="%s">%s</span>'):format(beautiful.icon_font, color, shown))
    end
    text.markup = ('<span color="%s">%d%%</span>'):format(color, value)
    widget.visible = true
  end

  ---@type Gauge
  local gauge = {
    widget = widget,
    update = function() awful.spawn.easy_async_with_shell(shell_cmd, paint) end,
    pattern = device_pattern,
  }

  table.insert(gauges, gauge)
  if not monitor_pid then start_monitor() end

  return gauge
end

return M
