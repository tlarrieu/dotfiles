local awful = require('awful')
local beautiful = require('beautiful')
local gears = require('gears')

local helpers = require('helpers')

local opacity = 0.85

awful.rules.rules = gears.table.join(awful.rules.rules, {
  -- [[ Common rules ]] --------------------------------------------------------
  {
    rule = {},
    properties = {
      focus = awful.client.focus.filter,
      screen = awful.screen.preferred,

      border_width = beautiful.border_width,
      border_color = beautiful.border_normal,

      placement = awful.placement.no_overlap +
          awful.placement.no_offscreen +
          awful.placement.centered,
    },
  },

  {
    rule = {},
    except_any = {
      class = {
        'Gpick',
        'Thunar',
        'vifm',
        'gtgf',
        'kitty-light',
        'Xephyr',
        'PureRef',
        'org.pwmt.zathura',
        'zenity',
        'Finances',
      },
      instance = {
        'localhost',
      },
      name = {
        'DevTools'
      },
    },
    properties = {
      callback = function(client) helpers.create_tag_and_attach_to(client, false) end,
    },
  },

  {
    rule_any = {
      name = {
        'meet.google.com is sharing',
        'discord.com is sharing',
        'app.slack.com is sharing',
      }
    },
    properties = { hidden = true },
  },

  -- [[ Transparency ]] --------------------------------------------------------
  {
    rule_any = {
      class = {
        'kitty',
        'kitty-light',
        'man',
        'vifm',
        'accounting',
        'postgres',
        'gtd',
        'wiki',
        'newsboat',
        'scratchpad',
        'quake',
        'deck',
        'coloriage',
        'htop',
        'monkeytype.com',
      },
      instance = {
        'monkeytype.com',
        'www.excalidraw.com',
        'metabase',
        'notebooklm.google.com',
        'www.github.com',
        'github.com__pulls',
      },
    },
    properties = { opacity = opacity },
  },

  -- [[ gtgf ]] ----------------------------------------------------------------

  {
    rule = { class = 'gtgf' },
    properties = {
      fullscreen = true,
      floating = false,
      opacity = opacity * 0.85,
    },
  },

  -- [[ music ]] ---------------------------------------------------------------

  {
    rule = { instance = 'music.youtube.com', },
    properties = {
      fullscreen = false,
      floating = false,
      placement = awful.placement.centered,
      opacity = opacity * 0.9,
      callback = function(client) helpers.create_tag_and_attach_to(client) end
    },
  },

  -- [[ floating ]] ------------------------------------------------------------

  {
    rule_any = {
      role = {
        'bubble',
      },
    },
    properties = { floating = true, },
  },

  {
    rule_any = {
      instance = {
        'cal.new',
        'attunement.io__search',
        'scryfall.com__search',
        'rubygems.org__search',
        'neovimcraft.com',
        'pypi.org__search',
        'www.thesaurus.com__browse',
        'translate.google.com',
        'dictionary.cambridge.org',
        'dictionnaire.lerobert.com',
        'pkg.go.dev',
        'fonts.google.com',
        'nerdfonts.com',
        'tailwindcss.com',
        'web.whatsapp.com',
        'accounts.google.com__o_oauth2_v2_auth',
      },
      class = {
        'scratchpad',
        'wiki',
        'postgres',
        'gtd',
        'vifm',
        'newsboat',
        'man',
        'quake',
        'htop',
        'monitor',
        'Seahorse',
        'v4l2ucp',
        'webcam-props',
        'mixer',
      }
    },
    properties = {
      floating = true,
      placement = awful.placement.centered,
      callback = function(client)
        helpers.resize_and_center(client)
        helpers.create_tag_and_attach_to(client)
      end
    },
  },

  -- The themes' picker (see coloriage/commands/pick.go): room for its cards, the themes showing around
  {
    rule = { class = 'coloriage' },
    properties = {
      floating = true,
      ontop = true,
      size_hints_honor = false,
      callback = function(client)
        local area = client.screen.workarea
        client:geometry({ width = math.min(1310, area.width), height = math.min(850, area.height) })
        awful.placement.centered(client, { honor_workarea = true })
      end,
    },
  },

  -- [[ Never kill those ]] ----------------------------------------------------
  {
    rule_any = {
      class = {
        'scratchpad',
        'wiki',
        'postgres',
        'gtd',
        'newsboat',
        'quake',
        'htop',
        'monitor',
        'steam',
        'vifm',
        'deck',
      },
      instance = {
        'web.whatsapp.com',
        'tailwindcss.com',
        'music.youtube.com',
        'www.youtube.com',
        'app.slack.com',
        'meet',
        'linear.app',
        'calendar.google.com',
        'www.gmail.com',
        'www.excalidraw.com',
        'metabase',
        'notebooklm.google.com',
        'documentation',
        'www.github.com',
        'github.com__pulls',
      },
      name = {
        'neomutt',
      }
    },
    properties = { immortal = true },
  },

  -- [[ Kitty ]] ---------------------------------------------------------------
  {
    rule = { class = 'kitty' },
    properties = { size_hints_honor = false },
  },

  -- [[ Audacity ]] --------------------------------------------------------
  {
    rule = { class = 'Audacity', modal = false },
    properties = {
      fullscreen = false,
      floating = false,
      maximized = false,
    },
  },

  -- [[ Multimedia ]] ----------------------------------------------------------
  {
    rule = { class = 'mpv' },
    properties = { fullscreen = true },
  },

  -- [[ Games ]] ---------------------------------------------------------------

  {
    rule_any = {
      class = {
        'Slay the Spire',
        'Pathway',
        'steam_app_3570950', -- everything is crab
      }
    },
    properties = { fullscreen = true, floating = false },
  },

  {
    rule = { class = 'Cockatrice', modal = false },
    properties = {
      fullscreen = false,
      floating = false,
      maximized = false,
    },
  }
})
