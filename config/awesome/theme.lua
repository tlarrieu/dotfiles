local beautiful = require('beautiful')
local naughty = require('naughty')

-- Our presets in naughty's mapping, by app name: a theme switch gives them new colors, in place
local presets = {}

-- Deck's notifications, by app name (see deck/agents, deck/track), stay as long as they take to read (see reading_time in
-- notifications.lua): more to read than most. Not its critical ones, which stay until dismissed
for _, appname in ipairs({
  'agents', 'agents.spawn.started', 'agents.spawn.launched', 'agents.spawn.failed',
  'github', 'linear', 'local-work', 'merge-queue', 'reviews', 'sentry', 'status',
}) do
  for _, urgency in ipairs({ 'low', 'normal' }) do
    table.insert(require('naughty.dbus').config.mapping,
      { { appname = appname, urgency = urgency }, { timed_by_length = true } })
  end
end

return {
  config = function()
    local colors = loadfile(os.getenv('HOME') .. '/.config/awesome/colors/' .. require('mode').current() .. '.lua')()

    local theme = {}

    theme.colors = colors
    theme.useless_gap = 3

    local font_name = 'CaskaydiaCove Nerd Font'
    theme.font = ('%s 11'):format(font_name)
    theme.taglist_font = ('%s 12'):format(font_name)
    -- Glyphs: the Mono variant keeps them within a single cell
    theme.icon_font = ('%s Mono'):format(font_name)

    theme.fg_normal = colors.fg.base
    theme.fg_focus = colors.fg.base
    theme.fg_urgent = colors.bg.dim

    -- hack to change taglist default color (since all our tags are volatile anyways)
    theme.taglist_fg_volatile = colors.fg.dim
    theme.taglist_fg_focus = colors.fg.base
    theme.taglist_bg_focus = colors.bg.dimmer

    theme.bg_normal = colors.bg.base
    theme.bg_focus = nil
    theme.bg_urgent = colors.red.base
    theme.bg_systray = colors.bg.base

    theme.border_width = 0

    theme.notification_bg = colors.fg.base
    theme.notification_fg = colors.bg.base
    theme.notification_margin = 16
    theme.notification_border_color = colors.fg.base
    theme.notification_border_width = 0
    theme.notification_icon_size = 32

    theme.progressbar_bg = colors.fg.base
    theme.progressbar_fg = colors.bg.base
    theme.progressbar_paddings = 1

    theme.notification_font = ('%s 13'):format(font_name)
    theme.notification_max_width = 800

    theme.tooltip_bg = theme.notification_bg
    theme.tooltip_fg = theme.notification_fg
    theme.tooltip_border_width = 0
    theme.tooltip_font = ('%s 12'):format(font_name)

    beautiful.init(theme)

    naughty.config.defaults.position = 'top_right'
    naughty.config.defaults.timeout = 7
    require('notifications').config({
      padding = {
        base = { top = 12, bottom = 12, left = 12, right = 12 },
        top_middle = { top = 92 },
      },
      spacing = 10,
    })
    naughty.config.presets.critical.border_width = 0
    naughty.config.presets.critical.bg = colors.red.dim
    naughty.config.presets.critical.fg = colors.red.base

    -- Notification looks, by app name (awesome matches on it, not on the category hint):
    -- - job notifications from nvim (git, see config/nvim/lua/plug/git.lua; rspec, see config/nvim/ftplugin/ruby.lua):
    --   blue when started, green when done, red when failed (still expiring, unlike errors);
    -- - agents' alike for their spawns (see spawnNotify in deck/agents; their failures are
    --   critical), and all of theirs show at the top center, apart from the rest and off deck's prompt (see deck/agents).
    --   What came of something asked of deck looks as a spawn's (see Outcome there).
    local notifications = {
      ['nvim.job.started'] = { color = colors.blue },
      ['nvim.job.done'] = { color = colors.green },
      ['nvim.job.failed'] = { color = colors.red },
      ['agents'] = { position = 'top_middle' },
      ['agents.spawn.started'] = { color = colors.blue, position = 'top_middle' },
      ['agents.spawn.launched'] = { color = colors.green, position = 'top_middle' },
      ['agents.spawn.failed'] = { color = colors.red, position = 'top_middle' },
    }
    for appname, settings in pairs(notifications) do
      local preset = { position = settings.position }
      if settings.color then
        preset.border_width, preset.bg, preset.fg = 0, settings.color.dim, settings.color.base
      end
      if not presets[appname] then
        presets[appname] = { { appname = appname } }
        table.insert(require('naughty.dbus').config.mapping, presets[appname])
      end
      presets[appname][2] = preset
    end
  end
}
