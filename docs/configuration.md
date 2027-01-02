# Configuration and security

## Roku

For a Roku TV or player, use `rimokon setup` or save a TV with `kind = "roku"` and `host = "<host>"`. The optional integer `api_port` defaults to 8060. `RIMOKON_ROKU_HOST` overrides the address for one command. The speaker link works as for other TVs. Setup learns an identity from the device information when available. If that identity changes, run setup again before sending a key. [Controls and limits](using-beam.md#roku-tvs-and-players).

## Fire TV

For an Amazon Fire TV, use `rimokon setup`, or save a TV with `kind = "firetv"` and `host = "<host>"` and run `rimokon pair`. The optional integer `api_port` is the port of its ADB debugging, 5555 by default. `RIMOKON_FIRETV_HOST` overrides the address for one command. Rimokon saves the TV's MAC address as `mac`, and finds the TV by that when its address changes. The key that the TV knows this computer by is in `~/.config/rimokon/keys/`. [Setting it up, and its limits](using-beam.md#amazon-fire-tv).

## Configuration

Rimokon reads `~/.config/rimokon/config.toml` (or `$XDG_CONFIG_HOME/rimokon/config.toml`). `rimokon setup` writes TV and speaker tables, and you can edit the file by hand. Run `rimokon help config` for a quick reference to the file. See [the example](../examples/config.toml).

<a name="the-new-name-rimokon"></a>If you come from v0.13 or older, your settings folder may still have the program's old name. [Move to the new one](install.md#coming-from-013-or-older).

```toml
default = "living_room"
apps = ["Netflix", "YouTube", "Shahid", "Plex"]

[tv.living_room]
kind = "lg"
host = "<ip>"
mac = "aa:bb:cc:dd:ee:ff"
speaker = "arc"

[tv.bedroom]
kind = "androidtv"
host = "<ip>"
speaker = "den"
# cast = "<cast-id>"

[tv.kitchen]
kind = "chromecast"
host = "<ip>"

[tv.desk]
kind = "cec"
host = "auto"

[speaker.arc]
kind = "sonos"
host = "<ip>"

[speaker.den]
kind = "heos"
host = "<ip>"

[speaker.study]
kind = "musiccast"
host = "<ip>"
zone = "main"
```

Use literal TOML strings, numbers, booleans and arrays. `#` starts a comment outside strings. Rimokon never runs shell code from settings or expands shell expressions such as `$HOME` and `$(...)`. Use full paths in settings when needed. Put root keys such as `default`, `apps` and `video_dirs` before the first table. Rimokon validates the document before settings-dependent commands proceed. Invalid TOML names the file and line and exits 2. `rimokon doctor` also identifies the problem.

Settings changes preserve unrelated comments and use atomic replacement. If an edit cannot preserve the document safely, Rimokon asks you to edit it yourself. After an interrupted write, the next settings change removes Rimokon's abandoned temporary copies while holding the settings lock.

### Coming from v0.10 or older

Rimokon reads only `config.toml`. The plain `config` file of v0.10 and older isn't read any more, and the command that converted it, `settings migrate` in v0.11.0 to v0.13.0, is gone. Your old file is left as it is.

Either run `rimokon setup` to set up your TVs and speakers again, or write a `config.toml` yourself with the values of the old file: the tables below have the old names beside the new ones. A TV that keeps its name there keeps its pairing too, because the keys are still in the `keys` folder.

While only the old file is there, commands stop and say so, so that none goes to a TV you didn't mean.

### Settings and precedence

This table has each setting's key in `config.toml`, and its name in the environment. The first column is what v0.10 and older called it. Until v0.13.0 that name worked in the environment too. Now a command stops while one of them is set, and says the new name.

| Old key | In the environment | TOML key | Type | Default / behavior |
|---|---|---|---|---|
| `BEAM_TV` | `RIMOKON_TV` | `default` | string | First known TV if absent; preserve the saved selector |
| `BEAM_TV_<name>` | — | `[tv.<name>]` | table | See TV fields below |
| `BEAM_SPEAKER_<name>` | — | `[speaker.<name>]` | table | See speaker fields below |
| `BEAM_SONOS_<name>` | — | `[speaker.<name>]` | table | `kind = "sonos"`, `host` from the old value |
| `BEAM_LIBRARY_<name>` | — | `[library.<name>]` | table | See library fields below |
| `BEAM_APPS` | `RIMOKON_APPS` | `apps` | array of strings | Netflix, YouTube, Prime Video, Plex when absent; app names are case-insensitive and shown in your order |
| `BEAM_VIDEO_DIRS` | `RIMOKON_VIDEO_DIRS` | `video_dirs` | array of strings | Videos, Downloads and Movies under your home folder when absent |
| `CAST_HWENC` | `RIMOKON_CAST_HWENC` | `cast.hwenc` | string | `auto` (default), `vaapi`, `nvenc`, `videotoolbox` (Mac), or `off` (CPU libx264) |
| `DLNA_PORT` | `RIMOKON_DLNA_PORT` | `cast.dlna_port` | integer | 8765; a value of 0 requests a kernel-selected port when casting starts. With a configured network TV and ufw running, `rimokon doctor` advises setting a fixed port. `rimokon firewall` refuses a changing port |
| `CAST_PROXY_DNS` | `RIMOKON_CAST_PROXY_DNS` | `cast.proxy_dns` | boolean | false; see the proxy and debugging notes below |
| `CAST_DEBUG` | `RIMOKON_CAST_DEBUG` | `cast.debug` | boolean | false; logs the TV’s requests, its playback states while a video starts, and its answers to Play and to a load that it refuses (from a Cast device, to every load) |
| `TV_SCREEN_LAYOUT` | `RIMOKON_SCREEN_LAYOUT` | `screen.layout` | string | `extend` (default) or `mirror` |
| `TV_SCREEN_MODE` | `RIMOKON_SCREEN_MODE` | `screen.mode` | string | `3840x2160@60`; mode syntax remains the screen tool's |
| `TV_SCREEN_SCALE` | `RIMOKON_SCREEN_SCALE` | `screen.scale` | number (integer or finite float) | 2; positive scale |
| `TV_SCREEN_POS` | `RIMOKON_SCREEN_POS` | `screen.pos` | string | `auto-right`; retain other position forms |
| `TV_SCREEN_AUDIO` | `RIMOKON_SCREEN_AUDIO` | `screen.audio` | string | `tv` (default) or `local` |
| `BEAM_NO_DISCOVERY` | `RIMOKON_NO_DISCOVERY` | `discovery.disabled` | boolean | false; see the discovery notes below |
| `BEAM_LOG_DEBUG` | `RIMOKON_LOG_DEBUG` | `log.debug` | boolean | false; `rimokon logs --debug-on` or `rimokon logs --debug-off` changes it |
| `BEAM_LOG_MAX` | `RIMOKON_LOG_MAX` | `log.max_bytes` | integer | 1048576; the most the log can grow to, in bytes |
| `BEAM_WEB_PORT` | `RIMOKON_WEB_PORT` | `web.port` | integer | 8770; 1–65535; `rimokon web --port` still wins |
| `http_proxy`, `https_proxy`, `ftp_proxy`, `all_proxy`, `no_proxy` and their exact uppercase forms | the same | `environment.<exact key>` | string | Preserve distinct casing and values, including when both cases are supplied |

### Named TV fields

| Old TV word | TOML key under `tv.<name>` | Type | Meaning |
|---|---|---|---|
| first bare word | `kind` | string | Canonical `lg`, `samsung`, `androidtv`, `firetv`, `roku`, `chromecast`, `dlna`, `cec`; accept existing aliases and preserve unknown kinds for existing unsupported-kind diagnostics |
| second bare word | `host` | string | Hostname, IPv4/IPv6 text, or CEC adapter (`auto`, device path). Keep provider-specific address syntax |
| `mac=` | `mac` | string | MAC address as text |
| | `remote` | boolean | `true` says that this computer reaches the TV over a private route, [away from home](using-beam.md#away-from-home). Rimokon then doesn't search for it, sends it no wake packet and serves it no files. `false` treats it as a TV at home even over a tunnel. Omit it and Rimokon looks at the route itself |
| | `wake_relay` | string | SSH alias of a computer at home, which `rimokon on` asks to turn this TV on while you're away. See [Turn a TV on from away](using-beam.md#turn-a-tv-on-from-away). |
| `speaker=`, `sonos=` | `speaker` | string | A named speaker; the newer spelling wins when both are nonempty |
| — | `speaker_power` | boolean | Opt in to wake and input selection on a linked Denon/Marantz IP Control receiver after TV on (default false). TV off leaves receiver power unchanged |
| — | `speaker_input` | string | Receiver input to select on TV on, e.g. `TV`, required when enabling `speaker_power` |
| — | `youtube_account` | integer or `"guest"` | LG only. The account that Rimokon chooses when YouTube asks “Who's watching?” before a video: 1 is the first from the left, and `"guest"` is *Watch as guest*. Without it, somebody chooses one on the TV. [More](using-beam.md#youtube-asks-whos-watching) |
| `cast=` | `cast` | string | Android TV's Cast ID or `"no"` to select DLNA; preserve existing disabling aliases and warning on non-Android kinds |
| `addr=` | `addr` | integer | CEC logical address 0–14 (default 0) |
| `adb=` | `adb` | boolean | Android TV network debugging flag, saved by `rimokon tv adb setup` |
| `adbport=` | `adbport` | integer | Android wireless-debugging port, absent for default behavior |
| `api_port=` | `api_port` | integer | Remote API port, default 6466 for Android TV, 5555 for Fire TV or 8060 for Roku |
| `pair_port=` | `pair_port` | integer | Pairing port, default 6467 |
| `sdb=` | `sdb` | boolean | Samsung app inventory via Tizen Studio |
| any other `word=value` | `extra.<word>` | string | Losslessly preserve other old fields, using quoted keys as needed. Do not give these fields new behavior |

The table name supplies the device name (lowercase letters, digits and underscores). `kind` and `host` can be absent when the learned file supplies them. A TV with a `host` and no `kind` is taken for an LG TV at that address, and `rimokon doctor` says how to write its kind. An explicit `false` overrides a learned `true`. Use `speaker = ""` or `rimokon link none` to clear a learned speaker link. An explicitly specified `adbport`, `api_port`, `pair_port` or speaker port must be 1–65535.

An Android TV can use Google Cast instead of DLNA when `cast` contains its Cast ID. Set `cast = "no"` to use DLNA. A Chromecast device always uses Google Cast. With HDMI-CEC on Linux, `host = "auto"` selects the first adapter; use an adapter listed by `rimokon adapters` (for example `/dev/cec0`) to select another. The optional logical address `addr` is 0 for a normal TV. LG TVs can be found again by mDNS if their address changes and the MAC matches. Reserve the address in your router for other kinds, or run `rimokon setup` again. When another TV of the same kind gets the saved TV's old address, setup checks its MAC and sets up the new TV under its own name.

### Speakers and library servers

A speaker table can be configured on its own. No TV table or default TV is required to use the speaker with a command such as `rimokon -s arc vol 20` (use its configured name), or with the Mac app.

| Old word | TOML key | Type | Meaning |
|---|---|---|---|
| speaker first word (or legacy bare Sonos address) | `speaker.<name>.kind` | string | `sonos`, `heos`, `musiccast`, `denon-avr`, existing aliases normalized |
| speaker address | `speaker.<name>.host` | string | Host or literal address |
| speaker `zone=` | `speaker.<name>.zone` | string | MusicCast `main` or `zone2`–`zone4`; default main |
| speaker `pid=` | `speaker.<name>.pid` | string | HEOS player identifier as text, needed when the receiver hosts several players and none is at its address |
| speaker `port=` | `speaker.<name>.port` | integer | Per-speaker port when the driver supports it |
| | `speaker.<name>.remote` | boolean | As a TV's `remote`: `true` for a speaker that's reached over a private route, `false` for one at home |
| other speaker words | `speaker.<name>.extra.<word>` | string | Preserve unknown words |
| library first word | `library.<name>.kind` | string | `jellyfin` or `plex` |
| library second word | `library.<name>.url` | string | Server URL |
| library `user=` | `library.<name>.user` | string | User identifier |
| library `server=` | `library.<name>.server` | string | Server identity guard for queued items |
| other library words | `library.<name>.extra.<word>` | string | Preserve the original text, even where the present library reader ignores it |

- Missing `apps` or `video_dirs` uses the defaults. An explicit empty array selects no app buttons or video directories.
- `learned` at `~/.local/state/rimokon/learned` keeps its machine-written plain format. Your TOML values win field by field for TVs and replace the whole named speaker or library record. If a learned Sonos and a named speaker have the same name, the user’s TOML entry wins. An explicit speaker link replaces a learned one. If the TOML is read-only, learned values are saved in `learned`; commands changing a value owned by that TOML ask you to edit it there. Only a TV or speaker that [has another address now](using-beam.md#when-a-tv-changes-address) is used at that one: `learned` remembers it beside the address in the TOML, until you change that. Writable TOML links retain their link-preserving edits.
- `rimokon` exports the saved values over its original environment. Explicit `-t` and `-s` selections and environment `RIMOKON_TV` or `RIMOKON_SPEAKER` still choose the TV or speaker for an invocation. A process with discovery disabled remains disabled even if the saved setting differs. Named devices and libraries appear in lists only when saved in the settings files. `RIMOKON_SPEAKER` also accepts a speaker address or `kind:<ip>` for a command. A bare address that is not set up is treated as a Sonos.
- Address overrides such as `RIMOKON_LG_HOST`, `RIMOKON_SAMSUNG_HOST`, `RIMOKON_ANDROIDTV_HOST`, `RIMOKON_FIRETV_HOST`, `RIMOKON_ROKU_HOST`, `RIMOKON_CEC_ADAPTER` and `RIMOKON_CAST_HOST` are intended for individual commands. Existing permitted extension keys can be kept as strings in `[environment]`, including unknown plain settings and proxy variables with their exact (uppercase or lowercase) names. Saved address overrides apply regardless of the selected TV. Test and authorization variables and operating-system variables such as `HOME`, `PATH` and `XDG_*` belong in the process environment.
- Pairing keys and library tokens remain in the private `keys/` directory next to the user config. Keep them out of dotfiles. Restart a running caster with `rimokon cast quit` to apply changed caster settings. After upgrading or moving the checkout, the caster notices its old service and restarts when safe.

### Saved shows

`rimokon shows add family` saves a table for the button. Keep the table after any top-level settings. A button works on any configured TV that can open its app. Its name is also the name used in a scene.

```toml
[show.family]
service = "Netflix"
id = "movie:81411100"
```

Only the service and the public title ID are stored. The name and ID can reveal what you watch. The pasted link, tracking parameters and login details stay out of the file. [Which links to use and what each TV can open](using-beam.md#a-button-for-a-film-a-series-or-a-clip).

`rimokon shows add` writes the ID as the link has it. If you write the table yourself, these are the forms:

| `service` | `id` |
|---|---|
| `Netflix` | The number of the title, alone or as `movie:81411100`, `series:…` or `episode:…`. The kind is what you chose with `--kind` |
| `YouTube` | The 11 characters of a video, or `playlist/` and the list's ID |
| `Disney+` | The ID from a `/video/` link, alone or as `movie:…`. From the other links, what comes after the language: `entity-…`, `play/…`, `movies/…` or `series/…`, the last two without the title's name |
| `Prime Video` | `amzn1.dv.gti.…`, or the 10 or 26 capital letters and digits of the title |
| `Shahid` | `series-`, `show-`, `movie-`, `episode-` or `clip-` and its number, or `season-` and its two numbers |
| `Plex` | `movie/NAME` or `show/NAME`, as in the address on watch.plex.tv, also with `/season/2` and `/episode/3` |

Another form is refused when the settings are read, and the message names the field.

### Activities

Activities read existing files under `scenes/`. Save a TV address, pair the TV,
and for linked audio choose a named speaker. Keep the private activity records
under `$XDG_STATE_HOME/rimokon/activities` (default `~/.local/state/rimokon/activities`)
on this machine. They include target fingerprints, observed levels and app or
input identifiers. Do not share them or change a speaker link to restore an old
activity to a new device. [Starting and stopping](using-beam.md#activities).

### Volume limits

You can set the loudest volume for a TV or speaker at certain times, and the volume an app starts with. Without these tables, nothing is limited. The names are those of the TVs and speakers you already set up:

```toml
[volume_limits]
timezone = "Europe/London"

[volume_limits.tv.living]
quiet_hours = [
  { from = "23:00", to = "07:00", max = 25 },
  { from = "01:00", to = "06:00", max = 15 },
]
app_startup = { netflix = 20 }

[volume_limits.speaker.soundbar]
quiet_hours = [{ from = "23:00", to = "07:00", max = 20 }]
```

**Android TV and HDMI-CEC during quiet hours** ([#738](https://github.com/eyadsibai/rimokon/issues/738)). These controls are keys. **The limit holds only on a receiver with equal, constant steps** in both directions and reliable volume reports. If a receiver changes the step or somebody else changes the level during a press, it may already have gone too far by the time it answers. Use the receiver's own limit if you need a hard ceiling.

- **You may hear a brief dip.** Before turning up, Rimokon presses Down once to measure a step. It checks the limit again, presses Up to return to the starting volume, and waits to hear that exact level. For example, at 40 with a limit of 50 and a step of 12, it goes to 28, returns to 40 and refuses the increase. It never tries 52.
- **Zero can hide part of a step.** At zero, or if Down reaches zero, Rimokon sends no Up. Set a level once by hand, or remove the limit for this device. If a new level or the return can't be confirmed, it stops and says so. The sound may stay quieter. Check it on the receiver before trying again.
- **The step must stay the same.** Rimokon checks each press and stops at the first different step. Each new request measures again. The first requested increase must fit below or exactly at the limit. After that Rimokon keeps two steps clear before each press. A numbered request can stop lower and prints the level reached. Without a reported level it refuses to turn up at all. Over HDMI-CEC only an audio system reports it. It reports 0 to 100, whatever steps it has itself, so steps that come out one apart count as the same, and Rimokon keeps room for the larger one.

This has only been tested with simulated TVs so far.

- **Time zone:** a name such as `Europe/London`, or `UTC`. Summer and winter time are followed. Only quiet hours need it.
- **Quiet hours:** times are 24-hour `HH:MM`, and levels are whole numbers from 0 to 100. The limit starts at `from` and ends just before `to`, which may be the next morning. The two can't be the same. Where two overlap, the lower limit counts.
- **App startup:** the volume that `rimokon app`, a saved show's button and the Linux palette set before they open the app, on the TV or on the speaker linked to it. The app IDs are in `rimokon apps --all`. If the app then doesn't open, Rimokon puts the old volume back, unless you've changed it meanwhile. It never goes above the limit for that: then the volume stays, and you're told what it was. When the TV doesn't answer, the app may have opened, so its volume stays too. Some devices can't be set to exactly the startup volume, or don't say how loud they are. Then the app opens, the volume stays as it is, and a line tells you why: in the terminal, in the Linux windows, on the Omarchy bar and on the phone page. If the startup volume is above the limit right now, the app doesn't open. A recurring schedule or Home Assistant opens an app without setting a volume. Listing apps and ordinary playback don't change the volume.
- **The TV's own scale:** a level is the number that `rimokon status` shows. On an Android TV whose volume goes to 15, say, a limit of 10 is two thirds of its loudest, and one of 50 limits nothing.

What a limit does:

- **It counts for whatever plays the sound.** When `living` is linked to `soundbar`, `rimokon vol` follows the soundbar's limits and `rimokon tv vol` the TV's. If the same device has two names, the lower limit counts.
- **It refuses, it doesn't adjust.** Asking for more than the limit gives an error that names the highest level allowed. When quiet hours begin or end, Rimokon doesn't change the volume by itself.
- **Quieter works** where the device allows it: a step down, a number within the limit, and mute. Unmuting is refused when Rimokon can't be sure that the level is within the limit.
- **It holds for every way to use Rimokon:** scenes, the remote windows, the phone, the media keys and AI agents. It can't hold for the TV's own remote, the TV's apps or other programs.
- **It holds for [this computer's sound over Bluetooth](using-beam.md#this-computers-sound-over-bluetooth) when that starts:** the computer's output for the TV is then no louder than the TV's limit, or the one of the speaker linked to it. For a device that isn't in your settings, the lowest limit at that time counts. After that, the computer's volume keys aren't limited.
- **Commands take turns:** while limits are set, changes to the same device's volume wait for each other, up to two seconds. After that you're asked to try again. Turning down a step and muting don't wait for long where the device has its own command for it. Other TVs and speakers don't wait, except that two HDMI-CEC adapters on one computer take turns.

Some devices need more care:

| Device | What's different |
| --- | --- |
| Samsung | Holding volume up or mute is refused whenever the TV has quiet hours, at any time of day: the TV repeats the key itself. |
| Roku | A Roku never says its volume. During quiet hours, turning up, muting and unmuting are refused (the mute key also turns the sound back on); turning down works. Holding volume up or mute is refused whenever the TV has quiet hours. An app's startup volume can't be set on the Roku itself, only on a speaker linked to it. Tested with a simulator only. |
| HDMI-CEC | `rimokon mute` works. The raw key that switches mute on and off, and "restore volume", are refused during quiet hours, because the audio system's report doesn't say how loud the TV is. Without an audio system, unmuting is refused too, and the mute key only mutes. |
| Android TV | During quiet hours, Rimokon turns the TV down to an app's startup volume, but not up to it: when the TV is quieter, the app opens and the volume stays. Outside them, a press shows how far one key goes. If the keys don't stop at the startup volume, Rimokon takes that press back. The mute key only switches between on and off, so Rimokon asks the TV for its state first. |
| Fire TV | A stick never says how loud the TV is that it's plugged into, and a TV set with Fire OS 5 doesn't say its own volume. During quiet hours, turning up and unmuting are refused there; turning down and muting work. An app's startup volume can't be set there, only on a speaker linked to it. On a TV set with Fire OS 6 or 14, only turning up is refused, as Rimokon can only press its volume keys. With Fire OS 7 or 8, a TV set's limits work as on other TVs. Tested with a simulator only. |
| Denon and Marantz with IP Control | Their level is in dB, and a limit is a number from 0 to 100. So during quiet hours, turning up, setting a level and unmuting are refused, whatever the level is. Turning down and muting work. |
| HEOS | Set `pid` for each speaker with quiet hours. Until Rimokon knows it, the limit may count for another HEOS player too. |
| MusicCast | Each zone can have its own limit. |
| Sonos | With quiet hours for any Sonos, commands that go to `soco-cli` are refused unless they only read, such as `list_queue`. Rimokon's own Sonos commands work, within the limits. |

If a table names a TV or speaker you don't have, `rimokon doctor` says so: that limit does nothing. It also names an app in `app_startup` by an ID that isn't this TV's (`netflix` on an Android TV, say), or one that looks misspelt. An open remote keeps the last good rules while there's a mistake in `config.toml`, or while it's missing or empty, as it may be for a moment when an editor saves it. A single command keeps the rules it began with.

### Calls on this computer

On Linux, Rimokon can [pause the TV during a call](using-beam.md#pause-the-tv-during-a-call). Without this table it doesn't:

```toml
[calls]
pause = true
only = ["zoom", "firefox"]
ignore = ["discord"]
```

| TOML key | Type | Default / behavior |
|---|---|---|
| `calls.pause` | boolean | false; `true` pauses the TV while this computer is on a call |
| `calls.only` | array of strings | Only these apps count as a call. Without it, or with an empty list, every app that uses the microphone does, except the quiet ones below |
| `calls.ignore` | array of strings | These apps never count, also when `only` names them |

- **Apps for calls:** `zoom`, `teams`, `webex`, `jitsi`, `discord`, `slack`, `signal`, `telegram`, `whatsapp`, `element`, `mattermost`, `zulip`, `rocketchat`, `nextcloud`, `viber`, `wire`, `jami`, `linphone`, `gnome-calls`, `mumble`, `teamspeak`, `steam`.
- **Browsers,** for a call on a page: `firefox`, `librewolf`, `zen`, `waterfox`, `floorp`, `chrome`, `chromium`, `brave`, `edge`, `vivaldi`, `opera`, `epiphany`, `falkon`, `qutebrowser`. Which page it is, Rimokon can't see.
- **`electron`** is an app that runs with the Electron of your distribution, as some packages for calls do. It says no more about itself.
- **Quiet apps,** which use the microphone for something else. They count only when `only` names them: `voxtype`, `whisper`, `pavucontrol`, `pwvucontrol`, `wiremix`, `pulsemixer`, `easyeffects`, `noisetorch`, `cava`, `quickshell`, `plasmashell`, `gnome-control-center`, `obs`, `audacity`, `ffmpeg`, `arecord`, `parec`, `pw-record`, `rimokon`.
- **Any other program:** `program:` and its file name, such as `program:my-softphone`.

Run `rimokon doctor` during a call to see the name of the app that uses the microphone, and whether it counts. A name that Rimokon doesn't know is a mistake, as it is for any other setting: the message names the line. The media keys' program keeps the last good rules until it's put right.

### Discovery, debugging and proxies

Rimokon searches the network only when you run `rimokon discover` or `rimokon setup`. A search takes at most twelve seconds, and works like this:

- **Asking everyone:** it sends the usual searches (SSDP and mDNS), as other apps do.
- **Asking one by one:** it also asks the addresses near this computer directly, so a firewall that drops the answers to a search doesn't hide a TV or speaker. This covers a private IPv4 network up to a /22, or the /24 around this computer when the network is larger, and up to 1,024 addresses in all. If there are more, each search starts at another place. It tries eight ports on each: 3001 (LG), 8001 (Samsung), 6466 (Android TV), 8009 (Google Cast), 1400 (Sonos), 1255 (HEOS), 80 (MusicCast) and 5555 (a Fire TV's ADB debugging).
- **Not asked:** networks of containers, virtual machines and VPNs, tailnets included. For a TV that a search can't reach, give its address: `rimokon setup <its address>`. A TV over a VPN also needs its kind: see [Away from home](using-beam.md#away-from-home).
- **A Cast display found only by its address** is listed with casting. Its own ID isn't trusted, so setup asks you before it takes the place of a TV you saved.
- **A speaker** is listed only when it says itself what it is: an open port isn't enough. Sonos or HEOS speakers that play as a group are listed once, with the other rooms named; `rimokon setup` names those you haven't saved too, and `rimokon setup <its address>` adds one. A speaker you saved by a host name is recognised: the name is looked up, for two seconds at most, and not with discovery off.
- **One search at a time:** a second one says that another is running and ends with exit code 1, without a list.

- Set `disabled = true` under `[discovery]` or run a command with `RIMOKON_NO_DISCOVERY=1` to disable discovery. This stops mDNS, searches by `rimokon discover` and undirected `rimokon setup`, and Wake-on-LAN broadcast beyond this computer. So a TV that needs a wake packet can't be turned on from here: `rimokon on` says why, and so do a schedule and Home Assistant. Those two never search the network, whatever this setting is. TVs and speakers explicitly addressed in settings or the process environment still work, as does directed setup against a loopback simulator. This setting is not a network sandbox and does not restrict explicitly addressed devices or external tools such as soco-cli. Tests set it by default and use [sealed networks](../CONTRIBUTING.md#tests) for discovery tests.
- `RIMOKON_LG_DEBUG=1 rimokon tv status` prints LG connection, pairing and command timings to stderr for one invocation. Use `RIMOKON_DEBUG=1 rimokon <command>` for one invocation's detailed log. For persistent DEBUG logging, run `rimokon logs --debug-on` or set `debug = true` under `[log]`. Use `rimokon logs --debug-off` to turn it off.
- Proxy variables are `http_proxy`, `https_proxy`, `ftp_proxy`, `all_proxy`, `no_proxy` or their uppercase forms. Keep credentials in the private process environment. When only the proxy can resolve a name (for instance split DNS), use `proxy_dns = true` under `[cast]` or the environment override `RIMOKON_CAST_PROXY_DNS=1`. Rimokon gives those names to the proxy and cannot check where they resolve. Other names still use the addresses Rimokon checked. See [troubleshooting](troubleshooting.md) for the restrictions.
- To log the TV's requests, the playback states it reports while a video starts, and its answers to Play and to a load that it refuses (from a Cast device, to every load) with how long each took, to `~/.local/state/cast/daemon.log`, set `debug = true` under `[cast]` (or `RIMOKON_CAST_DEBUG=1` in the environment). The answers to a message, a test pattern and a presented page are logged there, too. Stop the caster with `rimokon cast quit` first so the next command starts it with the changed settings.

## Security notes

- Pairing keys, tokens and the Android TV certificate are stored in `~/.config/rimokon/keys/`, readable only by you (`0600`, folder `0700`). Anyone with them can control your TV.
- The remote control of an LG, a Samsung, an Android TV and a Cast device goes over an encrypted connection, with a certificate that the device made itself. No authority vouches for that. An Android TV is known by the key of its certificate, which Rimokon remembers ([how](using-beam.md#when-a-tv-changes-address)). The certificates of the others aren't checked. What goes to a Roku, a Fire TV or a speaker isn't encrypted.
- A TV over HDMI-CEC needs no network and no pairing: anything on the HDMI cable can send it commands, so Rimokon keeps nothing for it in `keys/`.
- [Talking to an Android TV](using-beam.md#talking-to-an-android-tv) records from your default microphone, from when you start until you're done, and for half a minute at most. On Linux `pw-record` or `arecord` does that, and on a Mac Rimokon Sound, a small app inside the Rimokon app. It gives the sound to `rimokon` through a socket that only you can open. The sound is only in memory and on its encrypted way to that TV, never in a file or in the log. `rimokon web`, `rimokon mcp` and schedules have no command that turns the microphone on, and a scene can't have one.
- While casting, Rimokon shares only the video that's playing, on the casting port (8765 by default) at an unguessable URL, and answers only the TV it's casting to (and this machine).
- To a Google Cast device, Rimokon connects on the device's own port (8009), with a Cast client of its own in `rimokon`. `rimokon setup` finds Cast devices with an mDNS question (`_googlecast._tcp`) to each address on your network, and trusts only the address an answer comes from. Subtitles for a Cast device are served as WebVTT that any web page may read (its player needs that), at the same unguessable URL, to the TV only.
- `rimokon web` answers only requests that carry its key (from the link it prints, then a cookie on the phone), runs only a fixed list of Rimokon commands, and can't open or list files on this machine. It's plain HTTP, so anyone who can watch your Wi-Fi traffic could see the key; use it on a network you trust, and `rimokon web --new-token` if the link leaks: it signs every phone out at once, even from a `rimokon web` that's already running. A connection that sends nothing, or a partial request, is dropped after 10 seconds.
- [A guest's link](using-beam.md#a-link-for-a-guest) has a random key of its own, which opens nothing but the guest's page. Its TV, its end and its volume limit are kept in `rimokon web`'s memory, with only a digest of the key, and are checked for every press. Links are made, listed and ended only from the computer that runs `rimokon web`, by a command that proves it knows your key without sending it.
- The [Send to TV browser extension](../extension/README.md) talks to `rimokon web`'s `/cast` and `/tvs` with the key in an `X-Rimokon-Token` header, never in an address, and the link to send in a JSON body (a link in the query string is refused). `rimokon web` lets only browser extensions read those answers from another origin (CORS for `chrome-extension://` and `moz-extension://`, never with cookies), and refuses `/cast` and `/tvs` from any other website even with the key. The bookmarklet's `/send` page carries no key: it uses the cookie of a browser that opened the link, and sends nothing until you click. The extension has no host permissions: it reads only the tab you click it on, when you click.
- Volume on a Denon or Marantz speaker with `kind = "heos"` goes over the HEOS CLI (TCP port 1255), and on a Yamaha over its Extended Control HTTP API (port 80), both on your network only, with short timeouts, size limits on the replies, and no redirects followed.
- A link can carry an access token, and any program on your computer can read another's command line (`ps`, `/proc`). So the Linux remote and caster, the Mac app, `rimokon web`, `rimokon mcp` and `rimokon mpris` never put a pasted link, a file path or a YouTube search in one (nor `rimokon web` and `rimokon mcp` the text to type): they hand it over on stdin (`rimokon cast --stdin`, `rimokon cast play|add --stdin`, `rimokon tv youtube|ytsearch|open --stdin`, `rimokon youtube search --on-tv --stdin`), at most 16 KB a line and 1 MB for a list (a file whose name has a line break in it can only be cast from a terminal). Rimokon passes a link on to yt-dlp the same way (`--batch-file -`), and ffmpeg reads the video through the cast service at a loopback address with a random key, which fetches it with the link's headers (checking the server's certificate, and following redirects only to web addresses); an HLS playlist comes back rewritten so its segments go that way too. Errors say "the link" instead of quoting it, and the cast queue and remembered positions, which hold the links, are readable only by you. What still shows in a command line: that random loopback address (another program on the computer, yours or another user's, could watch the video through it while it plays, but never learn the link), and a local file's path, which ffprobe and ffmpeg are given as it is. A scene's lines are in no command line either: the Rimokon that runs one gets it in its environment, which only your own programs can read, and `cast` gets its links on stdin. Text typed over adb goes on adb's stdin, and so does the code that pairs with an Android TV's wireless debugging. Typing in the terminal (`rimokon cast URL`) still works, and puts the link in that command's line, as any command does.
- `rimokon library discover dlna` sends an explicit SSDP request for local media servers. Rimokon stores the selected server's description URL and verified UDN in `[library.<name>]` with `kind = "dlna"`, `url` and `server`. No sign-in token is used. A TV may fetch a plain MP4 from that server. See [DLNA media libraries](using-beam.md#from-a-dlna-media-server).
- Jellyfin and Plex (`rimokon library`, `rimokon plex use`): Rimokon keeps the server's token in `~/.config/rimokon/keys/library/<name>.token` (`0600`). New Jellyfin password sessions also store their anonymous device identity in that file. Your password goes to the server once and is never saved. Requests to the server carry the token in a header. From Plex, a TV always fetches the video from this computer, so it never gets the token. To play a video directly from Jellyfin, the TV gets the server's address with the token in it (`ApiKey=`): that address goes only to the TV, in the cast request, and is never printed, logged or saved in the queue; `--json` output gives the address without it. When a video is converted, `ffmpeg` reads it from the caster on `127.0.0.1` at an unguessable address, and the caster fetches it from the server with the token in a header, so no command line or environment on this machine holds the token. That relay address is in `ffmpeg`'s arguments, so another program on this machine could watch the video through it while it plays, but never learn the token; the address stops working a few videos later. When Rimokon itself asks the server (to browse, or for the relay), the token goes only to the same server (same host and port, and `https` never down to `http`): a redirect to another host goes without it, and so does any address an HLS playlist names on another server (a segment, a key, another playlist), which also loses a token in its query. A link's cookies and `Authorization` header are kept to the link's server the same way. When the TV plays a video directly, the token is in the address the TV fetches, and the TV follows any redirect from there on its own, beyond Rimokon's reach. Anyone with the token (or that address) can play from your server: on a TV you don't trust, revoke it (Jellyfin: *Dashboard > Devices* or *API Keys*; Plex: *Authorized Devices*).
- Your Plex account (`rimokon plex login`): you type a code at plex.tv, and no password here. Rimokon makes a key pair and an ID for each sign-in, and keeps them with its token in `~/.config/rimokon/keys/plex/account.json` (`0600`). It proves itself with the key, so the token is good for a week at most, and Rimokon renews it. The account's token goes only to plex.tv, over HTTPS with its certificate checked. plex.tv gives a key for each server you reach. That key goes only to that server, over HTTPS with its certificate checked, or to this computer itself. A server without secure connections can't be used with the sign-in: allow them in its settings, or add it with `rimokon library add plex`. Both stay out of addresses, logs, command lines and the cast queue. Plex wants one thing in an address: while you sign in, a short-lived proof signed by the new key. Signing in, `rimokon plex servers` and `use`, `rimokon plex bind`, and a server that moved are all that ask plex.tv. `rimokon plex logout` deletes all of it here. Remove Rimokon from your account too, in Plex Web under *Settings > Authorized Devices*.
- The Plex app on a TV (`rimokon plex bind`): which app is on which TV is in `~/.config/rimokon/keys/<tv>.plex-player` (`0600`). Rimokon asks that app what it plays and tells it to play, pause or stop over your home network, in plain HTTP as Plex's own remote control does, or through the Plex server if the app is only reachable there. That names the film by its number on the server, the place in it and the server's address, and never a key: the app plays with its own sign-in. Titles show up in `rimokon status` only for a TV where you turned them on with `rimokon plex titles`, and never in the log.
- `rimokon devmode` talks to LG's developer servers to check and renew the session. Once its token is saved, `rimokon doctor` and `rimokon screen setup` check it there too.
- While a remote is open (the window, the Mac app's, or the phone's once you press its keys) and an LG TV is showing YouTube, Rimokon links to YouTube the way a phone's cast button does, to show what's playing and where.
- What else leaves your home network, and when, is under [Privacy](../README.md#privacy).
