# Configuration and security

Rimokon keeps what you set up in one file, `~/.config/rimokon/config.toml`. This page has every setting, and says how Rimokon looks after your keys and your network.

## Configuration

`rimokon setup` writes your TVs and speakers into the file, and you can change it by hand. (With `$XDG_CONFIG_HOME` set, it's `rimokon/config.toml` in there.) `rimokon help config` is a short reminder, and there's [an example](../examples/config.toml) to start from.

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

- The file is plain TOML. `default`, `apps` and `video_dirs` go at the top, before the first `[table]`.
- Write whole paths. Nothing in the file is expanded, such as `$HOME`, and nothing is run.
- A mistake in it stops a command before it does anything. The message names the file and the line, and the command ends with 2. `rimokon doctor` says it too.
- When Rimokon changes the file, your comments stay. If it can't change it safely, it asks you to do it yourself. If the file is a link to your dotfiles, the link stays too.
- After you change something under `[cast]`, run `rimokon cast quit`. The next cast starts with the new setting.

**The file comes first.** What's in it counts, whatever the environment says. Only what isn't in it is taken from the environment, by the names in the next table. There, the apps have commas between them, and the folders colons. For one command, `-t` and `-s` pick another TV or speaker, and so do `RIMOKON_TV` and `RIMOKON_SPEAKER`. `RIMOKON_NO_DISCOVERY=1` counts too, whatever the file says. `-s` takes an address too, such as `-s heos:192.168.1.41`. Without a kind, it's taken for a Sonos.

**Another address for one command:** write `RIMOKON_LG_HOST=192.168.1.50` before it. The others are `RIMOKON_SAMSUNG_HOST`, `RIMOKON_ANDROIDTV_HOST`, `RIMOKON_FIRETV_HOST`, `RIMOKON_ROKU_HOST`, `RIMOKON_CAST_HOST`, and `RIMOKON_CEC_ADAPTER` for the adapter of a TV over HDMI-CEC.

**What Rimokon finds out by itself,** such as an address, goes into the file as well. If it can't write there, as when home-manager makes the file, it goes into `~/.local/state/rimokon/learned`. Your file wins over that: for a TV key by key, so that `speaker = ""` or `false` in your file counts, and for a speaker or a library as a whole. Only the [new address of a TV or speaker](using-beam.md#when-a-tv-changes-address) is used although your file has the old one. It counts until you change the address in the file.

Pairing keys aren't in this file. They're in the `keys` folder beside it. Keep that one out of your dotfiles.

### General settings

| In `config.toml` | In the environment | What it is |
|---|---|---|
| `default` | `RIMOKON_TV` | The TV that commands go to. Without it, the first one |
| `apps` | `RIMOKON_APPS` | Your [favourite apps](using-beam.md#app-buttons-your-favourites), in your order, such as `["Netflix", "YouTube"]`. Without it: Netflix, YouTube, Prime Video and Plex. `[]` is none |
| `video_dirs` | `RIMOKON_VIDEO_DIRS` | The folders with your videos, for the Cast window. Without it: Videos, Downloads and Movies in your home folder. `[]` is none |
| `cast.hwenc` | `RIMOKON_CAST_HWENC` | What converts a video: `"auto"`, or `"vaapi"`, `"nvenc"`, `"videotoolbox"` (on a Mac), or `"off"` for the processor alone. `"auto"` by default |
| `cast.dlna_port` | `RIMOKON_DLNA_PORT` | The port that TVs fetch a cast from, 8765 by default. With 0 it's another one each time, which `rimokon firewall` can't open |
| `cast.proxy_dns` | `RIMOKON_CAST_PROXY_DNS` | `true` has a proxy look up the names that only it knows ([more](#discovery-debugging-and-proxies)) |
| `cast.debug` | `RIMOKON_CAST_DEBUG` | `true` writes down what the TV asks and answers while you cast ([more](#discovery-debugging-and-proxies)) |
| `screen.layout` | `RIMOKON_SCREEN_LAYOUT` | [The wireless screen](wireless-screen.md): `"extend"` or `"mirror"`. `"extend"` by default |
| `screen.mode` | `RIMOKON_SCREEN_MODE` | Its size and rate, `"3840x2160@60"` by default |
| `screen.scale` | `RIMOKON_SCREEN_SCALE` | How large everything is on it, 2 by default |
| `screen.pos` | `RIMOKON_SCREEN_POS` | Where it is beside your other screens, as Hyprland writes it. `"auto-right"` by default |
| `screen.audio` | `RIMOKON_SCREEN_AUDIO` | Where the sound goes meanwhile: `"tv"` or `"local"`, this computer. `"tv"` by default |
| `discovery.disabled` | `RIMOKON_NO_DISCOVERY` | `true` has Rimokon search for nothing ([more](#discovery-debugging-and-proxies)) |
| `log.debug` | `RIMOKON_LOG_DEBUG` | `true` puts more detail into [the log](using-beam.md#the-log). `rimokon logs --debug-on` and `--debug-off` change it |
| `log.max_bytes` | `RIMOKON_LOG_MAX` | How large the log can get, 1048576 (1 MB) by default |
| `web.port` | `RIMOKON_WEB_PORT` | The port of `rimokon web`, 8770 by default. `--port` comes first |
| `environment.NAME` | `NAME` | A variable for Rimokon and the programs that it starts, such as `https_proxy`. Always a string |

### A TV's settings

Each TV has a table, `[tv.<name>]`. The name has lowercase letters, digits and underscores.

| Key | For | What it is |
|---|---|---|
| `kind` | Every TV | `"lg"`, `"samsung"`, `"androidtv"`, `"firetv"`, `"roku"`, `"chromecast"`, `"dlna"` or `"cec"`. A TV with a `host` and no `kind` is taken for an LG |
| `host` | Every TV | Its IP address or host name. Over HDMI-CEC it's `"auto"`, or an adapter from `rimokon adapters`, such as `"/dev/cec0"` |
| `mac` | Every TV in the network | Its MAC address. It's needed for turning the TV on, and for finding it again [at another address](using-beam.md#when-a-tv-changes-address) |
| `speaker` | Every TV | The speaker that plays its sound, by its name here. `""` is none |
| `speaker_power`, `speaker_input` | A TV with a Denon or Marantz receiver | With `true`, `rimokon on` turns on the receiver too and chooses the input that `speaker_input` names, such as `"TV"` ([more](using-beam.md#denon-and-marantz-av-receivers)) |
| `remote` | Every TV and speaker in a network | `true` is for one that you reach [over a private network, away from home](using-beam.md#away-from-home): Rimokon doesn't search for it, sends it no wake packet and no files of yours. `false` is for one at home, also over a tunnel. Without it, Rimokon looks at the way there itself |
| `wake_relay` | A TV that's away | The SSH alias of a computer at home that [turns the TV on for you](using-beam.md#turn-a-tv-on-from-away) |
| `youtube_account` | LG | The account that Rimokon chooses when YouTube asks “Who's watching?”: 1 is the first from the left, and `"guest"` is *Watch as guest* ([more](using-beam.md#youtube-asks-whos-watching)) |
| `cast` | Android TV | Its Cast ID, for casting over Google Cast. `"no"` is for casting over DLNA |
| `adb`, `adbport` | Android TV | `true` once [network debugging](using-beam.md#android-tv-network-debugging-adb) is set up, and the port of Wireless debugging. `rimokon tv adb setup` writes both |
| `sdb` | Samsung | `true` has Rimokon ask a TV in Developer Mode [for its apps](using-beam.md#samsung-tvs) |
| `addr` | HDMI-CEC | Its logical address, 0 to 14. A TV usually has 0, the default |
| `api_port`, `pair_port` | Android TV, Fire TV, Roku | Its ports, if they aren't the usual ones: 6466, 5555 and 8060 for commands, and 6467 for pairing with an Android TV |

`rimokon link none` clears a speaker link, also one that Rimokon made.

### Speakers and library servers

A speaker has a table `[speaker.<name>]`. You need no TV for it: `rimokon -s arc vol 20` is for the speaker `arc`.

| Key | What it is |
|---|---|
| `kind` | `"sonos"`, `"heos"`, `"musiccast"`, or `"denon-avr"` for a Denon or Marantz receiver over IP Control |
| `host` | Its IP address or host name |
| `zone` | MusicCast: `"main"`, or `"zone2"` to `"zone4"`. `"main"` by default |
| `pid` | HEOS: the player's ID. It's needed when one device has several players and none is at its address |
| `port` | Its port, if it isn't the usual one |
| `remote` | As for a TV |

A media server has a table `[library.<name>]`, which `rimokon library add` writes:

| Key | What it is |
|---|---|
| `kind` | `"jellyfin"`, `"plex"` or `"dlna"` |
| `url` | The server's address |
| `user` | The user on a Jellyfin server |
| `server` | The server's own ID. Rimokon plays from it only while that's the same |

The server's key isn't here. It's in the `keys` folder too.

### Saved shows

`rimokon shows add family` saves a table for the button. It works on each of your TVs that can open the app, and a scene uses the same name.

```toml
[show.family]
service = "Netflix"
id = "movie:81411100"
```

Only the service and the title's public ID are kept, and nothing else from the link that you pasted. Both the name and the ID say what you watch. [Which links to use and what each TV can open](using-beam.md#a-button-for-a-film-a-series-or-a-clip).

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

An [activity](using-beam.md#activities) needs no settings of its own: it's a scene that you start with `rimokon activity`. What Rimokon has to remember for it is in `$XDG_STATE_HOME/rimokon/activities` (normally `~/.local/state/rimokon/activities`), which only you can read. It says which TV and speaker it was, how loud they were, and which app or input was on. It's for this computer alone: don't pass it on.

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

**Android TV and HDMI-CEC during quiet hours**. Rimokon can only press keys there. **The limit holds only on a receiver with equal, constant steps** in both directions and reliable volume reports. If a receiver changes the step or somebody else changes the level during a press, it may already have gone too far by the time it answers. Use the receiver's own limit if you need a hard ceiling.

- **You may hear a brief dip.** Before turning up, Rimokon presses Down once to measure a step. It checks the limit again, presses Up to return to the starting volume, and waits to hear that exact level. For example, at 40 with a limit of 50 and a step of 12, it goes to 28, returns to 40 and refuses the increase. It never tries 52.
- **Zero can hide part of a step.** At zero, or if Down reaches zero, Rimokon sends no Up. Set a level once by hand, or remove the limit for this device. If a new level or the return can't be confirmed, it stops and says so. The sound may stay quieter. Check it on the receiver before trying again.
- **The step must stay the same.** Rimokon checks each press and stops at the first different step. Each new request measures again. The first requested increase must fit below or exactly at the limit. After that Rimokon keeps two steps clear before each press. A numbered request can stop lower and prints the level reached. Without a reported level it refuses to turn up at all. Over HDMI-CEC only an audio system reports it. It reports 0 to 100, whatever steps it has itself, so steps that come out one apart count as the same, and Rimokon keeps room for the larger one.

This has only been tested with simulated TVs so far.

### Calls on this computer

On Linux, Rimokon can [pause the TV during a call](using-beam.md#pause-the-tv-during-a-call). Without this table it doesn't:

```toml
[calls]
pause = true
only = ["zoom", "firefox"]
ignore = ["discord"]
```

| Key | What it is |
|---|---|
| `pause` | `true` pauses the TV while this computer is on a call |
| `only` | Only these apps count as a call. Without it, or with an empty list, every app that uses the microphone does, except the quiet ones below |
| `ignore` | These apps never count, also when `only` names them |

- **Apps for calls:** `zoom`, `teams`, `webex`, `jitsi`, `discord`, `slack`, `signal`, `telegram`, `whatsapp`, `element`, `mattermost`, `zulip`, `rocketchat`, `nextcloud`, `viber`, `wire`, `jami`, `linphone`, `gnome-calls`, `mumble`, `teamspeak`, `steam`.
- **Browsers,** for a call on a page: `firefox`, `librewolf`, `zen`, `waterfox`, `floorp`, `chrome`, `chromium`, `brave`, `edge`, `vivaldi`, `opera`, `epiphany`, `falkon`, `qutebrowser`. Which page it is, Rimokon can't see.
- **`electron`** is an app that runs with the Electron of your distribution, as some packages for calls do. It says no more about itself.
- **Quiet apps,** which use the microphone for something else. They count only when `only` names them: `voxtype`, `whisper`, `pavucontrol`, `pwvucontrol`, `wiremix`, `pulsemixer`, `easyeffects`, `noisetorch`, `cava`, `quickshell`, `plasmashell`, `gnome-control-center`, `obs`, `audacity`, `ffmpeg`, `arecord`, `parec`, `pw-record`, `rimokon`.
- **Any other program:** `program:` and its file name, such as `program:my-softphone`.

Run `rimokon doctor` during a call to see the name of the app that uses the microphone, and whether it counts. A name that Rimokon doesn't know is a mistake, as it is for any other setting: the message names the line. The media keys' program keeps the last good rules until it's put right.

### Discovery, debugging and proxies

Rimokon searches the network when you run `rimokon discover` or `rimokon setup`, when you look for a media server with `rimokon library discover dlna`, and for two seconds at most when a command finds that [a TV or speaker isn't at its address any more](using-beam.md#when-a-tv-changes-address). `rimokon status`, schedules and Home Assistant never search.

`rimokon discover` and `rimokon setup` take at most twelve seconds for it, and work like this:

- **Asking everyone:** Rimokon sends the usual searches (SSDP and mDNS), as other apps do.
- **Asking one by one:** it also asks the addresses near this computer directly, so a firewall that drops the answers to a search doesn't hide a TV or speaker. This covers a private IPv4 network up to a /22, or the /24 around this computer when the network is larger, and up to 1,024 addresses in all. If there are more, each search starts at another place. It tries eight ports on each: 3001 (LG), 8001 (Samsung), 6466 (Android TV), 8009 (Google Cast), 1400 (Sonos), 1255 (HEOS), 80 (MusicCast) and 5555 (a Fire TV's ADB debugging).
- **Not asked:** networks of containers, virtual machines and VPNs, tailnets included. For a TV that a search can't reach, give its address: `rimokon setup <its address>`. A TV over a VPN also needs its kind: see [Away from home](using-beam.md#away-from-home).
- **A Cast display found only by its address** is listed with casting. Its own ID isn't trusted, so setup asks you before it takes the place of a TV you saved.
- **A speaker** is listed only when it says itself what it is: an open port isn't enough. Sonos or HEOS speakers that play as a group are listed once, with the other rooms named; `rimokon setup` names those you haven't saved too, and `rimokon setup <its address>` adds one. A speaker you saved by a host name is recognised: the name is looked up, for two seconds at most, and not with discovery off.
- **One search at a time:** a second one says that another is running and ends with 1, without a list.

**Turning it off:** with `disabled = true` under `[discovery]`, or `RIMOKON_NO_DISCOVERY=1` before one command, Rimokon searches for nothing and sends no wake packets. So it can't turn on a TV that needs one: `rimokon on` says why, and so do a schedule and Home Assistant. TVs and speakers with an address in your settings go on working. This isn't a wall around Rimokon: it still talks to those, and a program like `soco-cli` does what it likes.

**More detail when something is wrong:** `RIMOKON_DEBUG=1 rimokon <command>` puts more about one command into [the log](using-beam.md#the-log), and `rimokon logs --debug-on` about all of them, until `rimokon logs --debug-off`. `RIMOKON_LG_DEBUG=1 rimokon tv status` prints how long an LG took to connect and to answer.

For casting, set `debug = true` under `[cast]`, or start the caster with `RIMOKON_CAST_DEBUG=1`. Run `rimokon cast quit` first, as only a new one reads it. It then writes what the TV asks for, what it says while a video starts, what it answers, and how long each took, into `~/.local/state/cast/daemon.log`. That goes for a message, a test pattern and a presented page too.

**Proxies:** Rimokon goes by `http_proxy`, `https_proxy`, `ftp_proxy`, `all_proxy` and `no_proxy`, or the same in capitals. A proxy's password is best kept in the environment, and not in this file. If only the proxy can look up a name, as in some companies, set `proxy_dns = true` under `[cast]`. Rimokon then gives such names to the proxy, and can't check where they lead. It still looks up the others itself. [Troubleshooting](troubleshooting.md) says what doesn't work over a proxy.

### Coming from v0.10 or older

Rimokon reads only `config.toml`. The plain `config` file of v0.10 and older isn't read any more, and the command that converted it, `settings migrate` in v0.11.0 to v0.13.0, is gone. Your old file is left as it is. While only that one is there, commands stop and say so, so that none goes to a TV you didn't mean.

Either run `rimokon setup` to set up your TVs and speakers again, or write a `config.toml` with the values of the old file. A TV that keeps its name there keeps its pairing too, because the keys are still in the `keys` folder.

| In the old file | Now |
|---|---|
| `BEAM_TV` | `default` |
| `BEAM_TV_<name>` | A table `[tv.<name>]`. The first word is the `kind`, the second the `host`, and each `word=value` after them a key of that name (`sonos=` is `speaker`) |
| `BEAM_SPEAKER_<name>` | A table `[speaker.<name>]`, in the same way |
| `BEAM_SONOS_<name>` | A table `[speaker.<name>]` with `kind = "sonos"` and the address as `host` |
| `BEAM_LIBRARY_<name>` | A table `[library.<name>]`. The first word is the `kind`, and the second the `url` |
| `BEAM_APPS` | `apps` |
| `BEAM_VIDEO_DIRS` | `video_dirs` |
| `CAST_HWENC`, `CAST_PROXY_DNS`, `CAST_DEBUG` | `hwenc`, `proxy_dns` and `debug` under `[cast]` |
| `DLNA_PORT` | `dlna_port` under `[cast]` |
| `TV_SCREEN_LAYOUT`, `TV_SCREEN_MODE`, `TV_SCREEN_SCALE`, `TV_SCREEN_POS`, `TV_SCREEN_AUDIO` | `layout`, `mode`, `scale`, `pos` and `audio` under `[screen]` |
| `BEAM_NO_DISCOVERY` | `disabled` under `[discovery]` |
| `BEAM_LOG_DEBUG` | `debug` under `[log]` |
| `BEAM_LOG_MAX` | `max_bytes` under `[log]` |
| `BEAM_WEB_PORT` | `port` under `[web]` |

Until v0.13.0 these names worked in the environment too. Now a command stops while one of them is set, and says the new name.

## Security notes

- **Your keys.** Pairing keys, tokens and the Android TV certificate are stored in `~/.config/rimokon/keys/`, readable only by you (`0600`, folder `0700`). Anyone with them can control your TV.
- **On the way to a TV.** The remote control of an LG, a Samsung, an Android TV and a Cast device goes over an encrypted connection, with a certificate that the device made itself. No authority vouches for that. An Android TV is known by the key of its certificate, which Rimokon remembers ([how](using-beam.md#when-a-tv-changes-address)). The certificates of the others aren't checked. What goes to a Roku, a Fire TV or a speaker isn't encrypted.
- **HDMI-CEC.** A TV over HDMI-CEC needs no network and no pairing: anything on the HDMI cable can send it commands, so Rimokon keeps nothing for it in `keys/`.
- **Your voice.** [Talking to an Android TV](using-beam.md#talking-to-an-android-tv) records from your default microphone, from when you start until you're done, and for half a minute at most. On Linux `pw-record` or `arecord` does that, and on a Mac Rimokon Sound, a small app inside the Rimokon app. It gives the sound to `rimokon` through a socket that only you can open. The sound is only in memory and on its encrypted way to that TV, never in a file or in the log. `rimokon web`, `rimokon mcp` and schedules have no command that turns the microphone on, and a scene can't have one.
- **Casting.** While casting, Rimokon shares only the video that's playing, on the casting port (8765 by default) at an unguessable URL, and answers only the TV it's casting to (and this machine).
- **Google Cast.** Rimokon connects to a Cast device on the device's own port (8009). `rimokon setup` finds Cast devices with an mDNS question (`_googlecast._tcp`) to each address on your network, and trusts only the address an answer comes from. Subtitles for a Cast device are served as WebVTT that any web page may read (its player needs that), at the same unguessable URL, to the TV only.
- **The phone page.** `rimokon web` answers only requests that carry its key (from the link it prints, then a cookie on the phone), runs only a fixed list of Rimokon commands, and can't open or list files on this machine. It's plain HTTP, so anyone who can watch your Wi-Fi traffic could see the key; use it on a network you trust, and `rimokon web --new-token` if the link leaks: it signs every phone out at once, even from a `rimokon web` that's already running. A connection that sends nothing, or a partial request, is dropped after 10 seconds.
- **A guest.** [A guest's link](using-beam.md#a-link-for-a-guest) has a random key of its own, which opens nothing but the guest's page. Its TV, its end and its volume limit are kept in `rimokon web`'s memory, with only a digest of the key, and are checked for every press. Links are made, listed and ended only from the computer that runs `rimokon web`, by a command that proves it knows your key without sending it.
- **The browser.** The [Send to TV browser extension](../extension/README.md) talks to `rimokon web`'s `/cast` and `/tvs` with the key in an `X-Rimokon-Token` header, never in an address, and the link to send in a JSON body (a link in the query string is refused). `rimokon web` lets only browser extensions read those answers from another origin (CORS for `chrome-extension://` and `moz-extension://`, never with cookies), and refuses `/cast` and `/tvs` from any other website even with the key. The bookmarklet's `/send` page carries no key: it uses the cookie of a browser that opened the link, and sends nothing until you click. The extension has no host permissions: it reads only the tab you click it on, when you click.
- **Speakers.** Volume on a Denon or Marantz speaker with `kind = "heos"` goes over the HEOS CLI (TCP port 1255), and on a Yamaha over its Extended Control HTTP API (port 80), both on your network only, with short timeouts, size limits on the replies, and no redirects followed.
- **Links.** A link can carry an access token, and any program on your computer can read another's command line (`ps`, `/proc`). So Rimokon keeps links out of them:
  - The Linux remote and caster, the Mac app, `rimokon web`, `rimokon mcp` and `rimokon mpris` hand over a pasted link, a file path and a YouTube search on stdin (`rimokon cast --stdin`, `rimokon cast play|add --stdin`, `rimokon tv youtube|ytsearch|open --stdin`, `rimokon youtube search --on-tv --stdin`), and `rimokon web` and `rimokon mcp` the text to type as well. That's at most 16 KB a line, and 1 MB for a list. A file whose name has a line break in it can only be cast from a terminal.
  - yt-dlp gets a link in the same way (`--batch-file -`). ffmpeg reads the video through the cast service, at a loopback address with a random key. The service fetches it with the link's headers, checks the server's certificate, and follows redirects only to web addresses. An HLS playlist comes back rewritten, so that its segments go that way too.
  - A scene's lines are in no command line either: the Rimokon that runs one gets it in its environment, which only your own programs can read, and `cast` gets its links on stdin. Text typed over adb goes on adb's stdin, and so does the code that pairs with an Android TV's wireless debugging.
  - Errors say "the link" instead of quoting it. The cast queue and the remembered positions, which hold the links, are readable only by you.
  - **What still shows:** that loopback address, and a local file's path, which ffprobe and ffmpeg are given as it is. Another program on the computer, yours or another user's, could watch the video through the address while it plays, but never learn the link. And `rimokon cast URL` in a terminal puts the link in that command's line, as any command does.
- **DLNA media servers.** `rimokon library discover dlna` asks the network for them. They need no sign-in, and a TV may fetch a plain MP4 from one itself ([more](using-beam.md#from-a-dlna-media-server)).
- **Jellyfin and Plex** (`rimokon library`, `rimokon plex use`). Rimokon keeps the server's token in `~/.config/rimokon/keys/library/<name>.token` (`0600`). With a Jellyfin password session, an anonymous device identity is in that file too. Your password goes to the server once and is never saved.
  - **To the server:** requests carry the token in a header. It goes only to the same server (same host and port, and `https` never down to `http`). A redirect to another host goes without it, and so does any address that an HLS playlist names on another server (a segment, a key, another playlist), which also loses a token in its query. A link's cookies and `Authorization` header are kept to the link's server in the same way.
  - **To the TV, from Plex:** nothing. A TV always fetches the video from this computer.
  - **To the TV, from Jellyfin:** to play a video directly, the TV gets the server's address with the token in it (`ApiKey=`). That address goes only to the TV, in the cast request, and is never printed, logged or saved in the queue. `--json` gives the address without it. The TV follows any redirect from there on its own, beyond Rimokon's reach.
  - **When a video is converted,** `ffmpeg` reads it from the caster on `127.0.0.1` at an unguessable address, and the caster fetches it from the server. So no command line or environment on this machine holds the token. Another program on this machine could watch the video through that address while it plays, but never learn the token. The address stops working a few videos later.
  - **Anyone with the token** (or that address) can play from your server. On a TV you don't trust, revoke it (Jellyfin: *Dashboard > Devices* or *API Keys*; Plex: *Authorized Devices*).
- **Your Plex account** (`rimokon plex login`). You type a code at plex.tv, and no password here. Rimokon makes a key pair and an ID for each sign-in, and keeps them with its token in `~/.config/rimokon/keys/plex/account.json` (`0600`). It proves itself with the key, so the token is good for a week at most, and Rimokon renews it. The account's token goes only to plex.tv, over HTTPS with its certificate checked. plex.tv gives a key for each server you reach. That key goes only to that server, over HTTPS with its certificate checked, or to this computer itself. A server without secure connections can't be used with the sign-in: allow them in its settings, or add it with `rimokon library add plex`. Both stay out of addresses, logs, command lines and the cast queue. Plex wants one thing in an address: while you sign in, a short-lived proof signed by the new key. Signing in, `rimokon plex servers` and `use`, `rimokon plex bind`, and a server that moved are all that ask plex.tv. `rimokon plex logout` deletes all of it here. Remove Rimokon from your account too, in Plex Web under *Settings > Authorized Devices*.
- **The Plex app on a TV** (`rimokon plex bind`). Which app is on which TV is in `~/.config/rimokon/keys/<tv>.plex-player` (`0600`). Rimokon asks that app what it plays and tells it to play, pause or stop over your home network, in plain HTTP as Plex's own remote control does, or through the Plex server if the app is only reachable there. That names the film by its number on the server, the place in it and the server's address, and never a key: the app plays with its own sign-in. Titles show up in `rimokon status` only for a TV where you turned them on with `rimokon plex titles`, and never in the log.
- **LG's Developer Mode.** `rimokon devmode` talks to LG's developer servers to check and renew the session. Once its token is saved, `rimokon doctor` and `rimokon screen setup` check it there too.
- **YouTube.** While a remote is open (the window, the Mac app's, or the phone's once you press its keys) and an LG TV is showing YouTube, Rimokon links to YouTube the way a phone's cast button does, to show what's playing and where.
- **The internet.** What else leaves your home network, and when, is under [Privacy](../README.md#privacy).
