-- Service status: the incidents open at GitHub's and Linear's (see deck track
-- service-status), those touching what I rely on. Left click: the gravest
-- one's page
-- Panel widget, see panel.lua: returns { widget, update }

return require('widgets.counter').make({
  script = 'service-status',
  signal = 'service-status::changed',
  app = 'status',
  icon = '󰧠',
  icon_size = 16,
  title = 'Service status',
  service = 'a status page',
  poll = { idle = 300 },

  describe = function(count)
    return count == 0 and 'No incident' or ('%d incident%s'):format(count, count > 1 and 's' or '')
  end,

  render = function(records, colors)
    local names, lines, serious = {}, {}, false
    for _, incident in ipairs(records) do
      if not names[incident.service] then
        names[incident.service] = true
        table.insert(names, incident.service)
      end
      serious = serious or incident.impact == 'major' or incident.impact == 'critical'
      local parts = incident.parts ~= '-' and (' (%s)'):format(incident.parts) or ''
      table.insert(lines, ('%s, since %s: %s%s'):format(
        incident.service, os.date('%H:%M', tonumber(incident.since)), incident.title, parts))
    end
    return {
      color = serious and colors.red.base or colors.yellow.base,
      count = #records,
      text = table.concat(names, ', '),
      hover = table.concat(lines, '\n'),
      url = records[1] and records[1].url,
    }
  end,
})
