--- Polls deck track linear-projects (deck's projects' view: my Linear
--- projects and my teams' boards, their open tickets) every `every`
--- seconds, in the background: a refresh takes some 40 seconds, so deck
--- never asks for it itself (it rereads the cache once it's written). Its
--- lock keeps one refresh at a time (see Lock in deck/track), deck's r included.

local awful = require('awful')
local gears = require('gears')

local command = { os.getenv('HOME') .. '/bin/deck', 'track', 'linear-projects' }
local every = 300

gears.timer({
  timeout = every,
  autostart = true,
  call_now = true,
  callback = function() awful.spawn.easy_async(command, function() end) end,
})
