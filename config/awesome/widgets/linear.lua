-- Linear: the tickets assigned to me calling for a look, urgent or due
-- within two days (overdue: worse; see deck track linear-issues); deck lists
-- them all
-- Panel widget, see panel.lua: returns { widget, update }

local soon = 2 * 24 * 3600

---@param due string YYYY-MM-DD, or - for none
---@return integer? seconds left until it, its day's start (as deck counts: nil, no due date)
local function left(due)
  local y, m, d = due:match('^(%d+)-(%d+)-(%d+)$')
  if not y then return nil end
  return os.time({ year = tonumber(y), month = tonumber(m), day = tonumber(d), hour = 0 }) - os.time()
end

return require('widgets.counter').make({
  script = 'linear-issues',
  signal = 'linear::changed',
  app = 'linear',
  icon = '',
  icon_size = 17,
  title = 'Linear',
  service = 'Linear',
  -- Signed out (exit 2): a red !, signing in again is up to me (mcp-portal login)
  poll = { idle = 300 },

  describe = function(count)
    return count == 0 and 'No ticket urgent nor due soon'
        or ('%d ticket%s urgent or due soon'):format(count, count > 1 and 's' or '')
  end,

  render = function(records, colors)
    local count, worse = 0, false
    for _, ticket in ipairs(records) do
      local due = left(ticket.due)
      if ticket.assignee == 'none' then -- no one's sub-issue: not mine to count
      elseif ticket.priority == '1' or (due and due < soon) then
        count = count + 1
        worse = worse or ticket.priority == '1' or due < 0
      end
    end
    return { color = worse and colors.red.base or colors.yellow.base, count = count }
  end,
})
