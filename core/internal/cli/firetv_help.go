package cli

const firetvHelp = `rimokon tv, for an Amazon Fire TV: a stick, a box or a TV set with Fire OS. It works over the TV's
ADB debugging, and nothing else has to be installed. Tried on a simulated Fire TV only.

= pair: allow this computer on the TV
  rimokon tv pair              allow this computer: the TV asks, and you choose OK there
= status: power, app on screen, what's playing | zsh: power, app on screen, what is playing
  rimokon tv status            power, the app on screen, what's playing, and the volume where the TV knows it
= host: the TV's address
  rimokon tv host              print the TV's address
= on: turn the TV on
= off: standby
  rimokon tv on | off          power on / standby
= vol: step, show or set the volume
  rimokon tv vol [up|down|N]   step the volume. Only a TV set with Fire OS can show it or go to a level: a
                               stick doesn't know how loud the TV is that it's plugged into
= mute: mute | zsh:
= unmute: unmute | zsh:
  rimokon tv mute | unmute     the Fire TV's own sound
= play: play
= pause: pause
= stop: stop
= ff: fast forward
= rew: rewind
= next: next
= prev: previous
  rimokon tv play|pause|stop|ff|rew|next|prev
= playing: what's playing and where | zsh: what is playing and where
  rimokon tv playing [--json]  what's playing in any app that says so: title, state, position
= seek: jump in what's playing | zsh: jump in what is playing
  rimokon tv seek <secs|H:MM:SS>  jump there in what's playing, in the app's fast-forward and
                               rewind steps (Android has no seek command)
= apps: the apps installed
  rimokon tv apps [--json]     the apps in the TV's launcher
= app: launch an app
  rimokon tv app <name|package>
                               launch an app by its name (rimokon tv app netflix) or its package
= close: stop an app
  rimokon tv close <name|package>
                               stop an app (force-stop)
= foreground: the app on screen
  rimokon tv foreground        the app on screen (its package)
= youtube: play a YouTube video
  rimokon tv youtube <url|id>  play a video in the TV's YouTube app
= ytsearch: search YouTube
  rimokon tv ytsearch <query>  search YouTube; one JSON line per video (id, title, channel, ...)
                               youtube and ytsearch take --stdin instead: the link or search on
                               stdin's first line, kept out of the process list
= key: press remote keys
  rimokon tv key <KEY>...      press remote keys (UP DOWN LEFT RIGHT ENTER BACK HOME MENU ...
                               or any Android key name, e.g. SETTINGS)
= type: type into the text field on screen
  rimokon tv type [--enter] <text>
                               type into the text field on screen: unaccented letters, digits and
                               signs, as the TV takes no others
= shot: save a screenshot of the TV
  rimokon tv shot [file|-]     save a screenshot of the TV (PNG; default ~/Pictures/tv-<time>.png,
                               - writes it to stdout). Protected video (Netflix) is black
= peek: watch the TV's screen in a window
  rimokon tv peek [secs]       watch the TV's screen in a window (mpv), a new frame every
                               secs (default 1)
= remote: interactive remote in this terminal
  rimokon tv remote            interactive remote in this terminal
= pipe: drive one connection from stdin
  rimokon tv pipe              one connection driven from stdin, for the remotes:
                               key NAME · text STR · enter · del [N] · wake · move DX DY ·
                               click · scroll N (the touchpad, as arrows and OK) · seek SECS;
                               prints {"ready", "pad": "dpad"}, {"power"}, {"app"} and
                               {"playing"} each second something plays

To turn on ADB debugging on the TV: Settings > My Fire TV > Developer Options > ADB Debugging. If there is no
Developer Options, open About beside it and press the select button 7 times on the TV's name. rimokon setup
says each step and waits for it.
The newest sticks run Vega OS, which isn't Android, and can't be controlled: Fire TV Stick 4K Select, Fire TV
Stick HD (2026) and Fire TV Stick 4K (2026).
ADB isn't encrypted: whoever can read your network's traffic sees what you type on the TV.

Not available on a Fire TV: cast, input, open, notify, screen on/off, gridtype. The key that the TV knows this
computer by is in ~/.config/rimokon/keys/. RIMOKON_FIRETV_HOST overrides the address, and the TV's api_port
the port (5555).`
