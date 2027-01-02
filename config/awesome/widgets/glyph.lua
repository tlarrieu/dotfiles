--- A Nerd Font glyph in a textbox of its own, with a pixel of room on each
--- side: its antialiasing spills out of its cell, where awesome doesn't erase
--- it once the glyph moves or hides, leaving slivers in the panel.

local wibox = require('wibox')

local M = {}

---@return Widget
M.make = function() return wibox.widget({ halign = 'center', valign = 'center', widget = wibox.widget.textbox }) end

---@param box Widget
---@param markup string
M.set = function(box, markup)
  if box.markup == markup then return end
  box.markup = markup
  box.forced_width = box:get_preferred_size(screen.primary) + 2
end

-- A hexagon by sixths done (as deck's progress: see deck/glyphs/numbers.go)
local hexagons = { '󰋙', '󰫃', '󰫄', '󰫅', '󰫆', '󰫇', '󰫈' }

-- A percentage as a hexagon filling up: some done shows, and full is all done only
---@param pct number
---@return string
M.progress = function(pct)
  local sixths = math.floor((pct * 6 + 50) / 100)
  if pct >= 100 then
    sixths = 6
  elseif pct > 0 then
    sixths = math.min(math.max(sixths, 1), 5)
  end
  return hexagons[sixths + 1]
end

return M
