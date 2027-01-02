--- Claude's usage limits, the account's: its session's (five hours) and its
--- week's, a hexagon filling up each. Kept by deck as its agents and the
--- terminals' status lines tell them (see deck/agents/limits.go in the
--- dotfiles): none running, the last told. Hidden until some are.
--- Panel widget, see panel.lua: returns { widget, update }

local awful = require('awful')
local beautiful = require('beautiful')
local wibox = require('wibox')
local gears = require('gears')
local glyph = require('widgets.glyph')
local records = require('records')

local file = (os.getenv('XDG_STATE_HOME') or os.getenv('HOME') .. '/.local/state') .. '/deck/limits.tsv'

-- Seconds after which what was told is faded: used elsewhere since, maybe
local stale_after = 3600

-- By sixths used (as deck's progress: see deck/glyphs/numbers.go)
local hexagons = { '󰋙', '󰫃', '󰫄', '󰫅', '󰫆', '󰫇', '󰫈' }

-- Some used shows, and full is all used only
---@param pct integer
---@return string
local hexagon = function(pct)
  local sixths = math.floor((pct * 6 + 50) / 100)
  if pct >= 100 then
    sixths = 6
  elseif pct > 0 then
    sixths = math.min(math.max(sixths, 1), 5)
  end
  return hexagons[sixths + 1]
end

---@class LimitGauge
---@field name string Its name on hover
---@field key string Its field in deck's file
---@field icon Widget
---@field text Widget
---@field widget Widget

---@param name string
---@param key string
---@return LimitGauge
local make = function(name, key)
  local icon, text = glyph.make(), wibox.widget({ valign = 'center', widget = wibox.widget.textbox })
  return {
    name = name,
    key = key,
    icon = icon,
    text = text,
    widget = wibox.widget({ icon, text, spacing = 5, layout = wibox.layout.fixed.horizontal }),
  }
end

---@type LimitGauge[]
local gauges = { make('Session', 'session'), make('Week', 'week') }

---@type Widget
local label = wibox.widget({ gauges[1].widget, gauges[2].widget, spacing = 10, layout = wibox.layout.fixed.horizontal })
---@type Widget
local separator = wibox.widget({ widget = wibox.widget.textbox })
---@type Widget
local widget = wibox.widget({
  label,
  { separator, left = 10, right = 10, layout = wibox.container.margin },
  visible = false,
  layout = wibox.layout.fixed.horizontal,
})

---@type Tooltip
local tooltip = awful.tooltip({ margin_leftright = 12, margin_topbottom = 12 })
tooltip:add_to_object(label)

-- When, its day too unless it's today: 15:10, Jan 04 09:00
---@param at integer Epoch seconds
---@return string
local clock = function(at)
  local today = os.date('%F', at) == os.date('%F')
  return tostring(os.date(today and '%H:%M' or '%b %d %H:%M', at))
end

---@type fun()
local update = function()
  local handle = io.open(file)
  local told = handle and records.parse(handle:read('*a'))[1]
  if handle then handle:close() end
  widget.visible = told ~= nil
  if not told then return end

  local colors = beautiful.colors
  local now, at = os.time(), tonumber(told.at) or 0
  local stale = now - at > stale_after
  local hover = {}

  for _, gauge in ipairs(gauges) do
    local pct, resets = tonumber(told[gauge.key]) or 0, tonumber(told[gauge.key .. '_resets']) or 0
    -- Its window over: afresh, whatever was used of it
    local over = resets > 0 and resets <= now
    if over then pct = 0 end

    -- Stale, a high one still tells: it only goes up until it resets
    local color = pct >= 90 and colors.red.base
        or pct >= 75 and colors.yellow.base
        or stale and colors.fg.dimmer
        or colors.fg.dim
    glyph.set(gauge.icon, ('<span font="%s 16" color="%s">%s</span>'):format(beautiful.icon_font, color, hexagon(pct)))
    gauge.text.markup = ('<span color="%s">%d%%</span>'):format(color, pct)

    table.insert(hover, ('%s: %d%% used%s'):format(gauge.name, pct,
      over and ', reset ' .. clock(resets) or resets > 0 and ', resets ' .. clock(resets) or ''))
  end

  table.insert(hover, 'Told ' .. clock(at))
  tooltip.text = table.concat(hover, '\n')
  separator.markup = ('<span color="%s">•</span>'):format(colors.fg.dimmer)
end

awesome.connect_signal('limits::update', update)
gears.timer({ timeout = 60, autostart = true, callback = update }) -- resets, and what's gone stale

---@type PanelWidget
return { widget = widget, update = update }
