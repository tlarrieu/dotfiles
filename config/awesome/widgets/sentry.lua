-- Sentry: the issues of the view followed calling for a look, new, regressed
-- or escalating (see deck track sentry-issues), mine or no one's (as deck
-- counts them: my teams' and others' wait for their owners); deck lists them
-- all
-- Panel widget, see panel.lua: returns { widget, update }

---@type table<string, boolean>
local hot = { new = true, regressed = true, escalating = true }

return require('widgets.counter').make({
  script = 'sentry-issues',
  signal = 'sentry::changed',
  app = 'sentry',
  icon = '',
  icon_size = 17,
  title = 'Sentry',
  service = 'Sentry',
  quiet_when_unwatched = true, -- no view followed: nothing to say (sentry-issues notified once)
  poll = { idle = 300 },

  describe = function(count)
    return count == 0 and 'No new, regressed nor escalating issue'
        or ('%d issue%s new, regressed or escalating'):format(count, count > 1 and 's' or '')
  end,

  render = function(records, colors)
    local count, worse = 0, false
    for _, issue in ipairs(records) do
      if hot[issue.substatus] and (issue.assignee == 'me' or issue.assignee == '-') then
        count = count + 1
        worse = worse or issue.substatus ~= 'new'
      end
    end
    return { color = worse and colors.red.base or colors.yellow.base, count = count }
  end,
})
