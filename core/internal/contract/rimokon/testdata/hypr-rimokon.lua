-- Rimokon on Hyprland: written by `rimokon omarchy install`, each time anew.
-- To change something, write it in hyprland.lua, below the line that reads this file.
-- To take all of it away: rimokon omarchy remove

-- Nothing to do once Rimokon is uninstalled
if o.cmd_missing("rimokon") then return end

-- Windows: the remote stays at the right edge, on every workspace; the caster and the palette open in the middle
o.window("^rimokon$", { float = true })
o.window({ class = "^rimokon$", title = "^(Rimokon remote|جهاز تحكم ريموكون)$" }, {
  pin = true,
  -- Halfway up, below the bar: it grows and shrinks from its middle, and so stays on the screen
  move = { "monitor_w-window_w-40", "(monitor_h-window_h)/2+13" },
  tag = "-omarchy-titlebar", -- it has a header of its own, to drag and to close it
})
o.window({ class = "^rimokon$", title = "^(Rimokon Cast|بث ريموكون)$" }, { center = true })
o.window({ class = "^rimokon$", title = "^(Rimokon palette|لوحة أوامر ريموكون)$" }, {
  center = true,
  stay_focused = true,
  no_anim = true,
  tag = "-omarchy-titlebar", -- it comes and goes like a menu
})

-- Keys
local function run(command) -- and say in a notification why it failed
  return "said=$(" .. command .. [[ 2>&1) || omarchy-notification-send -g 󰔂 Rimokon "$(echo "$said" | sed '$!d; s/^rimokon: //')"]]
end
local function bar(method) -- of Rimokon on the bar, which shows what it did
  return "omarchy-shell eyad.rimokon " .. method .. " || omarchy-notification-send -g 󰔂 Rimokon 'This key works while Rimokon is on the bar'"
end
o.bind("SUPER + SHIFT + R", "TV remote", run("rimokon remote --window --toggle"))
o.bind("SUPER + ALT + P", "TV palette: rooms, apps and scenes", run("rimokon palette"))
o.bind("SUPER + XF86AudioRaiseVolume", "TV volume up", bar("volumeUp"), { locked = true, repeating = true })
o.bind("SUPER + XF86AudioLowerVolume", "TV volume down", bar("volumeDown"), { locked = true, repeating = true })
o.bind("SUPER + XF86AudioMute", "TV mute", bar("toggleMute"), { locked = true })
o.bind("SUPER + XF86AudioPlay", "TV play or pause", bar("playPause"), { locked = true })

-- Rimokon's mark, by which it sees whether this file was changed: 4ff1c446
