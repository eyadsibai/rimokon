# Using Rimokon

Setting up, several TVs and speakers, scenes, media keys, your phone as a remote, AI agents, and every command.

## Try it without a TV

Run `rimokon demo`. It starts a simulated LG TV and Sonos speaker on this computer and prints a private browser link. Open it here to see what the TV and speaker do as you type. You can also press the buttons in the browser.

Enter these at the `demo>` prompt. Raising the volume changes the linked speaker. Adding `tv` changes the TV itself.

```text
rimokon status
rimokon vol up
rimokon tv vol up
rimokon key home
rimokon sonos volume
rimokon cast sample.mp4
rimokon cast status
rimokon cast pause
rimokon cast resume
rimokon cast stop
```

`sample.mp4` always means the bundled 20-second test clip, even if your folder contains a file with that name. If it has ended before you pause it, cast it again. The demo plays the clip offline and rejects other files, folders and links. To cast your own files, exit the demo and run `rimokon setup`.

Type `exit` or press Ctrl+C to stop. Closing the browser leaves the prompt running. Each session has its own temporary settings and pairing keys. The demo never reads your settings, discovers devices or contacts a real TV or speaker. **Commands in another terminal still use your normal setup.**

## First run

Turn the TV on, then:

```sh
rimokon setup
```

It searches your network (usually a few seconds), lists the TVs and speakers (Sonos, Denon/Marantz HEOS, Yamaha MusicCast) it finds, and sets up the one you pick:

```text
searching the network for TVs and speakers...

  1) LG webOS TV OLED83C1PVA — 192.0.2.20  (LG webOS: full control)
  2) BRAVIA 4K VH2 — 192.0.2.31  (Android/Google TV: full control)

Which TV? [1-2] 1
connecting (if the TV asks whether to allow this machine, accept it)...
use the Sonos Arc Ultra at 192.0.2.40 for volume? [Y/n]
your firewall (ufw) would block casting; allow the TV to reach this machine? (asks for sudo) [Y/n]
done. Try: rimokon status
```

- **Accept the prompt on the TV** the first time. An Android TV shows a code to type instead.
- Setup gives each TV a short name (you can pick your own, like `living_room`; names are `a-z`, `0-9` and `_`, and accented letters become plain ones), saves every speaker under its room name (folding accents there too), and asks which speaker plays each TV's sound.
- An LG without webOS, such as one of 2013 or older, and a Samsung from before 2016 are set up as TVs to cast to (`dlna`). Rimokon has no remote for them yet. If you have such an LG, [its answer helps](../CONTRIBUTING.md#a-tv-that-rimokon-cant-control-yet).
- It writes it all to `~/.config/rimokon/config.toml` ([Configuration](configuration.md#configuration)).
- It works with a host firewall on, and it is safe to run again, to add another TV, say.
- Nothing found? See [Troubleshooting](troubleshooting.md#troubleshooting); you can also give the TV's address: `rimokon setup 192.0.2.20`. `rimokon discover` just lists what's on the network.
- Your firewall may drop the answers to a search. So setup also asks the addresses near this computer one by one, for most kinds of TV and speaker. Only one search runs at a time: a second one says so and ends with exit code 1. [How the search works](configuration.md#discovery-debugging-and-proxies).
- On Linux with `libcec` installed, it also offers the TV this computer is plugged into, over HDMI-CEC, with no network ([what that needs](install.md#a-tv-over-hdmi-cec)).

Then try:

```sh
rimokon status
rimokon tv vol 20
rimokon cast ~/Videos/some-movie.mkv
```

### Check where a command would go

Run `rimokon explain bedroom vol 20` before changing the volume. Rimokon uses the same TV names, unique prefixes, default TV, linked speaker and `-t` / `-s` options as the actual command. For example, `rimokon explain bedroom tv vol 20` shows the TV's own volume route. `rimokon explain --json -t bedroom vol 20` prints the same plan in JSON.

Use `rimokon cast --plan movie.mp4` for a media plan, with `--to den,box` or `--all` for a broadcast. `--json` gives a versioned plan. It uses a bounded read-only ffprobe of a regular local video or music file and reports direct playback, repackaging, conversion, known HDR and DASH, and the TVs requiring a shared stream conversion. Receiver models and playback limits, hardware encoder availability, folders, stdin, links, library items and manifests may leave the plan incomplete. Rimokon does not fetch them, contact devices, wake a TV, start the caster, or write settings or state. Arguments, addresses and raw settings and probe errors are omitted. Put `--plan` immediately after `cast`. A missing local file is a refusal, and a misplaced `--plan` flag is rejected before casting or queue control.

Command explanation reads the settings and uses the current environment. It never discovers, contacts, pairs, wakes or changes a device, runs a child command, or writes settings, learned state or a log. Media planning has the same restrictions, with one bounded local ffprobe invocation for a supported regular video or music file. It reports an address override by its variable name and omits actual addresses, command arguments, links and secrets. An ambiguous or missing configured selection is a refusal. If a TV name is also a scene, put `-t TV` before `explain` or `cast --plan` to select the TV explicitly. Availability and arguments are checked during execution. When capability depends on runtime state, the plan is incomplete. It is also incomplete when no pairing key for the TV is saved on this computer; the notes then say which TV it is and give the command to pair it. The TV itself isn't asked, so an older Samsung TV that needs no key gets that note too. Android TV remote pairing also requires verification at execution.

The JSON has schema version `1`, a `command` and `verb`, `complete`, and a list of `targets`. Each target gives its role, configured name (if known), kind, selection reason, address source and capability. An address override that points elsewhere also reports the originally selected name. Incomplete and refused plans have a false `complete`. The `notes` explain unknowns, and `error` describes a refusal. A media target also gives `mode`, `reason` and, when known, the TV names in `forced_by`. Known HDR or DASH sources have `hdr` or `dash` set to true. Keep the plan and execution separate when using it in automation.

## Away from home

Rimokon can control your TVs and speakers from somewhere else, over a private network that you have set up
yourself, such as Tailscale or WireGuard. It never installs or changes that network, and opens no port for
it. All of this was tried with simulated TVs and routes only, not over a real private network yet.

### Two ways to reach the TV

**A computer at home passes you on.** This works for every TV and speaker, as nothing runs on them. Tailscale
calls that computer a [subnet router](https://tailscale.com/docs/features/subnet-routers). It can be a small
server or a Raspberry Pi that's always on, or an Apple TV or Android TV with Tailscale's app. On a computer with
Linux, once IP forwarding is on, this offers a home network whose addresses start with 192.168.1:

```sh
sudo tailscale set --advertise-routes=192.168.1.0/24
```

Then approve the route on Tailscale's *Machines* page. Most laptops take the route by themselves. One with Linux
has to be told once:

```sh
sudo tailscale set --accept-routes
```

The TVs keep their addresses, so what you set up at home works from away as it is. Reserve those addresses in
your router, as Rimokon can't look for a TV from away. If the place where you are uses the same addresses as
your home, a TV's address may lead to something else there.

**The TV runs Tailscale itself.** An Android TV or Google TV can. It then has a name and an address of its own.
Set it up by one of them:

```sh
rimokon setup --remote den.example.ts.net --kind androidtv --name den
rimokon -t den vol 20
```

This asks only that address. Somebody has to be at the TV, to accept what it asks or to read its code to you.

### Say that a TV is away

Rimokon sees by itself when this computer reaches a TV's address through a tunnel of Tailscale, WireGuard,
OpenVPN or ZeroTier. It sends nothing to find that out, and looks again with each command. `rimokon doctor`
says so, and `rimokon status --json` has it as `via`, which is `tailscale` or `routed`.

On Linux it goes by the tunnel's name, such as `tailscale0`, `wg0` or `tun0`. It also knows a name that Tailscale
gives to a device, such as `den.example.ts.net`, and Tailscale on a Mac. It can't tell for a tunnel with another
name, for a TV saved by another name, or on a Mac with another VPN. Say it there yourself, in `config.toml`. A new
TV gets the line from `rimokon setup --remote`. For a speaker, write it into the speaker's table by hand, as in
`[speaker.arc]`:

```toml
[tv.den]
kind = "lg"
host = "192.168.1.20"
remote = true
```

With `remote = true` the TV counts as away wherever you are, also at home. With `remote = false` it never
does. That's for a home router that lets the TV fetch from this computer through the tunnel. Finding the TV and
turning it on may still fail then. Without the line, Rimokon decides.

Rimokon waits three seconds longer for a TV or speaker that's away, as the way is longer. A remote's keys have no
longer than at home: one that takes more than about a second to get there is dropped, so that it doesn't come late.

### What works from away

| | From away |
|---|---|
| Keys, volume, mute, apps, inputs, status, `rimokon notify`, and turning a TV off | Yes |
| Speakers | Yes |
| Pausing and stopping what plays on a Cast device | Yes |
| `rimokon youtube` and `rimokon open`: a video or a web page in the TV's own app | Yes. The TV loads it over its own internet connection |
| `rimokon cast` with a link straight to a video or music file | Yes. The TV fetches it by itself, [as it is](#cast-a-link-from-away) |
| Turning a TV on | Only with [a computer at home](#turn-a-tv-on-from-away) that does it for you |
| Pairing | Yes, when somebody is at the TV |
| Casting your own files, your media library, a page with a video on it, a playlist or an HLS stream; `--transcode` and `--audio` | No. The TV would have to fetch them from this computer |
| The second screen, presentations, test patterns and full-screen messages | No, for the same reason |
| Finding TVs, and finding one again when its address has changed | No. A search doesn't leave the network that this computer is on |

A Samsung or DLNA TV is first asked where it takes its volume, and that answer may not find its way back through a
subnet router. Rimokon can't read or set the volume then, or mute the TV, and says so. On a Samsung, `rimokon vol up`
and `rimokon vol down` still work.

Rimokon says no before it converts or sends anything. A broadcast to several TVs leaves out those that are away.
For what doesn't work, use Rimokon on a computer at home, for example `ssh home-box rimokon cast film.mkv`.

To use the [phone page](#from-your-phone) from away, run `rimokon web` at home on that computer's own address,
127.0.0.1, behind an encrypted tunnel that ends on the same computer and asks who you are. Don't open it through
a subnet router. The last part of that way is plain HTTP, and the page's key would go over it.

### Cast a link from away

`rimokon cast <link>` gives the TV the link itself, with any key that's in it. The link has to lead straight to a
video or music file, or to a radio station, and the TV has to be able to play that as it is. Rimokon looks at the
link once from here, to tell what it is. If the TV refuses it, Rimokon says so. Some TVs may not take an
`https` link.

An LG, Samsung or other DLNA TV is first asked for its player, and its answer may not find its way back through
a subnet router. Rimokon says so then. `rimokon open <link>` opens the link in the TV's browser instead. A
Cast device needs no such question. It plays a YouTube link in its YouTube app. For the others that's
`rimokon youtube <link>`.

### Turn a TV on from away

A TV that's off is turned on by a wake packet, which only works on the TV's own network. A computer at
home that stays on can send it for you. `rimokon on` asks that computer over SSH:

1. On the computer at home, install Rimokon and set up the TV there, with the same name as here. Check
   that `rimokon -t den on` turns the TV on.
2. Here, give that computer an alias in `~/.ssh/config`. `ssh home-box rimokon version` must print a
   version, with no question about a password or a host key.
3. Put the alias under the TV in `config.toml` here:

```toml
[tv.den]
kind = "lg"
host = "192.168.1.20"
wake_relay = "home-box"
```

`rimokon -t den on` now runs the same command at home whenever this computer reaches the TV over a remote
route, and sends the packet itself at home. Schedules and Home Assistant don't ask that computer. Rimokon
never asks for a password there, and never sends a wake packet from here to a TV away from home.

Use an SSH key that can do nothing else. In `~/.ssh/authorized_keys` on the computer at home, put this
before the key:

```text
restrict,command="rimokon -t den on" ssh-ed25519 AAAA... laptop
```

A Mac may not find Homebrew's programs over SSH. Give the whole path there then, like
`/opt/homebrew/bin/rimokon`.

### Keep others out

A speaker, a Roku or a Cast device obeys whoever reaches it, with no pairing. So let only your own devices reach
them. In Tailscale the *Access controls* page decides that. A new tailnet lets every device in it reach every
other. With this rule in place of that one, only the owner's devices reach a TV and a speaker at home, and nothing
else there:

```json
{
  "grants": [
    { "src": ["autogroup:owner"], "dst": ["192.168.1.20", "192.168.1.30"], "ip": ["*"] }
  ]
}
```

Add a rule for whatever else you use Tailscale for, or that stops working.
[Tailscale's page on grants](https://tailscale.com/docs/features/access-control/grants) has the rest. Nothing at home
needs a rule to reach your laptop.

## Roku TVs and players

Run `rimokon setup` and choose the Roku, or use `rimokon setup <host>` if discovery misses it. There's no pairing code. If control is blocked, check **Settings → System → Advanced system settings → Control by mobile apps**. Use it only on a trusted network. ECP uses unencrypted requests. Rimokon checks the receiver's reported identity before each action, but those reports aren't authenticated.

- `rimokon remote` opens the terminal remote. Try `rimokon key home`, `rimokon key --hold 1s right` or `rimokon type 'The big race'` with a search box focused.
- `rimokon apps --all` lists installed channels. Use `rimokon app netflix` or `rimokon youtube VIDEO_ID`. The YouTube app must be installed. A YouTube link that goes to [several TVs](#one-video-on-several-tvs) opens there too.
- On a Roku TV, `rimokon tv input` lists inputs, `rimokon input 2` selects HDMI 2 and `rimokon off` puts the TV in standby. A streaming player stays on. To wake a TV, enable Fast TV Start where available.
- `rimokon vol up` and `rimokon vol down` send steps. Mute toggles, and unmute uses an up/down step. Roku doesn't report an absolute level. During [quiet hours](configuration.md#volume-limits) only turning down works. The terminal, bar and Mac remotes use the same TV selection. Select a different TV to cast files.

Tested with Rimokon's simulator only. A real TV and player still need checks for blocked control, wake from standby, app IDs, held keys and focused text.

## Amazon Fire TV

Rimokon controls Fire TV sticks, boxes and TV sets with **Fire OS**, over the TV's own ADB debugging. You need no `adb` program and no app on the TV. This was tested with Rimokon's simulator only, not with a real Fire TV yet. [These checks](testing-on-a-real-tv.md#an-amazon-fire-tv) say what to try on a real one.

### Which ones work

Fire OS is made of Android, and Rimokon needs that. The newest sticks run Vega OS instead. That isn't Android, so Rimokon can't control them:

| Model | Model number |
|---|---|
| Fire TV Stick 4K Select (2025) | AFTCA002 |
| Fire TV Stick HD (2026) | AFTCL001 |
| Fire TV Stick 4K, 3rd generation (2026) | AFTCR001 |

These are the ones with Vega OS in [Amazon's table of devices](https://developer.amazon.com/docs/device-specs/device-specifications-comparison-table.html) on 2 January 2027. To see what yours runs, open **Settings → My Fire TV → About** on it: the version of Fire OS begins with 5, 6, 7, 8 or 14, and that of Vega OS with 1 or 2. `rimokon setup` knows these three sticks and says it too.

### Set it up

Turn on the TV, run `rimokon setup` and choose the Fire TV. Setup finds it also while ADB debugging is still off. It says what to do on the TV and waits for you, up to 10 minutes:

1. Open **Settings → My Fire TV → Developer Options** and turn on **ADB Debugging**. On some models, My Fire TV is called Device.
2. If there's no Developer Options, open **About** beside it and press the select button 7 times on the TV's name, the first line. Then go back one screen.
3. The TV asks whether to allow this computer. Tick **Always allow from this computer** and choose **OK** within 2 minutes.

If the search misses the TV, run `rimokon setup <its address>`. The address is under **Settings → My Fire TV → About → Network**. Each computer that controls the TV is allowed there once.

### What you can do

- `rimokon remote` opens the terminal remote, and the remote window, the bar, the phone page and the Mac app work too. Their touchpad moves the focus, as [on an Android TV](#the-touchpad-on-an-android-tv). Keys can't be held.
- `rimokon app netflix` opens an app by its name, and `rimokon app com.example.app` by its package. `rimokon apps --all` lists the apps in the TV's launcher.
- `rimokon youtube VIDEO_ID` plays a video in the TV's YouTube app. A YouTube link that goes to [several TVs](#one-video-on-several-tvs) opens there too. `rimokon type 'the big race'` types into the field on screen: unaccented letters, digits and signs, as the TV takes no others this way.
- `rimokon tv playing` says what plays, in apps that tell the TV, and `rimokon tv seek 12:30` goes there, in the steps that the app's own fast-forward and rewind have. While the app that plays is the one on the screen, `tv.playing.actions` in `rimokon status --json` lists the playback commands that the app says it takes, as on an Android TV.
- `rimokon shot` saves a picture of the screen, and `rimokon peek` shows the screen in a window. Protected video (Netflix, say) is black in both.
- `rimokon off` puts the Fire TV to sleep, and `rimokon on` wakes it. With HDMI-CEC on in both, the TV that a stick is plugged into may go off and on with it. If only that TV is off, try `rimokon key home`.
- `rimokon vol up`, `rimokon vol down` and `rimokon mute` work on all of them. A stick hands the volume keys to the TV or soundbar it's plugged into, and doesn't know how loud that is. Only a TV set with Fire OS 6 or newer shows its level and goes to one (`rimokon vol 8`).

Casting files, switching inputs, messages on the screen and holding a key don't work on a Fire TV.

### When something is wrong

| Rimokon says | What to do |
|---|---|
| `ADB debugging is off on the Fire TV at …` | Turn on ADB Debugging again (the steps above). If another device has that address now, run `rimokon setup`. |
| `the Fire TV hasn't allowed this computer yet` | Run `rimokon pair` and choose OK on the TV. |
| `nobody allowed this computer on the Fire TV` | Nobody chose OK within 2 minutes, or somebody chose Cancel: the TV doesn't say which. Run `rimokon pair` again. |
| `the Fire TV refused this computer` | The TV ended the connection while it asked. Run `rimokon pair` again and choose OK. |
| `the Fire TV at … didn't answer` | The TV is off, isn't connected or has another address. Turn it on with its own remote and try again. |

If the TV asks each time, *Always allow from this computer* wasn't ticked: run `rimokon pair` once more. With Fire OS 8 and 14 the TV may also ask again after 7 days in which this computer didn't connect, as Android does.

### What to know about ADB debugging

ADB isn't encrypted: whoever can read the traffic in your network sees what you type on the TV. A computer that you allow can also install apps there and see the screen. Use it only in a network that you trust. Rimokon makes a key of its own for each Fire TV, in `~/.config/rimokon/keys/`, which only you can read. To end all access, turn off ADB Debugging on the TV.

## Using Rimokon

### Denon and Marantz AV receivers

This driver has been tested only with a simulator. An IP Control receiver listens on TCP port 23. On the same network, discovery checks a Denon or Marantz description and confirms the protocol. For a receiver without a description, give its address to `rimokon setup`. A HEOS device keeps its HEOS controls.

For a Denon/Marantz receiver with IP Control, including models without HEOS, enable Network/IP Control (Always On) in its settings. Run `rimokon setup <ip>` or set `kind = "denon-avr"` and `host` in the speaker table in [config.toml](configuration.md#speakers-and-library-servers). Rimokon uses TCP port 23 and requires no pairing or extra program. HEOS receivers can keep their existing `heos` kind.

```sh
rimokon -s avr vol
rimokon -s avr vol -35.5dB
rimokon -s avr vol up
rimokon -s avr mute
rimokon -s avr speaker power on
rimokon -s avr speaker input TV
rimokon -s avr sound-mode direct
```

Volume reads show the receiver's real dB level. Absolute writes require the `dB` suffix and half-decibel steps from -79.5dB to +18dB, or `min`. Above 0 dB, type the plus sign explicitly. For example, `vol 5dB` is refused because a missing minus sign could cause a sudden jump in volume. Check whether you mean `vol -5dB` or `vol +5dB`. Both `0dB` and `-0dB` set the reference level.

Choose a suitable level for your speakers. The receiver's own upper limit may be lower. Up and down move half a dB. A reported minimum is printed as `minimum`. A percentage can't set the receiver's level, so the Omarchy panel, the Linux and Mac apps and the phone remote show it in dB, with buttons that step it instead of a slider. JSON status includes `volume: null`, native `volume_db` (numeric dB or null), `volume_minimum`, `power`, `input` and `sound_mode`.

To opt in to linked wake and input selection, use a literal IP address for the receiver. For the TV, use a literal IP address or an explicit CEC adapter and logical address. Ordinary receiver commands also support a hostname, which Rimokon resolves once before selecting its connection. Use the TV's speaker fields and the receiver's own table.

```toml
[tv.living]
kind = "lg"
host = "<tv-ip>"
speaker = "avr"
speaker_power = true
speaker_input = "TV"

[speaker.avr]
kind = "denon-avr"
host = "<receiver-ip>"
```

After a successful TV on, Rimokon turns the receiver on if it was in standby and selects the configured input. TV off leaves the receiver's power unchanged. Use `rimokon -s avr speaker power off` to put it in standby explicitly. IP Control uses independent connections and asynchronous events, so Rimokon cannot establish that the same receiver and wake session remain in effect. Changing the TV's identity fields or linked speaker, including its receiver input, or replacing the receiver saved under that speaker name disables the previous wake opt-in. Rimokon clears older learned permissions too. Enable a new link explicitly in config.toml after the change. If a managed configuration would keep its old opt-in, Rimokon refuses the replacement until you update the managed settings. If input selection fails after a wake, Rimokon reports the error and leaves the receiver on.

Some receivers accept only one IP Control client at a time. Close other control apps if Rimokon cannot connect. Rimokon closes its connection after every operation.

### Sound modes

`rimokon sound-mode` lists the sound modes of the speaker linked to the TV, or of the one picked with `-s NAME`, and marks the one that's on with `*`. With a name it sets one.

```sh
rimokon sound-mode --list
rimokon sound-mode night_sound
rimokon -s avr sound-mode movie
rimokon sound-mode --json
```

| Speaker | Its modes |
|---|---|
| Sonos home theatre players | `normal`, `night_sound`, `speech_enhancement` and `night_sound_and_speech`. Night sound and speech enhancement are two switches: a mode sets both. Other Sonos players have neither, and Rimokon says so |
| Yamaha MusicCast | The sound programs the zone lists itself, such as `straight` or `2ch_stereo` |
| Denon and Marantz with IP Control (`denon-avr`) | The ones in Denon's protocol document, such as `movie`, `direct` or `stereo`. A receiver can't list its own, and yours may not have them all |

With `--list --json` each entry in `modes` has an `id` in the speaker's own spelling and a display `name`. `current` holds the ID. If two different IDs give the same short name, Rimokon refuses to set either.

On the command line enter the short name with underscores, such as `sci_fi` for `sci-fi`. For `movie`, `music`, `game`, `auto`, `standard`, `dolby_digital` and `dts_surround` a receiver picks one of its own modes by what's playing, and Rimokon prints which. After setting a mode, Rimokon asks the speaker for it again, and says so if it isn't the one you asked for. An unknown name changes nothing.

The same line works in a scene, and in an [activity](#activities) with a linked Sonos, MusicCast or Denon/Marantz IP Control receiver: stopping the activity puts the old mode back if it's still the one the activity set. Rimokon asks for the mode only when you run this command, or an activity that has it. The `sound_mode` in `rimokon status --json` is only for `denon-avr` receivers, in the receiver's own words.

Rimokon checks that it can select the old mode again before changing it. A receiver may report a mode it picks for the film, such as `DTS NEO:6 C`, that it does not take by name. In that case choose a mode it lists first. MusicCast needs a device ID. IP Control needs a local neighbour entry for the receiver. If Rimokon cannot recognise the same device it leaves the mode alone.

When a receiver picks its own mode for `movie`, Rimokon checks the mode the receiver actually chose. A sound mode does not give an activity control of the receiver's volume or mute.

The published HEOS protocol has no sound modes. Asking a TV for its own sound mode (`tv sound-mode`) or picture mode (`rimokon picture-mode --list`) has not been tried yet. Rimokon says so and exits with 2. The speaker checks used simulators.

### Sound and picture modes by device

The speaker tests here used simulators. A TV's own modes are separate from the modes of its linked speaker.

| Output | List sound modes | Read the current one | Set one |
|---|---|---|---|
| Sonos home theatre | Rimokon combines two switches [1] | Yes, from both switches [1] | Yes, on a player with both switches [1] |
| Yamaha MusicCast | Yes, for that zone [2] | Yes [2] | Yes, from that zone's list [2] |
| Denon or Marantz receiver, IP Control | A list from the manual, which may include modes absent from this receiver [3] | Yes [3] | Yes, subject to the model and source [3] |
| HEOS speaker (Denon or Marantz) | No request in [4] | No request in [4] | No request in [4] |

No TV's own sound or picture modes have been tried yet, of any kind.

1. Sonos players describe `GetEQ` and `SetEQ` in `RenderingControl1.xml`. The [community list of EQ types](https://sonos.svrooij.io/services/rendering-control.html) covers `NightMode`, `DialogLevel` and `SpeechEnhanceEnabled`. Rimokon combines night sound and speech enhancement into four choices.
2. Yamaha, *Extended Control API Specification (Basic)*, Rev. 1.10. See `getFeatures` (4.2), `getStatus` (5.1) and `setSoundProgram` (5.8).
3. Denon, *AVR control protocol*, version 06 (2015), pages 9 to 13 for `MS` and `MS?`. `STANDARD` is in version 03 (2013), page 13. This is the receiver's IP Control socket, separate from HEOS.
4. *HEOS CLI Protocol Specification* 1.10 lists no sound mode commands.

[How to check a speaker and put its old mode back](testing-on-a-real-tv.md#a-yamaha-musiccast-or-denonmarantz-ip-control-receiver).

### Speakers that play together

Sonos speakers can play the same together, and so can HEOS ones. `rimokon speaker group` lists your other speakers of that kind, and marks the ones that play along with `*`. `join` has a speaker play what another one plays, and `leave` has it play on its own again:

```sh
rimokon -s den speaker group
rimokon -s kitchen speaker join den
rimokon -s kitchen speaker leave
rimokon -s den speaker group --json
```

After the second line the kitchen plays what the den plays, along with every speaker that did so already. What the kitchen played before stops, and each speaker keeps its own volume. The command ends once the speakers say that it's so, which can take a few seconds.

If you take out the speaker that leads the group, the one the others joined, Sonos speakers play on without it. A HEOS group ends then, as its protocol has no way to hand it to another speaker.

The list also names speakers in the group that you haven't set up here. A speaker that's off or in another system can't join, and neither can half of a stereo pair: group its other half. In JSON, each of your speakers has `with`, whether it plays along, and `can_join`; `others` has the names of the rest.

To play a song, an album or a link on several Sonos speakers, you don't have to group them yourself: [`rimokon cast --speakers`](#one-song-on-several-speakers) does that, and puts the old groups back afterwards.

The Omarchy panel and the Linux and Mac apps have a **Group** button once you pick the speaker itself, if another one could play along with it. So does the phone remote in a home without a TV. It lists the others: press one to have it join or leave. The last button there, such as *Take den out of the group*, has the speaker you picked play on its own.

Rimokon can't group Yamaha MusicCast speakers, or receivers on IP Control: the protocol documents it follows for them have no groups. Tested only with simulated speakers.

### Several TVs and speakers

Set up as many TVs and speakers as you have; `rimokon setup` offers to do all the TVs it finds at once. A speaker is set up the same way, even with the TV off (`rimokon setup <speaker ip>` works too): it's saved, and the current TV is offered the link. Commands go to one TV, the current one, and its linked speaker:

| Command | What it does |
|---|---|
| `rimokon tvs` | Lists what's set up; `*` marks the current TV |
| `rimokon bedroom on` | Sends one command to another TV (a unique start of its name is enough) |
| `rimokon -t bedroom vol 20` | The same with `-t` (or `RIMOKON_TV=bedroom rimokon vol 20`) |
| `rimokon -t bedroom cast a.mkv` | Casts to that TV; what was playing on the other TV stops |
| `rimokon use bedroom` | Makes it the current TV |
| `rimokon link kitchen` | Sends the current TV's volume and mute to the kitchen speaker (`rimokon link none` undoes it) |
| `rimokon -s kitchen vol 20` | Sends one command to another speaker |
| `rimokon forget bedroom` | Removes a TV, its pairing key and its sleep timer |

A speaker on its own is a complete setup. Use `rimokon -s kitchen vol 20`, `rimokon -s kitchen mute` and `rimokon -s kitchen unmute` without a TV. In a speaker-only home, `rimokon status --json` reports `setup.configured: true`, all configured speakers in `speakers`, and the first configured speaker in `speaker` unless `-s` picks another. Ordinary `rimokon vol`, `rimokon mute` and `rimokon unmute` follow that same first speaker. An explicit `RIMOKON_LG_HOST` still selects the TV. The `speaker.can_play_pause` flag reports whether native transport commands are available, `speaker.kind_name` is what to call its kind, such as `Sonos` or `Denon/Marantz`, `speaker.can_level` says whether it takes a level from 0 to 100, and `speaker.can_group` whether another speaker is set up that it could [play along with](#speakers-that-play-together). The Mac app, the Omarchy panel and the Linux remote can each select any configured speaker independently of the TV. With no saved TV and no reachable explicit TV host, they start on the first speaker and hide the TV's controls.

`rimokon status --all` shows every configured TV and speaker in one table. Linked speakers appear once, alongside stand-alone speakers. Omit the TV name, `-t` and `--speaker` when using `--all`. Rimokon uses the configured addresses regardless of the current selection or command-specific host overrides.

Each device has three seconds to answer. Rimokon asks them in parallel without searching for new devices, waking a TV or opening an app. HDMI-CEC reads share the adapter lock and use the same deadline for cleanup. A busy adapter can leave a device unanswered.

A dash (`-`) means the device didn't report that field. `no answer` means Rimokon couldn't read the device. Only a device that reports being off is shown as off. Last seen is `now`, a local time today, `yesterday` with the time, or the date for an older response.

On LG, Rimokon reads volume, mute and playback from the DLNA renderer. In parallel, it asks webOS for power and the foreground app only if the TV accepted its saved key within the last 7 days. If the TV has since forgotten the key, a prompt may flash. Rimokon disconnects at the first refusal without pairing. A DLNA renderer or Google Cast receiver answering can't by itself tell you whether the panel is on.

Add `--json` for an object with `tvs` and `speakers` arrays. Rows have `id`, `kind`, `reachable`, `power`, `on`, `app`, `playback`, `volume`, `muted` and `last_seen`. A TV with a linked speaker also has `speaker`. JSON preserves raw power, app and playback values. Unknown values are JSON `null`. `reachable` means a usable read response, not that a screen is on. `last_seen` is an RFC 3339 timestamp in UTC of the most recent observed response for that configured record, or null if none has been seen. The cache stores only timestamps indexed by the configuration fingerprint in private state. A device that stops answering leaves its current values unknown even if Rimokon has a previous timestamp. An empty inventory or unanswered device is a successful inventory response. Invalid configuration or command arguments still fail. Ordinary `rimokon status --json` keeps its selected-device schema.

For scripts that have saved a full device name, use `-t =living_room` or `-s =kitchen` to require that exact name. To save the default TV, `rimokon use =living_room` also requires the full name. If it is removed, Rimokon refuses the command instead of matching a different name by prefix.

`rimokon use`, `rimokon forget` and `-t` take a TV's name or a unique start of it. A name that isn't set up, or the start of several, is refused: Rimokon lists the TVs there are (or the ones that match), exits 2 and changes nothing. `rimokon use` and `rimokon forget` work even when the current TV in your config is gone, so they can put that right.

Linking doesn't move the TV's sound: the speaker must already play it (an HDMI ARC soundbar or receiver, or a TV that streams to it); `rimokon link` only sends `rimokon vol` / `mute` / `unmute` there. When no speaker is linked or picked, `rimokon vol` / `mute` / `unmute` control the TV's own speakers. A Sonos, a Denon or Marantz (HEOS) or a Yamaha (MusicCast) needs nothing extra: Rimokon speaks to each itself. `rimokon speakers` lists them with their kind, and `rimokon sonos ...` provides native volume, relative volume, mute, playback, state, play, pause, stop and track commands. The last five act through the coordinator when the selected Sonos room is grouped. Other Sonos commands pass through to the optional `soco-cli` executable.

On the Omarchy bar, the name at the top of the panel opens a list once there's more than one TV: picking one there changes what the panel controls, and **Make … the default** does what `rimokon use` does ([more](omarchy-and-mac.md#on-the-omarchy-bar)). Scenes can name TVs too: a line in a scene is any `rimokon` command, so `-t bedroom tv off` works there.

### Move playback to another TV

Go on watching in another room. Turn the other TV on first, and leave it
idle. Use the two exact names from `rimokon tvs`, including the equals signs.

```sh
rimokon -t =living move =bedroom
```

The first TV goes on until the second one plays, so you may hear both for a
moment. If the second one fails, the first is left alone. A film in the TV's
Plex app is different: it's paused first, and goes on there if the second TV
doesn't take it. Your default TV stays the same. Add `--off` to turn the first
TV off once the second plays:

```sh
rimokon -t =living move =bedroom --off
```

The Omarchy bar's panel, the Remote on Linux, the Mac app and the phone page
have it as **Move to…**, once two TVs are set up. (There the first TV
stays on.) The phone page has it only while something can move.

What moves depends on what's on the first TV:

- **What Rimokon casts from this computer:** a video or a song, from a file, a library or a web link, with the rest of its queue. Rimokon checks the video and the time on both TVs, tries one seek if needed, and reports the difference in seconds. The first TV has to confirm that it stopped before the queue and the controls move. A broadcast, a presentation, a paused cast, a live stream or this computer's own sound can't move.
- **A video in the TV's YouTube app:** it opens in the other TV's YouTube app at the same time, and the first one is paused. This works from an LG TV and from a Google Cast device. If an ad is playing on the first TV, wait until it ends. If the second TV shows an ad, Rimokon waits up to 90 seconds in all for the video to play there. During that wait you can press Ctrl-C to leave both TVs as they are. A Samsung, Android TV, Fire TV or Roku can't say which video its YouTube app plays: the video opens there, but the first TV isn't paused, and Rimokon tells you. From an Android, Fire or Roku TV only YouTube itself opens on the other one, and you find the video in its history.
- **A film or an episode in the TV's Plex app:** the first TV pauses it, and it goes on at that second in the other TV's Plex app. You can move it back the same way later. Tell Rimokon once which Plex app is on which TV: [the Plex app on a TV](#the-plex-app-on-a-tv) says how. If the film doesn't start there, the first TV goes on, and Rimokon says how to cast the film to the other TV instead. If the other TV stops answering after it was told to play, the first one stays paused, and Rimokon says how to go on there. If Rimokon can't tell the other TV's app to play, it casts the film there from your Plex server at the same second, and says so. If it can't tell what plays, it only opens Plex on the other TV.
- **Another app, such as Netflix:** Rimokon opens the same app on the other TV and pauses the first one. Only the app knows where you were, so pick the show from its own list of what to continue watching. This works from an LG, Android, Fire or Roku TV, if the other TV has the app. A Samsung TV opens the app but can't confirm it, so the first TV isn't paused.
- **An HDMI input or live TV** can't move: only what's connected to a TV can show there. Rimokon says so and changes nothing.

If another phone changes what's on the first TV meanwhile, Rimokon leaves
it alone. If a cast's first TV doesn't answer the stop, check both TVs: `rimokon
cast stop` ends both casts while the same service is running. After an
interruption, use the remotes to check playback before resuming. Rimokon
never turns a TV on for a move.

`rimokon cast move 1 3` still changes the order of the queue.

After a Rimokon upgrade, `rimokon cast add another.mkv` waits for the previous queued video to resume on its TV before adding the next one. If resuming fails, the add is refused. Use `rimokon cast status` to see what is playing. If an add goes unanswered, check the queue with `rimokon cast status` before retrying. An older service with a broadcast still playing keeps playing when you try to add. Use `rimokon cast stop` or explicitly start another video with `rimokon cast play movie.mkv` to replace it.

An LG TV in standby can still take a video, and would play it with its screen off. So Rimokon asks the TV first, and turns it on before it sends anything. If the TV stays off, nothing is sent and `rimokon cast` says so.

On an LG TV that has just woken, casting retries renderer discovery within a minute even when the TV already answers normal controls. If the TV says it's on, casting doesn't wake it again: it shows "Waiting for the TV's player…" and sends the video as soon as the player answers. If the new player doesn't take the video, Rimokon sends it once more after 3 seconds. For a minute after a Rimokon wake request, an audio write rejected with error 19 is retried for up to 15 seconds. Other refusals are reported immediately. A converted stream keeps showing its estimated playback position while the TV reports a frozen clock and continues fetching the stream. When its own clock moves again, Rimokon follows that clock. Use `rimokon seek 0:30` to jump to thirty seconds; seeking, pausing or advancing an empty queue reports that nothing is playing.

- **A jump the TV refuses:** the command says `the TV didn't take the jump` and ends with exit code 1. With several TVs it names them. The video goes on where it was. A jump made while the video is starting waits until it plays, and the command has ended by then. If the TV refuses it, the video plays from its start, and `rimokon cast status` says `The TV didn't take the jump to 3:20` until your next command. So do the Cast window and the remote window on Linux, both windows on the Mac, and the phone page. It's the same for the place a video was to resume from, which stays saved until the video has come past it.
- **A jump while the video is paused:** an LG TV takes none then, and other TVs may not either. Rimokon keeps the place, and the TV goes there once the video plays again, however you resume it. The command says so and ends with exit code 0. Until then the TV keeps its picture. `rimokon cast status` shows the new place, and says that the video goes on from there. So do the Cast window and the remote window on Linux, both windows on the Mac, the phone page and the Omarchy panel. Another jump replaces it: `+10` and `-10` count from the new place. A stop or another video forgets it. If the TV refuses the jump once it plays, too, the video goes on from where it was paused, and `rimokon cast status` says so as above. With several TVs, those that do take it go there at once. The command names the ones that go there later, and `rimokon cast status`, the Cast window and the phone page say it of each.
- **A jump on an LG TV** can land some seconds before the time you asked for, because the TV can only start at certain pictures of the video (keyframes). `rimokon cast status` then shows where the TV really is. If a jump forward, such as `rimokon cast seek +10`, lands before where you were, Rimokon tries once more. With several TVs it doesn't, so that they stay together.
- **A pause that comes too late:** if the video is already over when you pause it, in its last second say, the queue stops at the next video, paused, until you resume it. It waits for as long as that takes, also after `rimokon cast quit` or a restart of the computer: `rimokon cast resume` starts it on the TV it was on, `rimokon cast add` only adds to the queue, and `rimokon cast stop` ends the wait. If that TV isn't in the settings any more, `resume` says so and uses the default one. While it waits there's nothing to jump in, so the cast windows offer no jump then, and `rimokon cast status --json` says `"waiting": true`. That goes for a pause made with Rimokon. After one from the TV's own remote the queue goes on, because Rimokon can't tell that from a TV that says it's paused at the end of each video.
- **A TV that's turned off between two videos:** the queue doesn't turn it on again. It stops at the next video, and `rimokon cast status` says `The TV was turned off`, or `Lost the TV` if the TV doesn't answer any more. `rimokon cast resume` turns the TV on and starts that video. Over Google Cast this needs a device that says whether its TV is on: with one that doesn't, or that always says it's off, the next video can turn the TV on again.
- **Somebody else's video:** if another phone or computer starts a video on the TV while the queue's next one is being prepared, theirs plays on. The queue stops there, and `rimokon cast status` says `Something else was started on the TV`. A video you ask for (`rimokon cast FILE`, `next`) still replaces what's on. Over DLNA, Rimokon can only see what was sent to the TV's player, not what plays in one of the TV's own apps.
- **For scripts:** `rimokon status --json` says what this computer casts, as `cast`: `title`, for a song `artist` too, which `tv` has it (`null` for one on speakers, which are in `speakers`), `state` (`preparing`, `starting`, `playing` or `paused`), `position` and `duration` in seconds, and its place in the queue (`index`, from 0, of `count`). With `"stop_only": true` it can't be paused, as [this computer's sound over Bluetooth](#this-computers-sound-over-bluetooth) can't. It's `null` when nothing is cast, and asking starts nothing. `rimokon cast status --json` has the whole queue. While a jump waits until a paused TV plays again, both say `"jump_waits": true`, and `position` is where the video goes on from then. With several TVs, each one's row in `group` says it for that TV.

### When a TV changes address

**LG:** if the saved address stops answering, or another device has taken it, Rimokon sends one search for LG TVs to the local network and looks up the name `LGwebOSTV.local`, for at most 2 seconds. Of the TVs that answer it uses only the one with the saved MAC address. So it takes the right one in a home with several LG TVs, where only one has that name. It checks the MAC address again before it sends the pairing key. A command that reaches the TV saves its new address. With discovery disabled, Rimokon doesn't look for the TV. It can't look for a TV that's saved without a MAC address either. The first command that reaches the TV saves that address.

If a different device answers and Rimokon can't find a match, check the address on your TV and run `rimokon setup <ip>`. Enter its saved name and approve replacing it only if you recognise the LG. If pairing fails, Rimokon restores the previous settings and key. Tailscale and other routed networks can hide the neighbour's MAC address. In that case you can still use the configured address. Rimokon won't replace a known address based on an unknown MAC. An explicit `RIMOKON_LG_HOST` still selects the address you give it.

**Samsung:** the MAC address is checked before anything is sent to the TV. If nothing answers at the saved address or another TV does, Rimokon sends one search for Samsung TVs to the local network, for at most 2 seconds. It uses the TV only when this computer's own neighbour table has a MAC address there that's known for your TV, whatever the TV says of itself, and saves its new address under that TV's name. Another TV that says which it is never gets the pairing token or a command: Rimokon says that another device answers there. If the other TV has replaced yours, run `rimokon setup <ip>`, enter the saved name and approve replacing it.

The pairing token lets whoever has it control the TV. So Rimokon sends it only where the neighbour table has the MAC address saved for the TV, or one at which the TV took this token before. A TV has another MAC address on a cable than on Wi-Fi, and behind a Wi-Fi extender it often has the extender's. At one that isn't known for the TV, Rimokon sends no token and says so, while volume and status go on. Run `rimokon setup` in a terminal and say that it's your TV. It stays paired, and setup doesn't ask about that MAC address again.

- **A TV on a cable that was paired with Rimokon 0.13 or earlier needs this once**, as setup saved its Wi-Fi's MAC address and nothing else.
- `rimokon status` only says that another TV is there. It never searches.
- With discovery disabled, or an address given by `RIMOKON_SAMSUNG_HOST`, Rimokon doesn't search.
- A firewall on this computer can block the answer from the new address. Then run `rimokon setup`, which asks each address.
- A TV that changes between Wi-Fi and a cable often gets another address too. Setup still recognises it, by the Wi-Fi's MAC address it gives, and asks whether it's yours. From then on Rimokon follows it from the one to the other.
- Two limits: this computer can't tell your TV from a device that took its MAC address too, or from one behind the same Wi-Fi extender, unless that says it's another TV. Such a device gets the token.
- When a MAC address isn't known (none saved, or the TV is behind a router), the saved address is used as it is. A TV saved without one is known by the MAC address at which it first takes the token.
- The packet that wakes the TV goes to each of these MAC addresses, as a TV on a cable doesn't wake by its Wi-Fi's.
- Rimokon keeps these MAC addresses beside the token, in a file that only you can read. They aren't logged.

**Android TV:** the TV is known by the key of its certificate. Rimokon saves that key's fingerprint when it pairs with the TV, or at the first command that reaches the TV at its saved address. If nothing takes the connection there, or a TV with another MAC address does, Rimokon sends one search for Android TVs to the local network, for at most 2 seconds. It uses and saves a new address only when the TV there proves that it has the same key. Another TV gets neither this computer's certificate nor a command. One limit: at the saved address, a TV with another key is still used when the MAC address in its certificate is the saved one, or when there's none to compare, as an update may have given your TV a new key.

- `rimokon status` never searches, no command does with discovery disabled, and an address in `RIMOKON_ANDROIDTV_HOST` is never left for another.
- A TV paired before this can only be followed once a command has reached it at its old address. If its address has changed already, run `rimokon setup`.
- A firewall on this computer can block the answer from the new address. Then run `rimokon setup`.
- A factory reset may give the TV a new key. At its saved address it says that it doesn't know this computer any more: pair it again. If its address changes too, run `rimokon setup`.

**Chromecast, other DLNA TVs, Sonos, HEOS and MusicCast:** these have no pairing, so nothing proves which one answers. Rimokon goes by two things together: the ID the device gives (its Cast ID, the ID of a DLNA TV's player, its Sonos player ID, HEOS player ID or MusicCast device ID) and its MAC address, which this computer's own neighbour table has. Setup saves both, and so does the first command that finds the device at its saved address. If nothing answers there, or another device does, Rimokon sends one search to the local network. It uses and saves a new address only when both match. Another device is only asked for its ID: it gets no command. Volume limits, schedules and casting go with the device.

- `rimokon status` never searches. It leaves out a device that has taken its place.
- `rimokon setup` also finds a device whose MAC address isn't the one saved, as after a change from Wi-Fi to a cable. It asks whether that's your device, and without a terminal it changes nothing. It says every change, with the new address and the old one.
- Nothing moves while the device at the saved address still gives the ID, or when two devices give it: any device can claim an ID. Setup says so. It sets such a device up as a new one only if you say yes, and never without a terminal.
- If another speaker has taken the address of a saved one, setup asks whether it's that speaker from now on.
- An address you give yourself, with `-s 192.168.1.41` or `RIMOKON_CAST_HOST`, is never left for another.
- Rimokon asks a DLNA TV for its ID at each command, because its player has no port that stays the same. So the TV can be followed only while its player answers, and not at all when the player gives a new ID each time it starts.
- A device whose address changed before Rimokon had saved its ID can't be followed. Run `rimokon setup`.
- When a MAC address isn't known (the device is behind a router, say), the saved address is used as it is. `rimokon setup` then goes by the ID alone, and says the change.
- Rimokon keeps the ID and the MAC address in `~/.local/state/rimokon/known/`, one file for each device, which only you can read. They aren't logged. `rimokon forget` removes the file of a TV.

**Roku:** the Roku says its MAC address, which Rimokon saves in the config. If nothing answers at the saved address, or another Roku does, Rimokon sends one search for Rokus to the local network. It uses and saves a new address only when the Roku there gives the saved MAC address and this computer's own neighbour table has the same one. Another Roku at the saved address gets no command. `rimokon status` never searches, and an address in `RIMOKON_ROKU_HOST` is never left for another. A Roku on a cable that was saved with its Wi-Fi's MAC address isn't followed: run `rimokon setup`, which asks whether it's yours. It isn't followed either when it has no MAC address in the config, or is behind a router.

**Fire TV:** this works as with a Roku, by the MAC address that the TV says once it has allowed this computer. Setup saves it in the config. An address in `RIMOKON_FIRETV_HOST` is never left for another.

**Denon and Marantz receivers with IP Control:** these give no ID at all, so Rimokon goes by the MAC address in this computer's own neighbour table alone. Setup saves it, and so does the first command that finds the receiver at its saved address. If nothing answers there, or a device with another MAC address does, Rimokon sends one search and uses only the receiver that has the saved MAC address. No other receiver gets a command, and none elsewhere is even connected to. This also holds when a TV turns its linked receiver on.

- `rimokon status` never searches, and makes no extra connection to the receiver.
- A receiver that went from Wi-Fi to a cable, or back, has another MAC address. At its saved address Rimokon then says that another device answers: run `rimokon setup`, which asks whether it's that speaker from now on. At a new address it's set up as a new speaker, as nothing tells that it's the old one.
- A receiver that doesn't answer searches can't be found at a new address. Run `rimokon setup <ip>`, or change `host` in the config.
- When the MAC address isn't known (the receiver is behind a router, say), the saved address is used as it is.

**With a config that Rimokon can't change**, as when home-manager writes it, the new address goes into a file of Rimokon's own, `~/.local/state/rimokon/learned`, together with the old one that it stands for. Only the first command searches. Every later one goes straight to the new address, and so do status, schedules, casting, the remotes and the phone page. `rimokon tvs` and `rimokon speakers` show that address. `rimokon doctor` names it, and `rimokon setup` ends with the lines to put into your config.

- Your config comes first. What Rimokon remembers stops counting once you change the address there, rename the device or take it out.
- Another device at the new address gets no more than one at a saved address does. When the device moves again, or goes back to the address in your config, the next command finds it there.

### When a TV can't be controlled

The bar, the Linux app, the Mac app and the phone's page each say why, in words of their own. A script finds the reason in `rimokon status --json`, as `tv.reason`. It's left out for a TV that can be controlled. The TV is asked nothing more for it.

| `tv.reason` | What it means | What to do |
| --- | --- | --- |
| `off` | The TV says itself that it's off | `rimokon on` |
| `unreachable` | Nothing answers at the TV's address. Many TVs don't answer when they're off, so Rimokon can't tell whether it's off or not on the network | `rimokon on`. If the TV is on already, check its network, or run `rimokon doctor` |
| `searching` | The TV is saved without an address, and nothing on the network said that it's this TV | Turn the TV on, or run `rimokon setup <tv-ip>` |
| `another_device` | Another device has the TV's address. It gets no command | Turn your TV on and run `rimokon setup` ([how Rimokon follows a TV](#when-a-tv-changes-address)) |
| `not_paired` | This computer isn't paired with the TV | `rimokon pair`, and say yes on the TV. An Android TV shows a code to type |
| `pairing_refused` | It was paired, and the TV doesn't accept it any more | `rimokon pair`, and say yes on the TV. An Android TV shows a code to type |
| `other` | Something else, such as an HDMI-CEC adapter that another program uses | `rimokon status` says what it is |

With `not_paired` and `pairing_refused` there's also `"paired": false`.

### Finding a DLNA player

The first time you cast to a TV, or control one that is set up as a DLNA TV, Rimokon asks that address for its media player. When the TV supplies a usable description and a stable device ID, Rimokon saves the description location and a fingerprint of the ID in a private file under `$XDG_STATE_HOME/rimokon/renderers/` (normally `~/.local/state/rimokon/renderers/`).

On the next cast, Rimokon gives that location one second to reply while starting the usual directed search. It reads the description again and checks the identity and playback service. If the TV restarted on a different port, the search can win immediately. If search replies are blocked, the direct check alone can find the player. The first successful lookup still needs a search reply.

If the device ID changes after a reset or a replacement, Rimokon ignores the saved location. A fresh search at the configured address can identify the player and update the saved entry.

Finding the player and fetching the video are separate steps. Your firewall still has to let the TV reach the casting port on this computer. Run `rimokon doctor` to check the route and firewall. With `RIMOKON_CAST_HOST` set, `rimokon firewall` lets that address in for casting, whichever TV is picked; the wireless screen's ports stay the picked TV's.

### HDR when casting

A TV that can play an HDR video as it is gets it as it is, also when Rimokon repackages it or converts only its sound. `rimokon cast --plan movie.mkv` says, without asking the TV, whether the picture has to be encoded again.

When it has to be:

- **It stays HDR** when a TV gets it over DLNA and your graphics card encodes HEVC (up to 4K).
- **It's mapped to SDR**, at 1080p at most, on a Cast device, on a computer without such a graphics card, and with `--transcode`. Its brightness and colours are fitted to an ordinary picture, so it doesn't look grey.

If a video plays but looks dim or grey, your TV may not show HDR: try `rimokon cast --transcode movie.mkv`. The file stays as it is.

Mapping needs an [FFmpeg](install.md) with `zscale`, `tonemap`, `setparams`, `format` and `sidedata`. Without them the video still plays, with dull colours, and `rimokon logs` says why. The processor does this work, even with a hardware encoder, so a slow computer may not keep up.

Rimokon goes by what the video says of itself: PQ (HDR10, HDR10+) or HLG. A Dolby Vision link that names neither is left alone.

### Subtitle timing and recent plays

For a video with subtitles on one TV, `rimokon cast sub-offset +0.5`
delays the captions by half a second. Use `-0.5` to advance them, or
`reset` to undo all adjustments for this queue item. The Cast window on
Linux has the same controls. `rimokon cast status` shows the requested
offset and whether it is pending. The JSON fields are `subtitle_offset_ms`
and `subtitle_offset_pending`.

Changing the offset leaves the video playing and the original file intact.
To apply the new timing now, run `rimokon cast stop` followed by
`rimokon cast resume`. In the Linux Cast window, press **Stop**, then
**Play**. The video goes on where you stopped it, but for
[its beginning and its end](#where-each-video-was-stopped).

If you prefer to keep watching, the offset takes effect on the next load.
A seek in a converted stream reloads the captions. A direct seek does not.
Use `rimokon cast restart` to play from the beginning. Each new queue item
starts with its own timing, initially zero.

`rimokon cast recent` lists confirmed plays by time, TV or speaker, and title. Add
`--json` for the same list with opaque IDs. Recording is **off by default**.
On this computer, `rimokon cast recent enable` keeps up to 128 plays for
30 days. Each TV in a broadcast, and each speaker of a cast, gets an entry when playback is confirmed.
The private file in `$XDG_STATE_HOME/cast/recent/` (normally
`~/.local/state/cast/recent/`) can contain original paths and links,
including private parameters. The list omits those references. Entries
expire on access.

- `rimokon cast recent remove ID` removes one entry.
- `rimokon cast recent clear` clears the list without changing recording.
- `rimokon cast recent disable` stops recording and keeps the list.
  Add `--purge` to erase it too.

These commands leave saved resume positions alone. Those are in [`rimokon cast history`](#where-each-video-was-stopped), which is always kept and has one line a video: where you stopped it.

### Where each video was stopped

Rimokon remembers where you stopped each video that you cast from this computer, also after it left the queue, and goes on from there the next time. It starts over if you stopped in its first 30 seconds, or in its last 5% (a minute at most), when it counts as watched.

- `rimokon cast --from-start movie.mkv` plays it from the start this once, whatever is remembered, also a place that Jellyfin or Plex keeps or the time in a YouTube link. It works with `rimokon cast add`, `--folder` and `--to` too. In the Cast window, choose **Play from start** (`0` on Linux) next to a video that would go on.
- `rimokon cast --at 1:02:03 movie.mkv` starts it there this once (`--at 90` is 90 seconds in). With several videos, only the first starts there. It works with `rimokon cast add` and `--to` too.
- `rimokon cast history` lists the last 1,000 videos, the latest first: when, how far, and what. Music is in it too, as `played` where a video is `watched`. It shows a file by its name without its folder, and never a link's address.
- It isn't [`rimokon cast recent`](#subtitle-timing-and-recent-plays), which is off until you turn it on, and lists every play with its time and its TV or speaker for 30 days.
- `rimokon cast history --clear` forgets them all. A video that's playing is saved again, so stop it first if the list is to stay empty. Your Jellyfin or Plex server keeps its own places.

If another file has taken a video's path, the new one plays from its start, and `rimokon cast status` says so.

The places are in `$XDG_STATE_HOME/cast/positions.json` (normally `~/.local/state/cast/positions.json`), which only you can read. The file has the full paths and links, since that's how a video is found again. None of it goes in the log or anywhere else.

### Cast local music

```sh
rimokon cast song.mp3
rimokon cast ~/Music/album
rimokon cast --folder ~/Music/album/track2.m4a
rimokon cast pause
rimokon cast seek 0:30
rimokon cast next
```

Local music has the same queue, controls and [remembered place](#where-each-video-was-stopped) as video, also on [several TVs](#one-video-on-several-tvs). A folder gives its video and music files, track 2 before track 10, without hidden files or subfolders. MP3, and AAC in M4A, go to the TV as they are, with the cover that's in them. So do FLAC, WAV, Ogg Vorbis, raw AAC and WMA to a DLNA TV that says it plays them. Other audio, such as Opus and AIFF, is converted to stereo MP3 with ffmpeg on the way, and `--transcode` does that to any file. An LG gets WAV instead of MP3, as it doesn't play an MP3 that's still being made.

The TV is told each song's title, artist and album, from the file's own tags, and where to fetch its cover: the picture in the file, or else one beside it that's called `cover`, `folder` or `front` (`.jpg`, `.jpeg` or `.png`). That's so for converted files too. A file without a title goes by its name, and so does one whose title isn't readable, as in some older Arabic or Russian files. What the TV shows of all this, and whether it goes on to the next track with its screen off, is up to the TV. `rimokon cast status`, the Cast windows, `rimokon web` and your media keys' player show the title and the artist as well. Songs that wait in the queue go by their files' names until they're played. Subtitles are for video only.

### Cast only the sound

```sh
rimokon cast --audio https://www.youtube.com/watch?v=dQw4w9WgXcQ
rimokon cast --audio https://radio.example/stream.mp3
rimokon cast --audio concert.mkv
rimokon cast --audio desktop
```

`--audio` plays the sound of a video link, a radio station, a video file or a library's video, without its picture. It works with `rimokon cast add`, `--to`, `--all` and `--stdin` too. [Web links](#casting-web-links) need yt-dlp, as always. On a Cast device, a YouTube link then plays through this computer, as its YouTube app would show the picture. All of it goes out as a stereo MP3 stream (WAV for an LG), except music files that the TV plays as they are.

To hear it on Sonos speakers instead of a TV, see [One song on several speakers](#one-song-on-several-speakers).

`desktop` is what your computer is playing, live. (For a file of that name, write `./desktop`.) The computer's own output goes on playing the sound as well, so turn your speakers down if you hear it twice. Everything the computer plays is sent, notifications too, until you run `rimokon cast stop`.

- **On Linux** it needs PipeWire or PulseAudio, and an ffmpeg with PulseAudio input, which Linux distributions' own packages usually have. The ffmpeg in Rimokon's Nix package hasn't: install `ffmpeg` in your profile too, and Rimokon finds it.
- **On a Mac** it needs macOS 14.2 or later and [the Rimokon app](omarchy-and-mac.md#on-a-mac-the-menu-bar-app) in Applications. A small app inside it, Rimokon Sound, hears the Mac. The first time, macOS asks whether Rimokon Sound may record the sound of your Mac. Choose **Allow**. If you don't, macOS gives it only silence, and `rimokon cast status` tells you where to change that: **System Settings**, **Privacy & Security**, **Screen & System Audio Recording**. After an update of the app, macOS may ask again. This is new, and nobody has listened to it on a real Mac yet.

The TV plays it **some seconds behind** your computer, as it fills its buffer first. That's fine for music, but not for a video you watch on the computer: for that, use [a wireless screen](wireless-screen.md).

Radio stations and `desktop` are live. `rimokon cast status` says `live`, there's no jumping in them, they're over when their source is, and they leave no place in [the history](#where-each-video-was-stopped). A link that says neither how long nor how big it is counts as live too. Nothing is recorded to disk.

### This computer's sound over Bluetooth

```sh
rimokon cast --audio desktop --bluetooth
rimokon cast --audio desktop --bluetooth "JBL Go 3"
rimokon cast stop
```

On Linux, this computer can play through a TV or a speaker over Bluetooth instead of the network. Everything you hear on the computer then comes from there, notifications and calls too, and no longer from the computer. Nothing has to fill a buffer on the TV first, so the delay should be shorter than a cast's. **So far this has only been tried with simulated devices**, not with a real TV or speaker, and nobody has measured the delay yet.

- **An LG TV** needs no name. It's the TV that your other commands go to, or the one you name with `rimokon -t living`. If it's off, or only its picture is, Rimokon turns it on. Then it opens the TV's [Sound Share](#sound-share-on-lg) screen, pairs this computer with the TV and connects. If the TV asks, allow the computer there. At the end the TV goes back to the app or input that was on before. If Bluetooth calls your TV something else than Rimokon looks for, give that name too: `rimokon -t living cast --audio desktop --bluetooth "Our TV"`.
- **A speaker, or another TV** has to be in pairing mode the first time. Its manual says how: often you hold its Bluetooth button. Give the name that Bluetooth shows for it, in quotes if it has spaces. Once it's paired with this computer, it only has to be on. If two devices have the same name, Rimokon lists their addresses, and you give one of those instead. While they pair, Rimokon allows the device nothing but sound: one that also asks to be this computer's keyboard or mouse is refused that.

Rimokon says what it's doing until the sound plays there. It starts no louder than this computer is at that moment, and no louder than the [volume limit](configuration.md#volume-limits) that the TV, or the speaker linked to it, has at that time. For a device that isn't in your settings, the lowest limit of all your TVs and speakers counts. Rimokon keeps it at that for the first four seconds, because a device may send a volume of its own only then. After that, this computer's volume keys turn it up and down.

`rimokon cast stop` ends it, and so does Ctrl-C while it's still connecting. The sound goes where it went before, unless you have chosen another output meanwhile. A device that Rimokon connected is disconnected. One that you had connected yourself stays connected, and no other Bluetooth device is touched. To pause the sound, pause what plays on the computer: the windows and the [phone page](#from-your-phone) only offer to stop it, and so does the Omarchy panel while the sound is on the TV that it controls. The queue waits meanwhile, and `rimokon cast resume` goes on with it afterwards.

At the end Rimokon chooses the output from before, and your sound server remembers that as your choice. Headphones that used to get the sound as soon as you connected them may not get it by themselves any more. Choose them once in the computer's sound settings, and they do again.

| What happens | What Rimokon does |
|---|---|
| You choose another output on the computer | The sound goes there, and the device stays connected until `rimokon cast stop`. The same command again has the sound go to the device again |
| The device goes out of reach | The sound comes from this computer. If the device is back within 20 seconds, it plays there again, as loud as before. If not, that was the end, and `rimokon cast status` says so. `rimokon cast resume` tries it again |
| The computer goes to sleep | It ends first. After the sleep the sound comes from this computer |
| Rimokon itself was killed | `rimokon cast status` says where the sound may still go, and `rimokon cast stop` puts it back |

This computer and the device stay paired. To undo that, find the device's address with `bluetoothctl devices Paired` and run `bluetoothctl remove ADDRESS`. Then take this computer out of the list on the TV or speaker too.

It needs BlueZ, Linux's Bluetooth service, and PipeWire or PulseAudio with support for Bluetooth. `rimokon doctor` says what's missing. On a Mac, connect the speaker in System Settings, under Bluetooth.

### Present photos, a PDF or slides

Show a folder of photos, a PDF or slides on a TV, a page at a time. Only the pages go to the TV, so the rest of your desktop stays private.

```sh
rimokon present living_room ~/Photos/album
rimokon present living_room ~/Documents/talk.pdf
rimokon present living_room,bedroom ~/Documents/talk.pptx
```

The last one shows the same page on both TVs.

Name each TV in full, as `rimokon tvs` lists it. It has to be on, with nothing playing: finish a cast first, and run `rimokon cast quit`. If an LG or Samsung TV says it's off, or has its picture off, Rimokon shows nothing and tells you how to turn it on. Turn it off during the presentation and it stays off: the next page isn't sent to it. The presentation then ends, or goes on without it if other TVs show it too. It won't take over a TV that's playing something else.

**Turning the pages.** At the prompt, type `next`, `prev` or a page's number, then Enter. `stop` or Ctrl-C ends it. These do the same from another terminal, or from a key binding:

```sh
rimokon present next
rimokon present prev
rimokon present 12
rimokon present stop
rimokon present status
```

`status` prints `Page 3/20`, or JSON with `--json`.

The [phone remote](#from-your-phone) shows the page and has buttons for next, previous and stop while the presentation runs. Rimokon prepares the next page while you talk, so it comes quickly. A jump further takes some seconds. On an LG, the bar of the TV's own player covers the foot of each page for its first 5 seconds or so.

**What it can show**

| | Needs | Limits |
|---|---|---|
| A folder of PNG and JPEG photos, in natural order | FFmpeg | 100 photos, 40 MiB each, 400 MiB together, 64 megapixels and 8192 pixels on a side. Hidden files, links and subfolders are skipped |
| A PDF | [Poppler](install.md#what-each-program-is-for) too | 200 MiB. One with a password can't be shown |
| Slides: `.pptx`, `.ppt`, `.ppsx`, `.pps`, `.odp` | Poppler and LibreOffice too | 200 MiB. Each slide is one still page: no animations, films or sound. Macros aren't run, and pictures that are on a web site aren't fetched |

If LibreOffice shows your slides with other fonts than you're used to, save them as a PDF in the program you made them with.

**Several TVs.** At the start, every one of them has to show the first page. If somebody puts something else on one of them later, that TV is left to them and the others go on.

Each page is made into a silent video, and only the chosen TV can fetch it. The video plays for an hour, as many TVs put a screen saver over a paused one, and a page that's on for longer is loaded again. The copies are removed at the end, your video queue and saved positions stay as they are, and you choose the TV's app or input again yourself.

On a real LG (an OLED C1), photos and PDF pages came out upright, whole and in their right colours. The first page took 7 to 10 seconds, the next ones 3 to 5, and going back to one 6 to 9. Other TVs and Google Cast devices have only been simulated, and no real TV has held one page for long yet.

### One video on several TVs

A broadcast plays one video, a file or a link, on several TVs at once, whatever their make:

| Command | What it does |
|---|---|
| `rimokon cast movie.mkv --to living,bedroom` | Plays it on these TVs (a unique start of a name is enough) |
| `rimokon cast movie.mkv --all` | Plays it on every configured TV that can cast |
| `rimokon cast pause` | Pauses all of them. Resume, seek and stop go to all of them too |
| `rimokon cast resync` | Brings every TV to where the leader is |
| `rimokon cast status` | Shows each TV and what it's doing |

Each TV is reached its own way: LG, Samsung, Android TV and other DLNA TVs over DLNA, and a Chromecast or a Google TV with Chromecast built-in over Google Cast. An Android TV without Google Cast needs a DLNA player of its own for that, which hasn't been tried on a real one. A TV over HDMI-CEC can't take a video, so it's skipped, and Rimokon says so. A Fire TV and a Roku take only a YouTube link, which opens in their own app, and are skipped for anything else. A TV that's off is woken where its kind can be (LG, Samsung, Android TV, Fire TV, Roku); one that still doesn't answer, or refuses the video, is listed as failed, and the others play on.

A file the TVs can play directly goes to each of them as it is. When conversion is needed, the DLNA TVs share one converted stream and the Google Cast TVs share another, however many there are. If a Google Cast device doesn't play the video in 4K, it gets it again in 1080p, and the others keep theirs.

**A YouTube link** opens in the YouTube app of each LG, Samsung, Android TV, Fire TV, Roku and Google Cast TV. The other TVs get it through yt-dlp. A TV that's off is turned on first. Pause, resume and stop reach all of them. A Roku has no stop, so it goes to its home screen, and it pauses only when its YouTube app says that it plays. The rest depends on the TV:

| TV | Where the video starts | Jumps and re-sync | What Rimokon can tell |
|---|---|---|---|
| LG, Google Cast, Fire TV, and Android TV with [network debugging](#android-tv-network-debugging-adb) | At the link's time, or where the others are by then | Yes | Where the video is, when it ends, and when something else plays there |
| Android TV without network debugging | At the link's time, or where the others are by then | No | Whether the TV is on, and still in its YouTube app |
| Roku | At the beginning | No | Whether the TV is on, and still in its YouTube app |
| Samsung | At the beginning | No | Whether the TV is on |

When some TVs can't follow a jump or a re-sync, the others do. The command then names those that stayed as they were, and ends with exit code 1.

An LG's YouTube may [ask who's watching](#youtube-asks-whos-watching) first. `rimokon cast status`, the Cast window and every phone page then say that it waits for an account. If nobody chooses one within a minute and a half, the video is cast to that TV instead. Otherwise that TV may be behind the others by as long as it waited, and `rimokon cast resync` takes it to where they are.

A TV that's turned off, or that leaves its YouTube app for half a minute, is out of the broadcast. `rimokon cast status` says why, and the others play on. While its video is paused, a screen saver may cover it. So only an app that Rimokon knows, such as Netflix, an HDMI input or an LG's live TV counts as leaving then. Once no TV plays the video any more, the broadcast ends by itself. When Rimokon can't tell that the video has ended on a TV, that TV's line says so. Its part is over when the others are done, or 10 minutes after the video's length has passed. An LG may show a notice when Rimokon connects to its YouTube app.

What these TVs do in their own YouTube apps has been tried with simulated TVs only. It still has to be checked on real ones.

A TV that starts late (one that had to be woken, or was slow to answer) joins where the leader is, not at the start: a file seeks there once it plays, and a converted video gets a conversion of its own from that point, as the shared one has moved on. A TV still getting ready when the broadcast is stopped never starts, and one getting ready while it's paused waits, then joins on resume. If the conversion fails partway, the TVs playing it say so (failed, not finished), and the place is kept for next time.

The TVs aren't kept in step frame by frame: each buffers on its own, so expect a second or two between them. `rimokon cast resync` seeks every TV to where the *leader* is: the first TV in `--to`'s order (or the config's, for `--all`) that's playing. One in its own YouTube app leads only when no other TV can. A converted stream starts again from that point on every TV. `rimokon cast status --json` has a `group` list (each TV's `name`, `kind`, `state`, `message` and `position`) and the `leader`. A TV whose YouTube holds the video back also has `waits_for`: `waking` while the TV is turned on, and `account` while it may be asking who's watching.

A broadcast has no queue: playing something on one TV ends it, and `rimokon cast next` and the like say so. Libraries (Jellyfin, Plex) and folders play on one TV. In the Cast window on Omarchy and the Mac, the TV buttons (or the *Play on* menu) above the search box pick several TVs, or *All TVs*; `rimokon web` has *On all TVs* for a pasted link, and its Send to TV page has *All TVs at once*. They offer a Fire TV and a Roku once you paste a YouTube link, and say that the TVs aren't in step.

### One song on several speakers

Rimokon plays the sound of a file, a folder or a link on one Sonos speaker, or on several together. You need no TV for it.

| Command | What it does |
|---|---|
| `rimokon cast --speakers kitchen,bath song.mp3` | Plays it in these two rooms together (a unique start of a name is enough) |
| `rimokon cast --all-speakers ~/Music/album` | Plays the folder on every Sonos speaker that's set up and on |
| `rimokon cast --speakers kitchen desktop` | Plays what this computer plays, live and some seconds behind ([what it needs](#cast-only-the-sound)) |
| `rimokon cast add --speakers kitchen,bath song.mp3` | Puts it at the end of the queue that plays there |
| `rimokon cast pause`, `resume`, `next`, `seek 1:30`, `stop` | Go to all of these speakers together |
| `rimokon cast vol 20`, or `up` and `down` | Sets how loud each of them is. Without a number it says how loud they are |
| `rimokon cast status` | Says what plays, and on which speakers |
| `rimokon cast speakers kitchen,bath` | Says what a cast there would change, and changes nothing |

Radio stations, the sound of a video and [web links](#casting-web-links) work too. It's always only the sound, so `--speakers` needs no `--audio`. A cast plays on speakers or on TVs, not on both at once.

**It asks before it changes a group.** Sonos speakers that play the same are a group. Rimokon makes the rooms that you name one group for as long as the cast lasts. If that takes a room out of another group, or if something else plays in one of these rooms, it says so first:

```text
$ rimokon cast --speakers kitchen,bath song.mp3
kitchen and bath play together until this is over.
bath leaves office, which goes on without it.
Go on? [y/N]
```

A room that you didn't name never plays your song, and what it plays goes on. Each speaker keeps its own volume, so turn a loud one down first.

**The old groups come back** after the last song, after `rimokon cast stop`, and when a song can't start. What a room played before doesn't start again by itself. If somebody has changed one of these groups since, in the Sonos app for example, it stays as it is now. If somebody plays something else on these speakers, your cast ends, theirs goes on, and the speakers stay together. `rimokon cast status` says so each time.

If Rimokon or the computer stops in the middle, `rimokon cast status` says which groups are still changed. `rimokon cast stop` puts them back, and so does any other cast.

**In a script** nobody is there to answer. The command then says what it would change, does nothing, and ends with [exit code 3](#in-scripts). `--yes` says yes to everything. With `--json`, the question comes as JSON: `rooms`, `groups` (whether a new group is made), `leaves`, `stops` and a `key`. Give the command again with `--yes=KEY` to say yes to just that. If something else would change by then, it asks again. `rimokon cast speakers kitchen,bath --json` prints the same JSON and never plays anything. `resume`, `toggle`, `next`, `prev`, `jump` and `restart` may ask too, when they start a queue again after its groups have gone back. They don't ask twice about the same change.

MP3, AAC in M4A, FLAC, Ogg Vorbis and WMA go to the speakers as they are, in stereo and up to 48 kHz. Everything else is converted to MP3 with FFmpeg on the way.

**Let the speakers in.** They fetch the sound from this computer. If its firewall (ufw) is on, run `rimokon firewall --speakers kitchen,bath` once, or `--all-speakers`. It shows each command before it asks for your password. `rimokon firewall remove --speakers kitchen,bath` takes the rules away.

In the [Cast window](omarchy-and-mac.md) on Linux, pick the speakers above the search box. On a Mac, pick them in the **Play on** menu of its Cast window. On the [phone remote](#from-your-phone), paste a link and tap **On speakers**. All three show the question and wait for your answer.

It has been tried with simulated Sonos speakers only. HEOS and MusicCast speakers can't do this yet.

### App buttons: your favourites

The remotes (on the Omarchy bar, in the Mac app and `rimokon web`) have a button for each of your favourite apps, the same list everywhere. Pick them in the root of `~/.config/rimokon/config.toml` before the first table, as an array of strings in any case:

```toml
apps = ["Netflix", "YouTube", "Shahid", "Plex"]
```

Without the key you get Netflix, YouTube, Prime Video and Plex. Use `apps = []` for no app buttons. A remote shows only the buttons the current TV can open, and changes them when you switch TVs:

| TV | Which favourites it can open |
|---|---|
| LG | Any app installed on it. Rimokon asks the TV, and remembers the answer for 10 minutes |
| Samsung | What the TV lists. Many 2020 and newer models won't list their apps; then the apps Rimokon knows the IDs of |
| Android TV | The apps Rimokon knows by name, and any package name you put in the list (`com.example.app`), since the protocol can't list what's installed |
| Fire TV, Roku | The apps that are on it |
| Google Cast, other TVs with DLNA, HDMI-CEC | None |

Rimokon knows Netflix, YouTube, Prime Video, Plex, Shahid, OSN+, Disney+, Max, Apple TV, Crunchyroll, Paramount+, Hulu, DAZN, Pluto TV, MUBI, Twitch, Spotify, Anghami, YouTube Music, Jellyfin, Kodi, VLC and Moonlight, among others; not every one on every kind of TV. `rimokon apps` shows what the current TV can open, and why not when it can't (`rimokon -t bedroom apps` for another TV; `--refresh` asks the TV again; `--json` is what the remotes read):

```text
$ rimokon apps
favourites (apps) on living_room (lg)
  ok  Netflix          netflix
  ok  YouTube          youtube.leanback.v4
  ok  Shahid           net.mbc.shahid-lgapp
  --  Plex             not installed on the TV
```

`rimokon app NAME` opens any app the same way, favourite or not. `rimokon apps --all` lists the apps on the TV (`--json`: `[{"id", "title"}]`), and on LG `rimokon app` alone does too. On LG those are the apps in the TV's launcher; it can leave out Home and the HDMI inputs. On Samsung it's the TV's own list, and when the TV won't give one, `rimokon apps --all` says it can't list its apps rather than guess. On Android TV it needs network debugging (`rimokon tv adb setup`) and lists the apps with a TV launcher entry (before Android 9, the apps installed beside the system's); without it, `rimokon apps --all` lists only the apps Rimokon knows by name, and `--json` fails.

You can also give a part of the name, or the app's ID. On LG, `rimokon app com.webos.app.home` opens Home even when it isn't in the list. A name or ID that matches exactly comes first, then a part of a name. A word with a dot in it that no name has is taken as an ID, exactly as you typed it.

On Samsung, `rimokon app NAME` and `rimokon youtube LINK` wake a TV with a saved MAC address first, and wait up to a minute for it to come on. The app buttons on the [phone page](#from-your-phone) and an AI app that uses [`rimokon mcp`](#any-mcp-app-rimokon-mcp) wait for it too. If nothing answers at the TV's address even after the wake packet, it gives up after about 20 seconds: check the address, and that the TV is on the network. Turn on **Power On with Mobile** in the TV's network settings. Use `rimokon tv key --hold 1s RIGHT` to let the TV repeat a key for a second. The duration accepts units such as `ms` and `s`, up to 30 seconds.

If a Samsung pairing prompt doesn't appear, or the TV refuses this computer, open **Settings > General > External Device Manager > Device Connect Manager > Device List** on the TV, remove **Beam**, then run `rimokon pair` again. (That's the name Samsung TVs know this computer by, from before Beam became Rimokon. It stays, so that no TV has to be paired again.) External Device Manager is under **General & Privacy** on 2022 models, and under **Connection** on 2023 and 2024 ones. Rimokon gives you up to 45 seconds to answer after the remote connection opens.

On Samsung models that provide an app inventory in Developer Mode, add `sdb = true` to the TV's table in the config to have `rimokon apps --all` read it, and `rimokon app NAME` open the apps in it by their names. Put Tizen Studio's `sdb` on `PATH` and connect from that computer with `sdb connect TV_IP:26101` using the address in Rimokon's config. This uses your existing SDB connection. Some sideloaded apps have only a Tizen ID in the inventory, and whether a TV opens an app by that one hasn't been tried. If yours says that it doesn't have the app, open it with the TV's own remote.

### A button for a film, a series or a clip

Copy a title's link: the address in your browser, or what the **Share** button of the service's app copies. Run `rimokon shows add family`, then paste it at the hidden prompt. Words that came along with the link are dropped. Use up to 64 lowercase English or Arabic letters, digits and underscores. For example, `rimokon shows add سهرة_العائلة` makes a button labelled “سهرة العائلة”. The phone page and Omarchy bar turn `movie_night` into “movie night”. Each room uses its own TV. On the Linux and Mac remotes, buttons sit beside your favourites. Each row holds up to four buttons. Hover to see a long name. A tap tells you if only the app opened.

- `rimokon shows` lists names and services. `rimokon show family` opens the button. Choose a room with `rimokon -t den show family`. A scene can include a line like `show family`. On Linux, [`rimokon palette`](omarchy-and-mac.md#find-a-room-app-show-or-scene) finds your shows too.
- An LG or a Samsung TV that's off is turned on first, and Rimokon says so. That can take up to a minute. In a scene for [Home Assistant](#home-assistant), only `on` turns a TV on.
- `rimokon shows remove family` removes it. To change a button, remove it and save it again. Saving a name that another button uses is refused. A scene can have the same name, since `rimokon show family` always asks for the saved show.
- From a script, feed the link on stdin. Give `--kind movie`, `--kind series` or `--kind episode` for Netflix, or `--kind movie` for a Disney+ film whose link has `/video/` in it. Leave the kind out if unsure. Never put the link on the command line.

What the TV is asked for depends on the service and on the TV. **No saved title has been tried on a real TV yet, from any service.** Simulators take the request, and can't show what the service's app does with it.

| What you paste | LG | Android TV | Fire TV | Roku | Samsung | Title tried on a real TV? |
|---|---|---|---|---|---|---|
| **YouTube:** a watch, Shorts or youtu.be link | The video | The video | The video | The video | The video | Not from a button. `rimokon youtube` asks an LG in the same way, and plays on a real one |
| **YouTube:** a playlist | App only | App only | App only | App only | App only | No |
| **Netflix:** a title or watch link, or the address of a page that a title is open on (`jbv=` in it) | A film, with `--kind movie`. Otherwise app only | The title | App only | The title, with its `--kind` (for an episode, a watch link). Otherwise app only | App only | No, on none of them |
| **Disney+:** a link with `/video/` in it | App only | App only | App only | A film, with `--kind movie`. Otherwise app only | App only | No |
| **Disney+:** any other link of a film or a series (`/browse/entity-…`, `/play/…`, `/movies/…`, `/series/…`) | App only | App only | App only | App only | App only | No |
| **Prime Video:** a title, also as its app shares it, or on Amazon's own site | App only | App only | App only | App only | App only | No |
| **Shahid:** a series, a film, an episode or a clip | App only | App only | App only, if the TV lists it | App only, if the TV lists it | App only, if the TV lists it | No |
| **Plex:** a film or a series on watch.plex.tv. Links to a Plex server of your own are refused | App only | App only | App only | App only | App only | No |

**App only** means that just the service's app opens, and you choose the title there. Rimokon doesn't know a way yet to ask that TV for it, and says so each time. Nobody has shown that the app can't. Your button keeps the title, so it can open it once there's a way. [What is known about each app](design/saved-shows-756.md), and how you can help.

“Asked Netflix to open it” means that the TV got the request and didn't refuse it. The app can still show its home page, a profile choice, an ad or a different title. When the TV answers that it doesn't have the app, Rimokon says which one, and opens nothing else. The buttons use the accounts already on the TV. See [saved shows in the settings](configuration.md#saved-shows).

### Volume limits and app startup levels

Rimokon can keep the volume down at night. Set the loudest volume for a TV or speaker between two times, and every command, scene and remote of Rimokon's keeps to it: a request for more is refused, with the highest level allowed. You can also give an app the volume it starts with. Where that volume can't be set, the app opens with the volume as it is, and Rimokon tells you. [How to set them](configuration.md#volume-limits).

On Android TV and HDMI-CEC you may hear a brief dip before a rise during quiet hours. Rimokon measures a step by turning down first. The limit depends on equal, constant steps and reliable readings. If it reaches zero it stays there: set a level once by hand or remove the limit for this device.


### Scenes

A scene is a file in `~/.config/rimokon/scenes/` with one `rimokon` command per line; run it with `rimokon <name>`. Give it a name that isn't one of rimokon's commands (`status`, `web`, `mcp`, `youtube`, ...): the command would run instead. `rimokon scenes` and `rimokon doctor` say when a scene's name is a command (newer ones include `app`, `close`, `input`, `key`, `notify`, `pipe`, `remote`, `show` and `shows`), so you can rename it. A scene called `youtube`, from before that was a command, still runs as `rimokon youtube` with nothing after it. A `#` at the start of a line or after a space starts a comment, but not inside quotes (`notify "Movie #1"`), and quotes keep words with spaces together, as in a shell (`cast "/tmp/My Film.mkv"`). Rimokon reads the whole scene, and the scenes it runs, before the first line: a mistake (a quote that isn't closed, a command that isn't one, a `-t` or `-s` naming a TV or speaker that isn't set up, a scene that runs itself, scenes inside scenes more than 10 deep) stops it with nothing done, and the message names the file and the line. See [`examples/scenes/movie`](../examples/scenes/movie):

There's an example to start from. In a source checkout:

```sh
mkdir -p ~/.config/rimokon/scenes
cp ~/dev/rimokon/examples/scenes/movie ~/.config/rimokon/scenes/
rimokon movie
```

The packages carry the examples too: `/usr/share/rimokon/examples` from the AUR, `$(brew --prefix)/share/rimokon/examples` from Homebrew.

### A sleep timer

`rimokon tv off --in 45m` turns the TV off in 45 minutes. The time is `90s`, `45m`, `1h30m`, or a plain number of minutes (up to a day). `rimokon tv off --cancel` stops it, and setting a new one replaces it. Turning the TV off through Rimokon in any other way (`rimokon tv off`, a scene, the Off switch on the bar, the Mac app or the phone remote) cancels its timer too, so a TV you turn back on later isn't switched off in the middle of a show.

For another TV, name it: `rimokon -t bedroom tv off --in 1h`.

The timer keeps running after you close the terminal. On Linux it's a systemd user timer (`systemctl --user list-timers 'rimokon-sleep-*'` shows it), set for a clock time so it still fires when the laptop wakes from sleep. On a Mac, or without systemd, a small background process waits instead. Each TV has its own timer, and it turns off the TV it was set for, even if you switch the default TV with `rimokon use` meanwhile. `rimokon forget` stops the timer of the TV it removes. A timer turns off only the TV it was set for: when no TV has exactly that name any more, or the name is another TV's by then, it turns nothing off, and [the log](#the-log) says so. A TV with a new address is still the same one when Rimokon has its MAC address. A timer ends when you log out or restart.

`rimokon status` shows it (`sleep:   off in 32 min`), and so does `rimokon status --json`, as `sleep_at` (when, with the time zone) and `sleep_in` (seconds left) on the TV. While it runs, the Omarchy panel, the Mac menu-bar app and the phone remote say *Off in 32 min* and can cancel it.

### Activities

An activity runs a saved scene and keeps track of what it changed on one
paired LG TV and its linked speaker. For example, save these lines in
`scenes/movie` inside the settings folder.

```text
tv on
wait-tv
vol 20
tv app netflix
```

```sh
rimokon -t =den activity movie --plan
rimokon -t =den activity movie
rimokon -t =den activity status
rimokon -t =den activity stop
```

Preview checks the words and named outputs. Startup also checks installed apps,
available inputs, readable state, limits and startup rules before changing anything.
Use `app NAME`, `input ID`, absolute `vol N`, `mute`, `unmute`,
[`sound-mode NAME`](#sound-modes), `wait SECONDS`
(up to one minute total) and `off` last. With `tv on` first, the TV is woken
as the scene itself would wake it, and `wait-tv` right after says how long to wait.
Audio goes to the named linked speaker by default. Use `tv vol N` or `tv mute`
for the TV itself. Choose one app or input. Set each property once.
Nested scenes, saved shows, text, links, keys and launching arbitrary programs are refused.

**Stopping.** Run `rimokon -t =den activity stop`. Rimokon checks each
setting again in reverse order. If the activity opened a film app and
you switched to another input, that input stays. If the volume still
matches the one it set, Rimokon puts back your old level within the
current limits. It leaves the power alone. Use `activity stop --keep`
to end the activity and keep everything as it is.

During a wait you can still use the remote, open another app, switch inputs
and adjust the sound. The volume and mute controls take turns for each
change. A handheld remote can change a setting between the final check and
the command. An app cannot tell Rimokon how far you got inside it.

If starting fails, check the list of changes. Rimokon puts back earlier
changes on its own only when a device can refuse the write if the value
has just changed. On LG and Sonos you choose `activity stop` yourself.
If a command lost its reply Rimokon leaves that step alone, even after a
restart. `activity status` tells you what to check. For a replaced TV or
speaker, use `activity forget ID` with the ID shown there to remove the
[private record](configuration.md#activities). The new device gets no command.
The record of a TV you have renamed or removed goes when another activity uses
the same TV or speaker.
Plain scenes still work as before.

### Recurring schedules

A Mac, or a Linux computer with a systemd user manager, can run an action at the same local time each day, on weekdays or on weekends. For example, turn the living-room TV off at 23:00 every weekday:

```sh
rimokon schedule add weekdays 23:00 --zone Europe/London -t '=living' off
rimokon schedule add daily 08:00 --zone Europe/London -s '=kitchen' vol 20
rimokon schedule add weekends 20:00 --zone Europe/London -t '=living' scene movie
rimokon schedule add daily 20:50 --zone Europe/London -t '=living' message "Bedtime in 10 minutes"
rimokon schedule list
rimokon schedule list --json
rimokon schedule disable ID
rimokon schedule remove ID
```

`daily`, `weekdays` and `weekends` use a 24-hour clock. `--zone` pins a named time zone, or Rimokon uses the computer's named zone when it can identify it. If it cannot, supply `--zone`, such as `UTC` or `Europe/London`. Changing the computer's time zone later does not move existing schedules. A skipped local time at the spring daylight-saving change is skipped. A repeated local time in autumn runs once at its first occurrence.

Use exact saved device names. `-t '=living' vol 20` sets the TV's own volume. Use `-s '=kitchen'` for the named speaker, including one linked to a TV. The default TV, prefixes and temporary address overrides are never used. Devices need a saved address, and HDMI-CEC needs an explicit adapter. A scheduled scene uses the explicit target on each line or the target given when adding the schedule. A scene without a root target needs explicit targets in all its actions. Rimokon pins each receiver's name, kind and identity, and the contents of all scenes it runs, including nested scenes. A TV or speaker with the same known MAC can move to a new address. If either MAC is unknown, the address must agree. The schedule remembers a MAC learned later at the original address. HDMI-CEC must keep its adapter and logical target. The worker checks these identities and scene contents each minute and again before an occurrence. If the receiver or scene changes, the schedule needs review. If the settings file or a scene is missing, the result is `unavailable`. The schedule stays on. Restore the file for the next occurrence. The missed action will not run late. An unsupported saved record is also marked needs review; other schedules keep running. Remove it by ID and add it again after checking the receiver or scene.

The permitted unattended actions are `on`, `off`, `mute`, `unmute`, absolute `vol N` (0–100), TV media `play`, `pause`, `stop`, `wait-tv [seconds]` (up to 60 seconds), `app NAME` for the apps that Rimokon knows, on LG, Samsung, Android TV, Fire TV or Roku, and [`message TEXT`](#scheduled-messages). Actions must be supported by the selected device. For speakers use volume or mute. Scenes may contain these commands and nested named scenes. Their explicit `wait-tv` steps must total no more than two minutes. Typed text, links, casting, app parameters and shell commands cannot be scheduled. Pair the TV before scheduling it. `on` sends a TV that's off a wake packet if it needs one, as `rimokon on` does, and no other action turns a TV on. If you [turned discovery off](configuration.md#discovery-debugging-and-proxies), no wake packet is sent, and the last result is `TV not woken: discovery is off`.

The schedules are kept privately in `$XDG_STATE_HOME/rimokon/schedule` (normally `~/.local/state/rimokon/schedule`). While a schedule is on, Rimokon is started once a minute: on Linux by the `rimokon-schedule.timer` systemd user timer, on a Mac by the launch agent `io.github.eyadsibai.rimokon.schedule` in `~/Library/LaunchAgents`. Each store is bound to its settings and state folders while any schedule is enabled. Adding a schedule refreshes the worker's executable and PATH in that same profile. To switch profiles, review and disable or remove all the store's schedules first. If the worker unit or launch agent is missing while schedules are enabled, review and disable those schedules before creating a new worker.

The worker evaluates the current occurrence and allows up to 60 seconds of start jitter. If the computer is asleep, off, logged out without a running user manager, or busy past that grace, the occurrence is skipped. A Mac needs you to be logged in at its screen (it may be locked); a login over SSH alone isn't enough. A second command delayed beyond that minute by a long first one is marked `missed`. Future occurrences still run. Rimokon records each claim before sending actions, prevents simultaneous schedule workers, and does not retry a failed or uncertain action. An interrupted claim appears as `claimed` in the last result and is not replayed. A claim dated more than one civil day in the future is ignored, so correcting a badly set clock does not block future occurrences. Failed occurrences and schedules requiring review write a warning with their ID and result to `rimokon logs`. A scene stops before its next action after two minutes of wall time, including time the computer spent asleep. Disabling or removing stops future occurrences. An already claimed action may finish.

From macOS 15 on, a schedule also needs the Mac's leave to reach your local network. The leave that you gave the Mac app (**System Settings**, **Privacy & Security**, **Local Network**) counts for schedules too, so the sure way is to have the app and allow it there. Without the app, macOS has to ask for `rimokon` itself when a schedule first runs, and it may not ask: the run is over too soon. This follows [Apple's note on the subject](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy) and hasn't been tried on a Mac yet. `rimokon doctor` names this permission when nothing on the network can be reached.

`rimokon status` says what a schedule does next to the TV (`next:    off, tomorrow 23:00`), and so do the Omarchy panel, the Mac menu-bar app and the phone remote (*Next: turn off · tomorrow 23:00*). `rimokon status --json` has it as `schedule` on the TV and on the speaker, when there's one: `id`, `at`, and either `scene` or `command` with its `level` or `app`.

A successful scheduled off cancels a matching sleep timer that was present before the off action. It leaves other TVs, other settings profiles and any newly replaced timer alone. Older sleep timers without a profile are matched by their saved TV identity. If off was delivered but the matching timer could not be revoked, the schedule reports `off delivered; sleep timer cleanup failed` and logs the schedule ID. Check the listed target and cancel its sleep timer manually if needed. The off action is not replayed.

This suits a computer that stays on. For triggers and conditions, use [Home Assistant](#home-assistant).

#### Scheduled messages

`message TEXT` shows the text full-screen for 15 seconds, as [`rimokon message`](#show-a-full-screen-message) does with its default look. It takes no options, so there's no `--over`: while Rimokon plays something, the message is refused and the occurrence is marked `failed`. Put `--` before text that starts with a dash. The computer needs FFmpeg.

A TV that's off stays off. The last result is then `TV off`, also for a TV that can't be reached, and the next occurrence runs as usual. A message never comes late: an occurrence that was missed is skipped. In a scene, the lines after a message that wasn't shown don't run.

The text is kept only in the private schedule file, and in the scene if it comes from one. `rimokon schedule list` and the log say that it's a message, not what it says.

### See the TV's screen from the laptop

On an LG TV, a Fire TV, or an Android TV with [network debugging](#android-tv-network-debugging-adb), `rimokon shot` saves a screenshot to `~/Pictures` (`rimokon shot - | wl-copy` copies it instead), and `rimokon peek` opens a window that follows the TV's screen at about one frame a second (it needs `mpv` with `--input-ipc-client` support). The camera and eye buttons at the top of the Remote window do the same. The TV hides protected video (Netflix, Prime Video, live TV, HDMI inputs) from both, so those come out black.

### Check the TV panel visually

Run `rimokon test-screen` with the TV already on. If the TV says it's off, or a Chromecast says so of its TV, Rimokon shows nothing and tells you how to turn it on. It asks before each pattern, so a TV that you turn off meanwhile stays off. Rimokon generates full-screen white, greys, red, green, blue, black and a moving gradient using FFmpeg. Type `next` or `prev` and press Enter to step through the patterns manually. A solid colour stays on the TV for an hour at most, and the moving gradient plays for 30 seconds. Type `stop`, close stdin or press Ctrl-C to finish.

The patterns help you look for burn-in, image retention, uneven areas and dead or stuck pixels. Rimokon cannot see what the physical panel displays and does not diagnose or repair it. This works with TVs that can receive DLNA or Google Cast video. Rimokon restores the previous app or input when the TV can report it (LG and supported Android TVs), but cannot restore the exact playback position or an unknown app. If you stop the check while a pattern is still loading and the TV shows an app that Rimokon can't place, it stops the pattern and leaves that app on. The other TVs stop the pattern and need you to select the previous input or app yourself. If another sender's video or a changed foreground app has replaced the pattern, Rimokon ends the check without interrupting it. If the TV no longer reports which video or app is active, Rimokon reports that uncertainty and only stops a pattern whose media URI it can still confirm.

Finish any cast and run `rimokon cast quit` first. The check uses the same casting port and holds the caster's service lock while it runs. It leaves the saved queue and your resume positions alone, and stops serving the patterns and removes its temporary files when you stop it.

On LG, `rimokon test-screen --panel-care` opens the TV's settings so you can find the OLED or panel-care page, if your model provides it. You decide whether to run that TV's own panel-care operation.

### Show a full-screen message

Choose a TV that's on and can play videos over DLNA or Google Cast.
Rimokon shows the picture for 15 seconds by default. Set `--for` to a
duration from `5s` to `10m`. Press Ctrl-C or run `message --clear` for the
same TV to finish early. Clearing when no message is active does nothing.
Only one message can be on at a time, also with several TVs. Another is
refused until the first has ended. A message also ends, within a few seconds,
when another video takes its place on the TV.

If the TV reports standby or its picture is off, or Rimokon can't reach
the receiver before sending, the command exits with code 3 and tells you
how to turn the TV or picture on. It does the same if someone turns the
TV off while the message is being made. For a plain DLNA TV or Chromecast,
use the TV's own remote. A Chromecast knows that its TV is off only if
the TV tells it over HDMI-CEC. If the TV doesn't, the message may turn
it on. A separate DLNA receiver can't tell whether its display is on.
Exit 1 can mean the TV received the message but didn't confirm it.
Check before sending it again.

If the TV stops answering while the message is on it, Rimokon can't know
whether it's still there. It takes up to 20 seconds to be sure of that. Then
the command says so and exits with code 1, and so does `message --clear`.
End the message with the TV's remote then, and also if the command says that
it couldn't stop the message.

If another device answers at a saved LG address, Rimokon stops before
sending the pairing key or the picture. Check the TV's address and run
`rimokon setup` to confirm it.

```sh
rimokon -t living message "Dinner is ready!"
rimokon -t living message --for 20s --size large "العشاء جاهز"
printf '%s\n' 'العشاء جاهز — Dinner is ready' | rimokon -t living message --stdin
rimokon -t living message --clear
```

The TV fetches a short silent video from this computer. FFmpeg needs libass
and libx264. Homebrew's normal FFmpeg has no libass, so on a Mac also run
`brew install ffmpeg-full`. Rimokon finds it by itself when Homebrew's `bin`
folder is on the PATH. The casting port must be reachable from the TV. Rimokon
stops serving the temporary video when the message ends.

If Rimokon is already casting a film to this TV, it asks you to choose
whether to interrupt it. Run `rimokon -t living message --over "Dinner is ready!"`
to pause a single film, show the picture and continue from the saved place.
A film you already paused stays paused. If playback cannot restart, check
the TV and use `rimokon cast resume`. While a film is still starting, wait
until it plays. End a broadcast before showing a message, since pausing it
would interrupt the other TVs too. Wait for a film playing on another TV to
end first.

`--over` can't pause what's live (a live stream, a radio station, or this
computer's sound), or a YouTube video that a Google Cast device plays in its
own YouTube app. End those first with `rimokon cast stop`. A film that waits
for `rimokon cast resume` isn't on the TV, so the message needs no `--over`.

Rimokon tries to bring back the previous app or input on LG and supported
Android TVs. You may need to press Play again or select the input yourself.
The app to restore is the one open when the picture finishes rendering.
If someone opens another app while the TV is loading the message, Rimokon
leaves it alone and exits with code 1. Switching away after the message
appears is fine. The command never asks the TV to turn on.
On an LG, the bar of the TV's own player covers the foot of the message for
its first 5 seconds or so.

If someone turns the TV off while the message is on it, the TV stays off.
Rimokon doesn't open the previous app again, and a film that `--over`
paused stays paused at its place. Turn the TV on and run
`rimokon cast resume` to go on with the film. The film waits for that
command too if the TV stops answering, or if someone starts a video from
another phone or computer over the message. That video plays on.

#### Preview a full-screen message

Save a 1920×1080 PNG on this computer with FFmpeg and libass. No TV connection
or settings are required. English, Arabic and mixed sentences use the bundled
rounded fonts. Long text wraps, then gets smaller to fit. The preview drops
a standalone dash where a line breaks, keeping dashes within a line.
Rimokon refuses text that still overflows.

```sh
rimokon message --save dinner.png "Dinner is ready!"
rimokon message --save dinner-ar.png --size large --font rounded "العشاء جاهز"
rimokon message --save bedtime.png --size medium --color '#BCDCCB' --background '#3A1238' "Bedtime in 10 minutes"
printf '%s\n' 'العشاء جاهز — Dinner is ready' | rimokon message --save mixed.png --stdin
```

Use `--size small|medium|large` (large by default), `--font rounded` (default),
the name of an installed font (requires the fontconfig `fc-match` command),
or a `.ttf`, `.otf` or `.ttc` file (up to 32 MiB, the first face of a
collection). Choose text and background colours in `#RRGGBB` format, with a
contrast ratio of at least 4.5:1. The default text is plum on mint. The bundled
rounded typefaces match the remote. Baloo Bhaijaan 2 renders Arabic punctuation
and digits at the same weight as the letters. Other glyphs may use a system
font. The preview accepts at most 1,200 characters and 24 explicit lines.
Tabs wrap as four ordinary spaces. Excessively wide unbroken gaps are refused
if they cannot be measured safely at a readable size.
Use `--stdin` to keep the original text out of the process list. Subtitle
text and private renderer diagnostics are temporary. An existing PNG
or link is never overwritten.

### Android TV: network debugging (ADB)

An Android TV works without anything extra: power, keys, apps, typing and YouTube go over the protocol Google's own phone remote uses. Turning on the TV's **network debugging** adds more, the way LG's Developer Mode does for LG. It's optional; `rimokon setup` asks about it after pairing, and `rimokon tv adb setup` walks you through it any time:

| With network debugging | Command |
|---|---|
| Screenshots, and a window that follows the screen | `rimokon shot`, `rimokon peek` |
| The apps on the TV's home screen (its launcher; an app without a TV launcher entry isn't listed), and any of them by name | `rimokon tv apps`, `rimokon app jellyfin` |
| What's playing in any app that says (YouTube, Netflix, Plex, Spotify, ...): title, state and position | `rimokon tv playing`, `rimokon status`, the remote's playbar |
| Jumping in what's playing | `rimokon tv seek +60`, `rimokon tv seek 42:00` |
| Typing into a field the remote's keyboard misses | `rimokon type --adb "text"` (it falls back by itself) |
| Moonlight straight into the stream | `rimokon screen` ([wireless screen](wireless-screen.md#by-hand-android-tv)) |
| Stopping an app | `rimokon close netflix` |

To turn it on:

1. On the TV, open **Settings > System > About** (on some TVs, *Device Preferences > About*) and press OK on **Android TV OS build** (or *Build*) seven times, until it says you're a developer.
2. In **Settings > System > Developer options**, turn on **USB debugging**, then **Wireless debugging** if it's there (Android 11 and newer: Google TV Streamer, recent Sony and TCL sets) or **Network debugging** (Android 9 and 10, Nvidia Shield). A Chromecast with Google TV needs only USB debugging.
3. Run `rimokon tv adb setup`. With Wireless debugging, choose *Pair device with pairing code* on the TV and type the port and the 6-digit code it shows. Then Rimokon needs the *connection* port, which is another one: the one after the address under *IP address & Port* on the Wireless debugging screen. It finds it by itself on most networks, and asks when it can't. `rimokon tv adb pair <pairing port> <code>` does the pairing without questions; if it then says to connect, run `rimokon tv adb connect <connection port>`. Otherwise Rimokon connects on port 5555 and the TV asks **Allow USB debugging?**: tick *Always allow from this computer* and choose OK.

It needs `adb`, from Android's platform-tools ([install](install.md#what-you-need)). Rimokon saves `adb = true` in the TV's settings table; adb keeps its own key in `~/.android`, and nothing else is stored. `rimokon tv adb status` checks it, and `rimokon tv adb off` stops Rimokon using it (turn it off on the TV too if nothing else needs it: anyone on your network who gets the TV to accept their computer can control it this way).

What to expect:

- **Positions without a length.** Android tells which app plays what and where, but not how long it is, so the remote shows the title and the position, without a seek bar.
- **What the app takes.** While the app that plays is the one on the screen, `tv.playing.actions` in `rimokon status --json` lists which of `play`, `pause`, `stop`, `prev`, `next`, `rew` and `ff` the app says it takes. That's for scripts: the remotes always have the same keys. Without the list, the app doesn't say, or another app is on the screen.
- **Seeking steps.** Android has no command to jump to a time, so `rimokon tv seek` presses fast-forward or rewind, checks where the app landed, and repeats, a few rounds at most. That's best effort: it gets within a few seconds of a nearby time, but an app that jumps 10 seconds a press can't cross an hour this way, so a long jump may end short; Rimokon then says where it got to (run it again, or seek in the app). An app that doesn't skip with those keys can't be sought this way, and Rimokon says so.
- **App names.** Android only gives app names to programs on the TV, so Rimokon names the apps it knows (Netflix, Plex, ...) and makes the rest from the package (`com.hbo.hbonow` is "Hbonow"); `rimokon tv apps` lists both.
- **Typing over adb** takes plain ASCII; other text goes through the remote's keyboard path.
- **Notifications** (`notify`) stay LG's: Android TV shows no pop-up for a notification posted from outside an app, and Rimokon installs nothing on the TV.

### The touchpad on an Android TV

An Android TV and a Fire TV have no pointer, so in the Remote window (on Linux and the Mac) the touchpad moves the focus instead: swipe for arrow keys, click for OK, right-click for Back, and scroll a row at a time. The speed (`[` and `]`) sets how far a swipe goes for each arrow. It needs nothing extra.

The Info key (ⓘ, and `rimokon tv key info`) is a long press of OK on an Android TV, as on Google's own remotes, which have no Info key: Google TV uses it for the details and actions of what's selected. `rimokon tv key KEYCODE_INFO` sends Android's own Info key, which few apps act on. On a Fire TV the Info key is the Menu key (≡), which shows what you can do with what's selected. Over HDMI-CEC the Remote window and the phone page have no Info key, as no TV is documented to act on it.

### Holding a remote key

On Android TV and Samsung, hold an arrow to move through a list, or hold OK, Home or Back for the app's long-press action. Rimokon tells the TV when the key goes down and when it comes up, and the TV repeats it by itself. For example, `rimokon key --hold 1s ENTER` holds OK for one second. Choose a duration up to 30 seconds. Ctrl-C releases the key early. The command works on a Roku too; the remotes below hold keys on Android TV and Samsung only. All of this has been tried with simulated TVs only. If you have a real Samsung, [these checks](testing-on-a-real-tv.md#a-samsung-tv) help.

The Remote window, on Linux and on the Mac, handles holds with the mouse and keyboard. On a TV without long presses, an arrow or the TV's volume buttons repeat while held. In Kitty or another terminal that supports the Kitty keyboard protocol's key-up events, run `RIMOKON_REMOTE_KEY_EVENTS=1 rimokon remote` for Android TV or Samsung. A quick press sends one tap. The first keyboard repeat starts a hold, and letting go or leaving the window ends it. Other terminals keep the usual taps. Volume changes remain separate steps, each subject to the TV's volume limits.

The [phone page](#from-your-phone) holds a key while your finger stays on it. On a TV without long presses, an arrow repeats there too, and any other key goes once. Each tap of its volume buttons is one step, and a guest's page takes taps only. If the phone goes away meanwhile, Rimokon lets go of the key within three seconds.

The pipe (`rimokon tv pipe`) of an Android TV or a Samsung TV lists the keys it can hold in the ready line's `hold_keys` array. Send `hold ENTER` and then `release ENTER` through the **same** pipe. Whatever else you send lets go of the key first, and so does closing the pipe. After a disconnect, start with a new press. Rimokon never retries a hold on a different connection. It only tells a Samsung TV there that the key is up.

### Talking to an Android TV

Some Android TVs and Google TVs take what you say to this computer, the way they take what you say to their own remote: "play some jazz", for example. It works from Linux and from a Mac. It was tried on a simulator only, not on a real TV yet, so [your report](testing-on-a-real-tv.md#android-tv-and-google-tv) helps. On a Mac it hasn't been tried with a real microphone either.

| Where | How |
|---|---|
| In a terminal | `rimokon voice`, talk, and press Enter when you're done |
| In the terminal's remote | `rimokon remote`, press `v`, talk, and press Enter when you're done. With `RIMOKON_REMOTE_KEY_EVENTS=1` in a terminal that supports it ([above](#holding-a-remote-key)), hold `v` while you talk |
| In the Remote window | Hold the microphone key under Home, or `v`, while you talk |

- **It has to be a TV that listens.** Each TV says whether it does when Rimokon connects. If yours doesn't, the Remote window has no microphone key, and `rimokon voice` says that the TV can't listen to what you say.
- **On Linux it needs `pw-record` or `arecord`.** Most desktops have one of them already, and `rimokon doctor` says whether yours does ([how to get one](install.md#what-each-program-is-for)). They record from your system's default microphone.
- **On a Mac it needs the [Rimokon app](omarchy-and-mac.md#on-a-mac-the-menu-bar-app),** in the terminal too. **Rimokon Sound**, a small app inside it, records from the microphone that **System Settings** has under **Sound**. The first time, and again after an update, macOS asks whether Rimokon Sound may use the microphone. Allow it, then talk again.
- **On Linux you can talk right away.** What you say while the TV gets ready isn't lost. On a Mac the microphone takes a moment to start, so wait until Rimokon says that the TV is listening.
- **You have half a minute each time.** Then Rimokon ends it.
- **Close the remote when you like.** The TV still hears your last word. The terminal's remote takes about two seconds to end then, and Ctrl-C ends it at once.
- **The sound goes to your TV and nowhere else.** It's encrypted on the way, as your key presses are. Rimokon never saves it and never logs it. What the TV does with it is up to the TV, as with its own remote: it may send it to Google, for example.

The phone remote, AI apps (`rimokon mcp`) and schedules have no command that turns the microphone on, and a scene can't have one.

In the pipe, a TV that listens has `VOICE` among the ready line's `hold_keys`. What you say goes to the TV from `hold VOICE` to `release VOICE`, or until the next command. The pipe prints `{"talk": "listening"}` once the TV listens, `{"talk": "over"}` when it has stopped before you let go, and `{"talk": "tapped"}` when you let go too soon to say a word. When the pipe ends, the TV still hears what you said last, so that the pipe may take two or three seconds longer.

### Closing an app (LG)

`rimokon close netflix` closes an app. It works on a Fire TV too, and on an Android TV with [network debugging](#android-tv-network-debugging-adb). The rest here is about an LG. If the app was on screen and Rimokon opened it (`rimokon app`, `rimokon youtube`, or a link with `rimokon open`) over another app or an HDMI input, the TV goes back to that one, as long as that was in the last 12 hours. That is best effort: if the TV didn't say what was on when the app opened, or won't reopen it, it stays at Home. Otherwise the TV shows its Home screen, as it does when you close an app with the remote. `rimokon close --home netflix` doesn't go back, so the TV stays on Home. Closing an app that runs in the background leaves what's on screen as it is, with or without `--home`. Rimokon keeps what was on before in `~/.local/state/rimokon/lg-previous.json`, readable only by you.

### Sound Share on LG

`Sound Share (Bluetooth speaker)` tells you which screen the TV is showing. A TV waiting for a phone looks the same to Rimokon as one receiving audio. The [media keys](#media-keys) stay with the computer meanwhile. `rimokon tv foreground` and `tv.app` in `rimokon status --json` keep the TV's ID, `com.webos.app.btspeakerapp`. The label and translation key are in `tv.app_name` and `tv.app_builtin`.

Use `rimokon app "Sound Share"` to open the screen on a supported LG, even if the launcher omits it. `rimokon close "Sound Share"` (also `rimokon tv close com.webos.app.btspeakerapp`) checks the screen and asks the TV to close it.

Some LGs refuse with 403. In that case Rimokon can return to HDMI only if a remote still watching that TV saw the input change directly to Sound Share in the last two minutes and the TV still lists that input as connected. With `--home` it never switches inputs. If Rimokon asks you to choose, use `rimokon input` to list the inputs, then pick the one you want. Leaving Sound Share confirms a screen change only. A phone might still be connected or reconnect later.

Rimokon uses the same screen to play [this computer's sound on the TV](#this-computers-sound-over-bluetooth).

### YouTube playback on LG

Use `rimokon youtube <url-or-id>` to play a video. If Rimokon can't reconnect to a running YouTube app, it can stop and reopen the app. If YouTube quits on its own just before that stop, Rimokon goes ahead and opens it again within the original time limit.

While the video plays, the remote of the Linux app and of the Mac app shows its title and a bar: drag the bar to go to another place. An ad has no bar. [The phone page](#from-your-phone) goes ten seconds back and forward.

If the TV shows “Who's watching?”, choose an account on the TV, or [have Rimokon choose it](#youtube-asks-whos-watching). Sound can start behind the picker. Rimokon says what it waits for, and the video plays once an account is chosen. It waits up to a minute and a half.

While a video waits, every open [phone page](#from-your-phone) says what for, and the arrows and OK there can choose the account. An AI app that uses [`rimokon mcp`](#any-mcp-app-rimokon-mcp) is told after about ten seconds, so that it can ask you to choose one. The video goes on waiting then. When you run a scene from the phone page or an AI app, and a video in it waits for an account, they say so too. `rimokon move` says what it waits for on the second TV.

It stops waiting sooner, and says why, when the TV is turned off, when YouTube is closed or another app is opened on the TV, when YouTube can't be reached, and when you send another video to that TV, or [search YouTube on it](#youtube-search-on-the-tv-lg), from the same computer. It doesn't open YouTube again over what you switched to.

### YouTube asks who's watching

On an LG, Rimokon can choose the account when YouTube asks “Who's watching?”. Add `youtube_account` to the TV in `~/.config/rimokon/config.toml`:

```toml
[tv.living]
kind = "lg"
host = "192.168.1.50"
youtube_account = 2
```

1 is the first account from the left. With `youtube_account = "guest"` Rimokon chooses *Watch as guest*. The TV must be paired with this computer (`rimokon pair`). Once Rimokon has seen the question on the TV while a video waited, `rimokon screen setup` offers to save the setting. `rimokon doctor` says what is set.

The setting works for every video that Rimokon sends to the TV's YouTube app, from the remotes, the phone page, a scene or an AI app. Before it sends the video, Rimokon takes a screenshot of the TV. Each video waits about a second for that, or up to five when the TV is busy. Only if the question is there, and YouTube says that nothing plays, it goes to the account with the arrow keys and presses OK. An LG from 2022 or later is asked what plays as well. Rimokon looks at the screen again after each key. It keeps none of these screenshots.

If Rimokon isn't sure, it presses no more keys and waits for you to choose, as it does without the setting. It says why when something plays already, when YouTube has fewer accounts, when the TV's screen saver is on, or when the TV gives no screenshot. `rimokon logs` has the reason too, for a video that you sent from a phone. A question that looks different from what Rimokon knows is left to you.

- YouTube doesn't always ask. On one LG it didn't when Rimokon had to start it. It goes on with the account that was used last then, whatever the setting says.
- Rimokon can't see the question under the TV's own screen saver. On one LG that came about two minutes after the last key. Press a key on the TV's remote to end it before you send the video.
- The number is a place in the row, not a name. Look at the row again after an account was added or removed.
- This was tried on a simulated TV. No account has been chosen on a real TV with it yet.
- Rimokon knows the question from screenshots of one LG (a C1), and another model may show it in another way. After `RIMOKON_DEBUG=1 rimokon youtube <a video>`, `rimokon logs` says if Rimokon didn't find the question.

### Searching from your computer or phone

There is no single search over every app. This is what Rimokon can search, and how:

| Search in | With | The results |
|---|---|---|
| YouTube, from here | `rimokon youtube search "query"`, or the remote's type box | In the terminal or the remote. It needs `yt-dlp` on the computer, and any TV will do, or none. An LG, a Samsung, an Android TV, a Fire TV, a Roku or a Google Cast device then plays the one you pick in its YouTube app |
| YouTube, on the TV's screen | `rimokon youtube search --on-tv "query"`, or **Search on TV** in the remote ([more](#youtube-search-on-the-tv-lg)) | In the TV's YouTube app |
| An app whose search opens the TV's own keyboard | Open its search box, then `rimokon type "query"`, or the remote's type box | In the app |
| Plex, Prime Video or Shahid on an LG | Open the app's search, then `rimokon gridtype "query"`, or the type box of the remote on Linux or on a phone. The Mac app doesn't do it | In the app |
| Your own Jellyfin, Plex or DLNA server | `rimokon library search "query"`, or the Cast window ([more](#from-jellyfin-or-plex)) | In the terminal or the window. A result plays on a TV that takes casts |

And this is which TV takes what, and how each was tried:

| TV | YouTube on the TV's screen | The TV's own keyboard (`rimokon type`) | An app's own letters (`rimokon gridtype`) |
|---|---|---|---|
| LG | Yes, tried on a real LG on 20 December 2026 | Yes, for example in its web browser. It was written for a real LG on 29 November 2026, and no trial has been written down since | Plex, tried on a real LG on 2 January 2027. Prime Video and Shahid, tried there on 29 November 2026 |
| Android TV and Google TV | No | Yes, tried in the TV's own search on Google's emulator with every change, not on a real TV | No |
| Fire TV | No | Yes, unaccented letters, digits and signs, tried on a simulator only | No |
| Roku | No | Yes, tried on a simulator only | No |
| Samsung | No | No | No |
| Chromecast and Nest displays | No | No | No |
| Other TVs with DLNA | No | No | No |
| A TV over HDMI-CEC | No | No | No |

Plex, Prime Video and Shahid draw their own letters on an LG, which take only the arrows and OK. Rimokon presses those for you, and looks at pictures of the TV's screen to see where it is. For that it has to know the place of every letter. The places it knows were measured on a real LG, where they worked in all three apps. The versions of the apps weren't written down.

- **Plex** has a new keyboard since November 2026. Rimokon knows both, and the new one worked on 2 January 2027.
- **Prime Video** and **Shahid** worked on 29 November 2026 and haven't been checked again ([#176](https://github.com/eyadsibai/rimokon/issues/176)).

Plex's and Prime Video's keyboards have only a to z and digits. Shahid's has Arabic letters too. Rimokon types a letter with an accent without it, so `Amélie` becomes `amelie`. It leaves out letters that the keyboard doesn't have, and says so.

If the letters aren't where they were, Rimokon says that the app's keyboard has changed, and types nothing. If a letter doesn't show up in Plex's or Prime Video's search box, it stops there and says so. [What to do then](troubleshooting.md#troubleshooting). `rimokon type` doesn't reach Plex's search box: the TV says that it took the text, and nothing shows up. It hasn't been tried in the other two.

### YouTube search on the TV (LG)

The remote window searches YouTube on the computer and lists the results in the remote. To see them on the TV instead, full screen, the way the TV's own search shows them, press **Shift+Enter** in the remote's type box (or its **Search on TV** button): the TV's YouTube app opens its results page for what you typed, and the remote goes back to its keys, so the arrows and Enter pick a video there. The Mac app has the same button (Shift-Return), and `rimokon web` a **Search on TV** button.

From the terminal:

```sh
rimokon youtube search --on-tv "nature documentary"
rimokon tv key DOWN ENTER
```

The second line picks a video. To keep your words out of the computer's process list, send them on stdin:

```sh
printf '%s\n' "$QUERY" | rimokon youtube search --on-tv --stdin
```

It works on LG TVs: their YouTube app takes a search link when it's launched. If YouTube wasn't open, it starts it and asks again once it's up (about ten seconds), unless you've switched to another app by then; if the TV is off and its MAC address is saved, it wakes it first. This includes an LG that reports Quick Start+ standby. Other kinds of TV say it isn't supported (exit status 2). A link isn't searched for: pasted into the remote's box, it plays (a YouTube video in the TV's YouTube app), and `--on-tv` refuses one. Without `--on-tv`, `rimokon youtube search "query"` lists the results in the terminal, one JSON line per video, with any kind of TV or none (it needs only yt-dlp).

### Screen off (LG)

`rimokon tv screen off` darkens an LG TV's panel and keeps the sound playing. While the screen is off, the TV counts as on: `rimokon status --json` says `"on": true` with `"screen_off": true`. The Omarchy panel, the Mac menu-bar app and the phone remote say *On · screen off*, and the remote on Linux says *TV on · screen off*. Their power switch stays on and turns the TV off, and the volume still works. `rimokon tv screen on` or `rimokon tv on` brings the picture back, and so do the screen row in the Omarchy panel and the Mac app and the screen button in the Omarchy remote.

### Media keys

On Linux, while something plays on the TV (an app like YouTube or Netflix is open) or is being cast, it shows up as a media player named after your TV: play/pause, next and previous on the keyboard, and your desktop's player widget (Omarchy's media widget, for one), control it. When nothing plays on the TV it disappears, so the keys go back to the laptop. Rimokon asks a TV that's on every 30 seconds, and one that's off every two minutes at least, so the player can come or go that much later than the app on the TV. After a key it asks at once. While the bar or a remote is open it goes by what they learn, and while you cast it doesn't ask.

This is `rimokon mpris`. Omarchy's bar widget runs it for you. If you leave *Media keys control the TV* on, skip the service below. On other Linux desktops, or if you turn that setting off, use the service. When [updating](install.md#coming-from-013-or-older), stop the old service first.

**From the AUR, `.deb` or `.rpm` package**, which installs the service, just enable it:

```sh
systemctl --user enable --now rimokon-mpris.service
```

(Did you install from source before? A copy left in `~/.config/systemd/user/` would run in place of the package's. Turn it off with `systemctl --user disable --now rimokon-mpris.service`, and save any changes you made to it. Then remove it and turn on the package's: `rm -f ~/.config/systemd/user/rimokon-mpris.service && systemctl --user daemon-reload && systemctl --user enable --now rimokon-mpris.service`.)

**From a source checkout**, copy it in first:

```sh
mkdir -p ~/.config/systemd/user
cp ~/dev/rimokon/examples/systemd/rimokon-mpris.service ~/.config/systemd/user/
systemctl --user daemon-reload && systemctl --user enable --now rimokon-mpris.service
```

For an app on the TV, the player's state follows the keys you press: Rimokon doesn't ask the TV whether it plays. Casting reports the real position, and seeking works.

### Pause the TV during a call

On Linux, Rimokon can pause the TV while this computer is on a call, and have it play on afterwards. It's off until you write this into `~/.config/rimokon/config.toml`:

```toml
[calls]
pause = true
```

The [media keys](#media-keys) do it, so `rimokon mpris` has to run on that computer. It notices a change of these settings within about 10 seconds. It also needs `pactl`, which most desktops have. `rimokon doctor` says whether it's on, whether both are there, and which apps would count right now.

- **A call** is an app that uses the microphone for more than two seconds. It's over when no app has used it for four seconds. Rimokon doesn't listen to the microphone: it only asks the sound server which apps use it.
- **What pauses** is what the media keys go to: what Rimokon casts, or else the app on the TV's screen. Nothing happens when it doesn't play, or when the TV doesn't say whether it does.
- **It plays on** only if it's the same video, still paused at the same place. What you do with it during the call counts: press Play, Pause or Stop with the media keys or another remote, or choose something else, and Rimokon leaves it to you. One thing it can't see is a Pause from the TV's own remote or from another computer while the TV is paused already.
- **If the TV doesn't take the Play** at the end, Rimokon doesn't try again. [The log](#the-log) says so.
- **Left alone** are a [presentation](#present-photos-a-pdf-or-slides), and this computer's own sound or screen on the TV. If the computer slept during the call, the TV stays paused.

What Rimokon casts pauses on any TV, and on [Sonos speakers](#one-song-on-several-speakers). What the TV's own apps play pauses where the TV says whether they do:

| TV | Its own apps |
|---|---|
| LG | From webOS 7 (2022) on, every app that plays video or music. On an older one, only YouTube |
| Android TV | Most apps, with [network debugging](#android-tv-network-debugging-adb) on |
| Fire TV | Most apps |
| Roku | The channels that use the Roku's own player. Some say nothing, and stay as they are |
| Chromecast | Whatever is cast to it, from a phone too |
| Samsung | Only YouTube |
| Other TVs with DLNA | None, but what another app sends to the TV's player pauses, from a phone for example |
| HDMI-CEC | None: the TV doesn't say whether an app plays |

On an older LG and on a Samsung, Rimokon hears it from YouTube, over the internet, and the TV may show for a moment that this computer has linked to it.

Every app that uses the microphone counts as a call, except those for dictation, sound settings and recording. To choose yourself:

```toml
[calls]
pause = true
only = ["zoom", "firefox"]
ignore = ["discord"]
```

With `only`, no other app counts. An app in `ignore` never counts, also when `only` names it. For a call in a browser, name the browser. [All the names](configuration.md#calls-on-this-computer).

This was tried with simulated TVs and a stand-in for `pactl`, and not yet with a real TV. [How to try it on yours](testing-on-a-real-tv.md#a-call-on-this-computer).

### Home Assistant

`rimokon mqtt` connects to your broker. It publishes discovery records for
Home Assistant and observes only the devices you choose. It runs until you
press Ctrl-C. Other commands work with the bridge stopped.

1. Set up each TV or speaker first. Save it by name with a fixed address and
   finish pairing. A speaker on its own works too.
2. In Home Assistant, enable MQTT discovery with the standard `homeassistant`
   prefix. Use a trusted broker. Give Rimokon its own account. Someone who
   can publish commands can control the exported devices.
3. Beside `config.toml`, create `mqtt.json` with mode 600. Replace these
   examples with your broker login and exact saved names. Keep the login
   out of command arguments. For just one speaker, keep only its entry.

```json
{
  "broker": "mqtts://broker.example:8883",
  "username": "bridge-user",
  "password": "replace-in-the-private-file",
  "export": [
    {"kind": "tv", "name": "den", "apps": ["Netflix"]},
    {"kind": "speaker", "name": "bar"},
    {"kind": "scene", "name": "movie", "tv": "den"}
  ]
}
```

4. Run `rimokon mqtt review`. This checks the names and saves approval
   locally, without connecting. Check the printed list. Run `rimokon mqtt`
   and look for the devices under the MQTT integration. To test, change
   a speaker level and check its observed state. To stop, press Ctrl-C.

**Broker security.** Use `mqtts://` with a certificate valid for your
broker’s name. If it has its own certificate authority, add
`"ca_file": "broker-ca.pem"`. Rimokon looks for a relative path beside
`mqtt.json` and uses the certificates in that file to verify the broker.

For a broker such as the Mosquitto add-on on a private home network, use
`"broker": "mqtt://homeassistant.local:1883"` and `"plaintext": true`
only if you accept sending your login and commands unencrypted. Rimokon
checks the address at each connection. It accepts a private, link-local or
loopback address, or a `.local` name that resolves to one. The older
`"local_plaintext": true` option remains limited to loopback. Choose only
one option. Rimokon opens no MQTT listener.

The bridge prints the names it shares when it connects. If it cannot
connect it reports each change in the reason while it retries. A refused
command names the device and control. Logs omit the login and command
value. `TV not woken: discovery is off` means that you
[turned discovery off](configuration.md#discovery-debugging-and-proxies), which
holds back wake packets too.

**What gets shared.** Discovery includes names and the allowed options.
Rimokon sends observed state on changes, checking about every 30 seconds
and after a command. Each device is read in parallel, so an unanswered
poll on one TV leaves other controls usable. Missing readings become
unavailable. Depending on the driver, controls include power, volume,
mute, approved apps and speaker transport. A linked speaker has its own audio controls when you export it.
A receiver reports its native dB level without a percentage slider.
Rimokon casts expose playback and timing, with pause, resume and stop tied
to the observed movie. Titles, file names, links and device addresses stay
out of the published state.

**Turning a sleeping TV on.** When a local TV stops answering, its power
switch stays available as **Off** if the driver supports Wake-on-LAN and
the TV has a saved wake address. A network fault can look the same as
sleep. Switch it on to request a wake. Rimokon waits for an actual reading
before showing **On**. It looks every three seconds for that, for up to a
minute. Its other missing readings stay unavailable.
Without a saved wake address, or on a remote route, silence leaves the
power switch unavailable too. Only this switch and `on` in a scene send a
wake packet: polling never does, nor does any other control.

Apps are an exact list. Omit `apps` for read-only app status. When a
different app is open, the selector shows an unknown current app and still
lets you choose an approved one.

An exported scene starts on the TV you name. Share each TV and speaker
it addresses, including those in nested scenes. Review the local files
before enabling a scene. For example, `on`, `wait-tv 40` and `show movie`
wake the set, wait up to 40 seconds, then open the saved title or its app.
If you change the title behind that name, review the scene again.

The complete list is `on`, `off`, `wait-tv` (up to 60 seconds), absolute
`vol` or `volume` (0–100), `mute`, `unmute`, `play`, `pause`, `stop`,
`app` with a known app name, `show` with a saved name, and `scene` with
another reviewed scene's name. Select a TV with `-t` or a speaker with
`-s`, using the exact exported name. Playback depends on the driver.
The broker can only start the scene. It cannot supply words for a step.
Other commands are refused, including messages, typing, raw keys, links,
casting files, relative volume and changes to settings or saved shows.
Review points to the line that needs work. A scene can stop partway.

Use QoS 0 with retain off and the current
command topic from discovery. Command topics change after reconnect. A
lost reply does not mean it is safe to repeat a scene.

Each TV or speaker handles one command at a time. A long scene reserves
the devices it uses. Other rooms still respond. Up to eight presses can
wait per target, in order. A new volume replaces an older waiting level.
If the queue fills, Rimokon drops the oldest waiting press and reports
the overflow without logging the value. A press expires after three
seconds or when the broker disconnects. An action already underway can
finish through a reconnect. Rimokon checks the device before showing its
state again. Stopping the service also stops running actions.

**Access.** Grant the bridge write access to its own discovery records
(`homeassistant/COMPONENT/INSTALLATION_…/config`), availability and state
under `rimokon/INSTALLATION/`. Give it read access to `homeassistant/status`
and its own command topics. Give Home Assistant the reverse rights. Find
the installation ID in the private `mqtt/discovery.json` in Rimokon's
state directory after review. Limit command writers to the trusted
controller. A broker forwards a live publication to current subscribers
even when its sender also requests retention. Never retain a command.

**Change or remove.** Stop the bridge before editing. If a device is
removed, renamed or paired again while the bridge runs, Rimokon withdraws
its controls and state when it detects the change. The other rooms keep
working on that connection. Before reconnecting, correct the export list,
run `rimokon mqtt review` again and restart. Review changed scenes too.
An upgrade keeps sharing the fields you approved that still match.
A new control or a change to a range or list of options stays out until
you run `rimokon mqtt review` again and restart. The bridge lists those
fields when it connects. The next connection clears obsolete records.
To delete your retained records, stop the bridge and run
`rimokon mqtt withdraw` with the old
broker and credentials before moving to another broker or deleting the
state folder. It clears only this installation's retained records. If it
fails, keep the credentials and retry. Stopping alone marks it offline.

**Optional Linux user service.** After review, `rimokon mqtt install` writes
`$XDG_CONFIG_HOME/systemd/user/rimokon-mqtt.service` (normally under
`~/.config/systemd/user`). To start it on login, run
`systemctl --user daemon-reload` and
`systemctl --user enable --now rimokon-mqtt.service`. To remove it, run
`systemctl --user disable --now rimokon-mqtt.service`, withdraw if wanted,
then run `rimokon mqtt remove` and `systemctl --user daemon-reload`. Rimokon
leaves an edited unit in place.

### Casting web links

For web links, Rimokon uses the cookies yt-dlp supplies for each selected stream. Each cookie stays within the original media host and port, subject to its domain, path, expiry and HTTPS restrictions. The usual HTTP-to-HTTPS upgrade on standard ports is allowed. A site's page host or another CDN host cannot receive these cookies just because it belongs to the link. This also applies to redirects and HLS entries. If segments on a different host require the same cookie, playback will still fail. Rimokon keeps the cookies in the private relay, off ffmpeg's command line, the cast status and logs.

When yt-dlp's usual choice is segmented DASH, Rimokon asks once for the best available file or HLS format using the same codec preferences and resolution limits. It uses the alternative only when yt-dlp confirms the same video ID and extractor. Rimokon reports a known reduction in resolution or frame rate, or a change from HDR to SDR, during preparation and in the log. If yt-dlp still finds only segmented DASH or its second answer identifies different media, Rimokon reports that it cannot play the link.

### From a DLNA media server

A NAS or router can share videos through UPnP ContentDirectory without Jellyfin or Plex. The server stores the files. The TV plays them. Run the search on the same network as the server. Skip discovery if you know the device description URL.

```sh
rimokon library discover dlna
rimokon library add dlna http://<server>:8200/description.xml --name nas
rimokon library browse --library nas --json
rimokon library search --library nas "Arrival" --json
```

Use the description address from the first command. Registration saves the server's device identity. In the Cast window choose **nas**. Open a folder to list its children. The folder action plays its immediate videos. The arrows go up or turn the page. Type a title to search across the server.

On the command line, use the exact `id` of a container to browse it and the `src` of a video to play it. The example IDs stand for the ones from your listing. They contain no file address. For another page use `--offset` with the returned `next_offset` until it is null. A page holds 50 entries by default and at most 200.

```sh
rimokon library browse --library nas --container '<folder-id>' --limit 25 --json
rimokon cast play 'library:nas:<video-id>'
rimokon cast add 'library:nas:<video-id>'
rimokon cast play --folder 'library:nas:<video-id>'
```

The last command plays that video and its playable siblings after it in server order. To start at the beginning of a folder, give `--folder` the container ID prefixed with `library:`. Subtitles come from text resources attached to the video. The queue and resume position use the opaque video ID. At playback Rimokon checks the server identity and asks for the video again. If another server takes over, find the item again. Library playback targets one TV at a time.

DLNA has no reliable date for `library recent`. For a title search Rimokon tries the server's search when available. Otherwise it walks folders within 20 seconds, 80 pages and 2,000 objects. If that budget runs out, browse a specific folder. A managed URL without `server` can be browsed. Save the verified UDN from `rimokon library discover dlna --json` in the library's `server` field to enable playback.

Use an unauthenticated server on a trusted private network. The description, control service, video and subtitles must have the same scheme, host and port. Redirects, cross-port resources and playlists are refused. If no videos appear, check whether the server uses a second port for media. Rimokon can give the TV a plain, query-free MP4 on a private numeric HTTP address. This trusts the server to send the file to the TV. For other resources or when you request `--transcode`, keep the computer on and install FFmpeg. Its local relay checks every upstream request. Playback has been tested only against simulators.

### From Jellyfin or Plex

Rimokon casts from a Jellyfin or Plex server as well as from your own files. Set the server up once, replacing `<server>` with your server's address and adjusting the scheme or port if needed. There are two ways to sign in to Jellyfin. With your user and password, which Rimokon asks for:

```sh
rimokon library add jellyfin http://<server>:8096
```

Or with a Jellyfin API key (Dashboard > API Keys):

```sh
rimokon library add jellyfin http://<server>:8096 --api-key
```

For Plex, sign in with a code. [Your Plex account](#your-plex-account) has the rest:

```sh
rimokon plex login
```

- **Jellyfin**: the password is typed without echo, sent to the server only, and never saved. Rimokon keeps the token the server hands back. Each password sign-in has its own device identity, so adding another library keeps your earlier sign-ins working. With `--api-key`, add `--user NAME` to see that user's resume points.
- **Plex without that sign-in**: `rimokon library add plex http://<server>:32400` asks for a Plex token instead. In Plex Web, open any movie, pick *Get Info* from its `...` menu, then *View XML*: the address that opens ends in `X-Plex-Token=...`, and that's the token ([Plex's own guide](https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/)). Plex calls a token found this way temporary: if the library stops answering (*refused Rimokon's sign-in*), run `rimokon library add plex http://<server>:32400` again with a fresh one. To revoke it, sign the device out under *Authorized Devices* on plex.tv.
- `--name NAME` names the library (it defaults to `jellyfin` or `plex`), so you can add more than one. `rimokon library list` shows them, `rimokon library remove NAME` forgets one and its token. Rimokon tries to end a password sign-in when no other library uses that token. Replacing a library does the same once its new sign-in has been saved. Rimokon says so if it cannot sign the old session out. API keys stay yours to revoke.

`rimokon library search arrival` finds movies and episodes (a show brings its episodes), and `rimokon library recent` lists what was added last. `rimokon library continue` lists what you were watching and didn't finish, with the place where each was stopped (`--json` adds `watched`, when that was). The Cast windows show those first, before what was added last.

Copy the whole ID from the first column, including the library name, to replace `<id>`:

```sh
rimokon cast --library <id>
```

To play an episode and the rest of its season, replace `<id>` with that episode's whole ID:

```sh
rimokon cast --folder --library <id>
```

`--json` gives each item's `id`, `src` (what `rimokon cast` and `rimokon cast play` take: `library:<name>:<id>`), `title`, `year`, `show`, `season`, `episode`, `duration`, `position` (where you stopped), `subtitles`, `thumb` (a thumbnail Rimokon saved in `~/.cache/rimokon/thumbs`), `added` (when it was added to the server, in Unix seconds) and `stream` (the server's direct-play address, without the token). A query that starts with `-` goes after `--`: `rimokon library search -- -30-`. With `--stdin`, the query is the first line of stdin instead, kept out of the process list (the Linux caster and the Mac app search that way).

From Jellyfin, when the TV can play the file as it is, it fetches it from the server itself, so seeking is as quick as with a file of your own. Everything from Plex comes through this computer, so that no TV gets the key to your Plex server. So does anything else, and anything from an `https://` server (TVs' players rarely speak HTTPS) or one added as `localhost`, and it is converted as for a link where the TV needs that. External subtitles come along. Playing an item again resumes where it was stopped last, in Rimokon or on the server, whichever is later. (Rimokon doesn't report your position back to the server, so your Plex or Jellyfin app doesn't know where a cast was stopped.) In the Cast window on Linux and the Mac, the switch above the search box picks *This computer* or a library (`l` on Linux), and the search goes to the server. If the caster was running when you updated Rimokon to a version with libraries, run `rimokon cast quit` once, so the new one takes over.

### Your Plex account

Sign in once. Rimokon then knows the Plex servers that your account reaches, also those that somebody else shares with you, and what you were watching. All of this has been tried on simulators only so far.

```sh
rimokon plex login
```

It shows a code of four characters. Open https://plex.tv/link on your phone or computer, sign in to Plex there, and type the code. You never type a password into Rimokon. If you have one server, Rimokon adds it at once. If there are several, it lists them, and you pick the one to cast from:

```sh
rimokon plex servers
rimokon plex use attic
```

The server is now a library like any other: search it with `rimokon library search`, or pick it in the Cast window. `--name NAME` gives it another name, and a second `rimokon plex use` adds another server. When the server gets a new address, or you're away from home, Rimokon asks plex.tv where it is now.

#### Go on with what you were watching

```sh
rimokon plex continue
rimokon plex resume bedroom 1
```

The first command lists what you were watching, the last one first, and where each was stopped. An episode that comes next is in it too, before you begin it. The second one goes on with number 1 on the bedroom TV, from that second. Without a number it asks which one. Rimokon casts the film from the server, so this computer has to stay on until it ends. A TV that takes no video from Rimokon, such as a Roku or a Fire TV, gets its Plex app opened instead. Rimokon says that it only opened the app, and you find the film in the app's own list.

#### The Plex app on a TV

Rimokon can ask the Plex app on a TV what it plays, and tell it to play something. Say once which app is on which TV. Open Plex on the TV first, and best play something, so that you can recognise it:

```sh
rimokon plex bind living
```

It shows the app that answers there and what it plays, and asks if that's the one. From then on:

- `rimokon -t =living move =bedroom` takes a film along to the Plex app of another TV, at the same second. Tie both TVs for that. [Move playback to another TV](#move-playback-to-another-tv) says what happens when something goes wrong.
- `rimokon plex titles living on` shows the title and the place of what Plex plays on that TV, in `rimokon status`, in the bar and on the phone page. The Mac app shows the title. It's off until you turn it on, as others who use your remotes see it too. `off` turns it off again.

`rimokon plex unbind living` has Rimokon leave that app alone again.

Not every Plex app lets others control it. Some have a setting for that, called *Advertise as player*, and some don't have it at all. Rimokon goes by what Plex has published about this, which is from 2015, and it hasn't been tried on a real TV yet. If `rimokon plex bind` finds no app although Plex is open, use `rimokon plex resume` to go on watching on another TV.

What you can expect from each kind of TV:

| TV | `rimokon plex resume` | With a Plex app that lets Rimokon control it |
|---|---|---|
| LG, Samsung, Android TV | The film plays there, cast from your server | A film moves from the app and to it, and the status has the title and the place |
| Roku, Fire TV | Only Plex opens there | A film moves from the app and to it, and the status has the title and the place |
| Google Cast, DLNA | The film plays there, cast from your server | A film moves there as a cast |
| HDMI-CEC only | Nothing: no video can be sent there | Nothing |

A Fire TV, and an Android TV with [network debugging](#android-tv-network-debugging-adb), say by themselves what plays, in Plex too.

#### What Plex learns, and signing out

Signing in sends plex.tv a public key and an ID that Rimokon makes for this, and that it is Rimokon, in which version, on Linux or a Mac. It sends no name of yours and no name of your computer. Your account then lists Rimokon as a device. While you're signed in, Rimokon asks plex.tv for the list of your servers when you run `rimokon plex servers` or `rimokon plex use`, when it ties an app to a TV and when a server isn't where it was, and it renews its sign-in about once a week when you use it. Lists and films come straight from your server, or through Plex's relay when there's no other way to it. `rimokon status`, which the bar and the phone page ask all the time, and `rimokon doctor` never ask plex.tv.

The sign-in and the keys of your servers stay in `~/.config/rimokon/keys/`. They're never printed, never in a log or on a command line, and no TV gets them.

```sh
rimokon plex logout
```

This deletes them from this computer. The servers that came with them go too, and Rimokon forgets which Plex app is on which TV. Plex offers a program no way to take itself off your account, so do that yourself: in Plex Web, open *Settings*, then *Authorized Devices*, and remove Rimokon.

### From your phone

`rimokon web` turns any phone or tablet on your Wi-Fi into a remote, with nothing to install: power, the TV switcher, volume, scenes, the D-pad, play and pause, the app buttons, typing on the TV, YouTube search, links to play (a YouTube video in the TV's YouTube app, any other link cast), what's casting, **Move to…** to [go on watching on another TV](#move-playback-to-another-tv), and the sleep timer, if one runs (with a button to cancel it). It prints a private link (and a QR code, if `qrencode` is installed); open it on the phone and add the page to the home screen. Ctrl+C stops it.

After an update, run `rimokon web` again. [Moving your settings](install.md#coming-from-013-or-older) keeps the key for your phone. A [guest's link](#a-link-for-a-guest) ends when the server stops. Give your guest a fresh one.

<p align="center">
  <img src="../assets/web-remote.png" width="260" alt="Rimokon's remote on a phone, in pale green: the TV's name and power, round arrow keys, the speaker's volume, the playback keys, what's casting, and scenes">
</p>

With YouTube open, tap **Search YouTube** in the playback row to focus the search box. On an LG or a Roku that shows one of its inputs, tap **Inputs** and pick another by the name the TV gives it. Rimokon asks for the list when you open it. A change of TV or app closes the picker. If the TV can't identify the app or input, the usual playback keys stay in place.

When you have only a speaker, the phone shows the level and mute controls the speaker reports. With a Sonos, you can also play or pause. **Group** shows who [plays along with it](#speakers-that-play-together), when you've set up another speaker that could. Paste a link to hear its sound there. With more than one Sonos speaker set up, [you choose which ones](#one-song-on-several-speakers). A speaker linked to a TV keeps the volume controls while playback stays on the TV.

While YouTube plays on an LG, a card under the keys says the video's title, its channel and where it is. Two buttons in it go ten seconds back and forward. The page opens one connection to the TV for that, the one your key presses use, and YouTube shows a notice of it on the TV. An Android TV says what plays, in any app, once [network debugging](#android-tv-network-debugging-adb) is on. A Fire TV does too.

A cast has its own card there, with ten seconds back and forward beside its bar. With more than one video in the queue, the last button opens the list: tap a video to play it. If a video couldn't play, the card says why, with a button to try again, and stays until the next cast starts. In a broadcast it names the TV. For a cast on speakers it names them, and has buttons to make all of them quieter or louder. The cards, the sleep timer and **Move to…** come and go below the arrows, the volume and the playback keys, which stay where your thumb expects them.

- Only the link opens it: it carries a key, kept in `~/.local/state/rimokon/web-token`. `rimokon web --new-token` makes a new one and signs every phone out, even while `rimokon web` is already running in another terminal: the running server takes the new key on the next request, and the command prints the new link. Open it and add the page to the home screen again.
- It listens on this machine's address on your network, port 8770 (`--port` to change it, `--host` for another address; with `--host 0.0.0.0` it listens on every network and the link uses this machine's address on yours). If ufw is on, allow your network, e.g. `sudo ufw allow from <subnet> to any port 8770 proto tcp` with your actual network subnet. On a Mac, allow `rimokon`'s incoming connections when macOS asks.
- `rimokon -t bedroom web` keeps the page on one TV; otherwise it follows the current TV and can switch.
- Keep your finger on an arrow to [move through a long list](#holding-a-remote-key).
- On a phone in Arabic, its messages are in Arabic: why the TV can't be controlled, or what a video waits for. The names of its buttons are in English. The [large buttons](#large-buttons) come in both languages.
- Typing and YouTube search need an LG, an Android TV, a Fire TV or a Roku; **Search on TV**, which shows the results on the TV itself, an LG TV. A TV over HDMI-CEC gets the D-pad, power, volume and play/pause, without the app buttons. A TV for casting only has no power button and no arrows: a Google Cast device has volume, play and pause, and a DLNA TV just its volume. What you cast to either has its own buttons.

#### Large buttons

The page has a second layout, for someone who doesn't see well, or for a dark room. It has power, the volume and mute, the arrows and OK, Back, Home, Play and Pause, and up to four of your apps. Every button says what it does, in large words with strong contrast, in English or Arabic.

**Large buttons**, at the bottom of the page, changes to it, and **All buttons** goes back. The phone remembers the choice. To set it up on someone else's phone, run:

```sh
rimokon web --simple
```

The link it prints opens that layout, and so does a home-screen app made from it. It works for [a guest's link](#a-link-for-a-guest) too.

- The words grow with the phone's text size. When they get too large for three buttons side by side, the buttons take more lines. An iPhone with iOS 15 or older can't do that: its buttons stay side by side, and the words grow less.
- If the phone asks for more contrast, the page is black and white. Only the power button and the messages keep their colours.
- It shows the buttons that the TV takes. A TV for casting only has no power button and no arrows, and a speaker on its own has just its volume and playback.
- The Arabic layout has everything that the page says by itself in Arabic. What a TV or the computer reports, such as an error, stays in English.

#### A link for a guest

A guest can have a remote of their own that ends by itself. Leave `rimokon web` running, and in a second terminal on the same computer:

```sh
rimokon web --guest --tv living --expires 3h --max-vol 40
```

It prints the guest's link, once. With `--simple` too, the link opens [the large buttons](#large-buttons). `rimokon web --guest-list` shows the links there are, by ID, and `rimokon web --guest-revoke ID` ends one now.

The guest gets the arrows, OK and Back, play, pause, stop, rewind and fast-forward, and the volume and mute of that one TV, up to the limit you set. Nothing else: no power, other TVs or speakers, apps, inputs, scenes, typing, search, casting or settings.

- **It ends** at its time, when you end it, when `rimokon web` stops or gets a `--new-token`, and when the TV's settings or pairing change. A page that's still open stops working too. Only a new address for the TV doesn't end it, if its MAC address was in the settings when you made the link.
- **The limit is for the guest's own presses.** A guest can't unmute a TV that's above it either. You can still turn the TV up yourself, and [quiet hours](configuration.md#volume-limits) count as well. A TV that doesn't say how loud it is can't be turned up by a guest; one that never does can only be turned down, and not muted. A Fire TV set with Fire OS 6 or 14 can't be turned up by a guest. An Android TV stops a little below the limit, [as it does in quiet hours](configuration.md#volume-limits).
- **It's the TV's own sound**, even when a speaker is linked to the TV.
- **The TV needs an IP address in its settings,** and its pairing. A Google Cast or DLNA TV needs its MAC address there instead, and an Android TV both. `rimokon setup` saves them. A TV over HDMI-CEC can't have a guest.
- **With the arrows, a guest can go wherever the TV's own menus lead.** Use the TV's own locks for what they shouldn't open.
- Anyone who has the link can use it until it ends, and like the rest of `rimokon web` it's plain HTTP, for a network you trust. If you started `rimokon web` with `--host` or `--port`, give these commands the same.

The [design of the remotes](design/remote-controls.md#try-the-design) has an [example of the phone remote](https://rimokon.dev/remote-study.html?platform=phone) with sample devices. It works without your private link.

### From the browser

The **Send to TV** extension, for Firefox and Chrome (and Edge, Brave and other Chromium browsers), sends the page you're on to the TV in a click: a YouTube video, any site yt-dlp plays, or a plain video file. Its button picks the TV and plays now or adds to the queue, and on a YouTube video it can start where you are. Right-click a link or a video for **Send to TV** or **Add to the TV's queue**.

It goes through `rimokon web`, so that must be running, on this computer or another one on the Wi-Fi:

1. Load the extension from the repo's [`extension`](../extension/README.md) folder (it isn't in the add-on stores yet): in Chrome, `chrome://extensions`, **Developer mode**, **Load unpacked**; in Firefox, `about:debugging`, **Load Temporary Add-on**, `extension/manifest.json`.
2. Run `rimokon web` and paste the link it prints into the extension's options page. It checks the link and lists your TVs.

When `rimokon web` isn't running, the extension says so (*start it with `rimokon web`*); after `rimokon web --new-token` it says the pairing was rejected, and you paste the new link. The key stays in the browser's extension storage and goes only to the `rimokon web` you paired, in a header; the page's link goes in the request's body, and `rimokon web` hands it to `cast` on stdin, never on a command line. The extension asks for no access to your sites: only to the tab you click it on, when you click.

**The bookmarklet**, for a browser without the extension: after pairing, the options page shows a **Send to TV** link to drag to the bookmarks bar. Clicking it opens a small window from `rimokon web` with the page and the same choices. It carries no key: open `rimokon web`'s link once in that browser, which signs it in as it does a phone.

Scripts can use the same endpoint, `POST /cast` with the key in the `X-Rimokon-Token` header and a JSON body `{"url": ..., "mode": "now"|"queue", "tv": NAME, "start": SECONDS}` (or `"all": true` instead of `tv`: every TV at once); [the extension's README](../extension/README.md#the-api-it-uses) has the details. A YouTube link's own `t=` (`t=90`, `t=1m30s`) also works with `rimokon cast`: the video starts there.

### From an AI agent

Rimokon comes with an [agent skill](../skills/rimokon/SKILL.md), so you can ask an AI agent instead of typing: *"put the movie scene on"*, *"bedroom TV to 15"*, *"find the new Veritasium video and play it on the living room TV"*. The skill teaches the agent Rimokon's commands, how to see which TVs, speakers and scenes you have, and which commands to ask you about first (forgetting a TV, the firewall, the wireless screen). It doesn't give the agent anything new: it runs the same `rimokon` commands you would, on your machine.

Run `rimokon agents install`. It finds the agents you use by their config folders and installs the skill from your copy of Rimokon. It needs no download, TV or setup. You can also name just the agents you want:

```sh
rimokon agents install claude codex
rimokon agents status
rimokon agents remove claude
```

| Name | Where the skill goes |
| --- | --- |
| `claude` (Claude Code) | `~/.claude/skills/rimokon/SKILL.md` |
| `codex`, `gemini`, `opencode` (or `shared`) | One copy in `~/.agents/skills/rimokon/SKILL.md` |

**Removing the shared copy for one removes it for all three.** If you have an older copy in a tool's own folder, Rimokon points it out and leaves it alone. You may see the skill twice.

Without names, Rimokon looks for `~/.claude` and, for the shared copy, `~/.agents/skills`, `~/.codex`, `~/.gemini` or `$XDG_CONFIG_HOME/opencode` (normally `~/.config/opencode`). Naming an agent lets it create that skills folder. If your skills folder is a link to your dotfiles, the output shows the real location. A linked `rimokon` folder or `SKILL.md` stays yours.

`rimokon agents` is the same as `rimokon agents status`. After an upgrade, run `rimokon agents install` again. `rimokon doctor` flags outdated copies. Rimokon checks the file against its installation marker before updating or removing it. It leaves edited and manually installed skills in place. Move your copy aside first if you want the bundled one instead.

For Claude Desktop, Cursor and VS Code, `rimokon agents install` prints the [MCP configuration](#any-mcp-app-rimokon-mcp) with the full program path. To see a single example, run `rimokon agents install cursor` (or `claude-desktop` or `vscode`). Copy the server entry into your app's configuration yourself. Rimokon never edits the app's settings.

If you prefer the Claude Code plugin:

```text
/plugin marketplace add eyadsibai/rimokon
/plugin install rimokon@rimokon
```

For other agents that read `SKILL.md` files, `npx skills add eyadsibai/rimokon`, or copy the `skills/rimokon` folder into the agent's skills folder: it's in the repo, at `/usr/share/rimokon/skills/rimokon` from the AUR, and at `$(brew --prefix)/share/rimokon/skills/rimokon` from Homebrew. Rimokon itself has to be installed and set up (`rimokon setup`) first.

#### Show a message on an LG TV

`rimokon notify "Dinner is ready"` sends a toast to an LG TV. To send a message on stdin, replace `living` in the example with the TV's exact configured name.

```sh
printf '%s\n' "Your attention is needed" | rimokon -t living notify --stdin
```

The stdin message must be one non-blank line of up to 160 Unicode characters. Rimokon acts when the line ends, even if stdin stays open, and refuses additional input already buffered with the line. Ordinary Unicode spaces, joiners and direction marks are allowed. Control characters, line and paragraph separators, and bidi embeddings, overrides and isolates are refused. The argument form keeps its existing message text, including longer and multi-line messages. For an argument message beginning with an option, put `--` before it. Use fixed text suitable for a shared screen. Never include secrets or file contents. Stdin keeps it out of the process arguments, and Rimokon keeps notification text out of its logs.

The TV must already be paired. If it's off, in standby, has its picture off or can't be reached, the message isn't shown: the command says so, names the command that turns the TV on, and ends with exit code 3. A TV that's fully off can't be told from one that's off the network. With `--wake` the message turns the TV on (below). A TV that does not answer the power-state query can still display a message. Neither form pairs the TV, or turns it on without `--wake`. The stdin form connects only to the exact saved address, without a connection retry or discovery. The ordinary argument form uses the usual LG host resolution, including `RIMOKON_LG_HOST`, a confirmed address change and the normal connection retry. If webOS has forgotten a saved key, it may display a pairing prompt. Rimokon closes the connection without accepting it and leaves the pairing file untouched. Any other failure exits 1, and an unsupported TV kind or an inexact stdin target exits 2. The stdin form requires the exact configured TV name on the command line (`-t NAME` or `-t =NAME`).

#### Turn the TV on for a message (LG)

`rimokon notify --wake "Dinner is ready"` and `rimokon alert --wake "Dinner is ready"` turn the TV on if it's off, wait until it's ready (up to a minute), and show the message once. If only the picture is off, they turn the picture on. The TV stays on afterwards.

- It works at any hour, as `rimokon on` does. The quiet hours limit the volume, which a message doesn't change.
- The TV must be paired, and turning on needs what `rimokon on` needs: Turn on via Wi-Fi in the TV's settings, and a connection made before while the TV was on.
- If the TV doesn't turn on, the message isn't shown, and the command ends with exit code 3. If you stop the command while it waits, the message isn't shown, but the TV may still turn on.
- Put `--wake` before the message of an alert. To show the text `--wake` itself, put `--` before it.

#### Show an alert with an OK button (LG)

An alert is a small window with an OK button, low on the screen. It stays until someone presses OK, or until the time you give is over. LG decides its size and place.

```sh
rimokon alert "Dinner is ready!"
rimokon alert "العشاء جاهز"
rimokon alert --for 30s "The washing machine is done"
printf '%s\n' "Your attention is needed" | rimokon -t living alert --stdin --for 30s
```

Use the exact configured TV name for a named target. If a scene has the same name, use `-t NAME`. The ordinary form uses the configured default when no TV is named. The stdin form requires an explicit exact name. Both use the saved address and pairing key, refuse a known off screen unless you give `--wake`, and never discover or pair a TV. If the TV has forgotten its key, a pairing prompt may appear. Rimokon closes the connection without accepting it or rewriting keys. The one button only closes the window; it says OK in Arabic for Arabic text or an Arabic message locale. The message must be a non-blank line of up to 160 Unicode characters. Give `--` before a message that begins with a dash.

With `--for`, keep the command running. It closes only its own window when the time is over, and tries to if interrupted. If someone has pressed OK before that, the command still ends well. If the TV disconnects or doesn't confirm the close, the command reports that the alert may still be open. Close it on the TV. Use text suitable for everyone who can see the screen. Send the message on stdin to keep it out of the computer's process list; Rimokon doesn't log it. It works on an LG only; for any other TV the command says so. If the TV is off, has its picture off or can't be reached, the command says so and ends with exit code 3, as `rimokon notify` does. Invalid or missing exact targets and unsupported TV kinds exit 2. Other failures exit 1.

Use `rimokon -t living explain alert --stdin` to inspect the intended alert without reading its text or contacting the TV. The plan remains incomplete until pairing and the screen can be checked. What a real LG does with alerts, and what hasn't been tried yet, is in the [by-hand checks](testing-on-a-real-tv.md#lg-alerts).

#### Any MCP app: `rimokon mcp`

Apps that don't load skills, such as Claude Desktop, Cursor and VS Code, can use Rimokon through MCP instead. `rimokon mcp` is a small MCP server that the app starts itself; you don't run it. It gives the app these tools: `status`, `list_tvs`, `list_speakers`, `power_on`, `power_off`, `volume`, `open_app`, `press_key`, `type_text`, `alert`, `run_scene`, `cast`, `cast_control` (pause, resume, next, prev, stop, status), `youtube_search` and `youtube_play`. `list_tvs` and `list_speakers` take no arguments, and `cast_control` acts on the one cast queue wherever it plays; the alert tool requires an exact named LG TV. Other tools take an optional `tv`, the name of one of your TVs. Each one runs the matching `rimokon` command and checks its arguments first: only your own TVs and scenes, keys from the remote's list, volume 0 to 100, and a video file to cast that exists (or a web link). `type_text` reaches only the TV's own keyboard, and says so when that isn't open on an LG.

Turning a TV off (`power_off`) and running a scene carry MCP's hint that they change things, which apps use to decide when to ask you first; whether yours asks depends on the app and its settings. Turning the TV on, the volume and casting don't carry it. There are no tools for the wireless screen, Developer Mode, setup or the firewall.

Use the full path to `rimokon` (`command -v rimokon` prints it) when the app doesn't start from a terminal, as Claude Desktop and Cursor don't: their `PATH` may not have it.

Claude Desktop, in `claude_desktop_config.json` (Settings > Developer > Edit Config):

```json
{
  "mcpServers": {
    "rimokon": { "command": "/full/path/to/rimokon", "args": ["mcp"] }
  }
}
```

Cursor, in `~/.cursor/mcp.json` (or `.cursor/mcp.json` in a project): the same `mcpServers` block.

VS Code, in `.vscode/mcp.json`:

```json
{
  "servers": {
    "rimokon": { "type": "stdio", "command": "/full/path/to/rimokon", "args": ["mcp"] }
  }
}
```

Claude Code (the skill above does more there, but MCP works too):

```sh
claude mcp add rimokon -- rimokon mcp
```

`rimokon -t bedroom mcp` makes the bedroom TV the default for every tool. The server speaks MCP 2026-07-28, and the earlier versions that start with `initialize` (2024-11-05 to 2025-11-25).

## Everything Rimokon does

`rimokon`, `rimokon --help` and `rimokon help` show the short guide grouped by Everyday, Your TVs and speakers, and More. For full options use `rimokon help <command>` or `rimokon <command> --help` (for example, `rimokon help cast`). `rimokon help all` lists every command, and `rimokon help config` explains the TOML settings. With `--help` or `-h` after it, a command only shows its help and does nothing, `rimokon tv off --help` too. To type the text itself, put `--` before it: `rimokon tv type -- --help`.

| Area | Commands |
|---|---|
| Setting up | `rimokon setup` looks for compatible TVs and speakers on your network, then pairs and names them. If it doesn't find yours, give its address: `rimokon setup <address>`; `rimokon tvs`, `rimokon use`, `rimokon link`, `rimokon forget` |
| Checking | `rimokon version` identifies the installed build. `rimokon doctor` checks the whole setup (tools, config, pairing, each TV and speaker, casting and the firewall, the wireless screen) and says what to fix; it changes nothing |
| The remote | `rimokon on`, `off`, `vol`, `input`, `app`, `close`, `key`, `notify`, `alert`, `play`, `pause`, `stop`, `ff`, `rew`, `type` (and on LG `gridtype`, for Plex's, Prime Video's and Shahid's own letter grid), `open <url>` (the TV's browser), `pair`, `rimokon youtube`, and `rimokon remote`, a full remote in the terminal (with a mouse pointer on LG). `rimokon tv --help` lists what your TV can do. Over HDMI-CEC (Linux): power, volume, keys and `rimokon input`, which switches the TV to this computer |
| App buttons | `rimokon apps` lists your favourite apps (`apps` in config.toml) and which of them the current TV can open ([more](#app-buttons-your-favourites)); `rimokon apps --all` lists the apps on the TV (on Android TV, with network debugging) |
| Casting | `rimokon cast` plays files, folders and links with subtitles, in a queue that resumes, over DLNA or Google Cast; `rimokon cast pause`, `resume`, `next`, `prev`, `seek`, `status`, `stop` and `quit` control it (to cast a file with one of those names, write `./next`). `--to living,bedroom` or `--all` plays one video on several TVs at once ([more](#one-video-on-several-tvs)). `--speakers kitchen,bath` plays the sound on several Sonos speakers ([more](#one-song-on-several-speakers)) |
| Media servers | `rimokon library add jellyfin URL` or `rimokon library add plex URL` once, then `rimokon library search arrival`, `rimokon library recent` and `rimokon cast --library ID` ([more](#from-jellyfin-or-plex)) |
| Plex | `rimokon plex login` signs in with a code, `rimokon plex continue` lists what you were watching, and `rimokon plex resume bedroom 1` goes on with it on a TV. `rimokon plex bind`, `unbind` and `titles` are for the Plex app on a TV ([more](#your-plex-account)) |
| Sleep timer | `rimokon tv off --in 45m` turns the TV off later (`90s`, `45m`, `1h30m`, or a number of minutes), even after the terminal closes; `rimokon tv off --cancel` stops it ([more](#a-sleep-timer)) |
| Sound | `rimokon vol`, `rimokon mute`: the TV's speaker, or the speaker linked to it (Sonos, HEOS, MusicCast, or a Denon or Marantz receiver). On an LG TV, after the write is accepted, `rimokon mute` and `rimokon unmute` wait (up to 3 seconds) until the TV says it took the change, so a mute and an unmute straight after it end unmuted; when the TV doesn't say in time, they print `mute sent; the TV hasn't confirmed it yet`. Straight after a wake an LG can refuse the change for a few seconds, and Rimokon tries again; one replaced by a later mute or unmute meanwhile prints `mute superseded by a later mute/unmute` and exits 1. A command that a [volume limit](configuration.md#volume-limits) refuses doesn't stop an earlier mute |
| Seeing the TV | `rimokon shot` saves a screenshot, `rimokon peek` follows the screen in a window (LG, Fire TV, and Android TV with [network debugging](#android-tv-network-debugging-adb)) |
| Talking | `rimokon voice` has an Android or Google TV that listens hear you through this computer's microphone (Linux and Mac; [more](#talking-to-an-android-tv)) |
| What's playing | `rimokon tv playing`, `rimokon tv seek` (Fire TV, and Android TV with network debugging; on LG, YouTube's position shows in the remote). `rimokon plex titles` has `rimokon status`, the bar and the phone page say what Plex plays |
| The wireless screen | `rimokon screen extend` or `mirror`, `rimokon screen off` (Linux, and an LG or Android TV; `rimokon screen setup` checks and pairs; [setup](wireless-screen.md#the-tv-as-a-wireless-screen)) |
| This computer's sound | `rimokon cast --audio desktop` plays it on the TV over the network ([more](#cast-only-the-sound)). On Linux, `--bluetooth` after that sends it over Bluetooth instead: to an LG TV, or to the speaker or TV that you name ([more](#this-computers-sound-over-bluetooth)) |
| Scenes | `rimokon movie` runs `~/.config/rimokon/scenes/movie`; `rimokon scenes` lists them |
| Media keys | `rimokon mpris` puts the TV in your desktop's media keys and player widget (Linux). It can also [pause the TV during a call](#pause-the-tv-during-a-call) |
| Phones | `rimokon web` serves a remote page to phones and tablets on your Wi-Fi ([more](#from-your-phone)) |
| Browsers | The Send to TV extension and bookmarklet send the page you're on to the TV through `rimokon web` ([more](#from-the-browser)) |
| Omarchy | `rimokon omarchy install` adds the bar's widget, a submenu, rules for Rimokon's windows and keys for the TV to an Omarchy desktop, all of it or the parts you name; `rimokon omarchy` says what's there, and `rimokon omarchy remove` takes it away again ([more](omarchy-and-mac.md#rimokon-omarchy)) |
| AI agents | Ask Claude Code or another agent to do any of this; [the skill](#from-an-ai-agent) teaches it the commands, and `rimokon mcp` serves them to MCP apps such as Claude Desktop and Cursor |
| Windows | The [remote and caster windows on Linux](omarchy-and-mac.md#the-remote-and-the-caster-on-linux) (`rimokon remote --window`, with Quickshell or Qt 6) and the [Omarchy bar widget](omarchy-and-mac.md#on-the-omarchy-bar) that opens them, in English and Arabic, and the [Mac menu-bar app](omarchy-and-mac.md#on-a-mac-the-menu-bar-app) |

<details>
<summary>Command reference (see <code>rimokon help all</code> for every command)</summary>

```text
rimokon [-t TV] [-s SPEAKER] <command>
                               -t picks a TV and -s a speaker by name for this command
                               -t =NAME or -s =NAME requires the exact configured name
                               (or RIMOKON_TV= / RIMOKON_SPEAKER= in the environment)
rimokon <tv> <command>         the same, naming the TV first: rimokon bedroom vol 20 (the start
                               of its name does, when no other TV's starts the same: rimokon bed off)

rimokon version | --version   installed Rimokon version
rimokon setup [ip]             look for TVs and speakers on the network, pair, name and save them
rimokon setup --remote HOST --kind KIND [--name NAME]  pair a TV over a trusted private route
rimokon setup --yes [ip]       accept the LG Developer Mode renewal timer offer
rimokon settings move          give the settings, state and cache folders their new name, rimokon
rimokon tvs | speakers         what's set up (* marks the TV commands go to)
rimokon tvs [--json]           machine-readable list; rimokon speakers also accepts --json
rimokon use <tv>               make this the TV commands go to
rimokon link <speaker|none>    send the current TV's volume and mute to this speaker
rimokon forget <tv>            remove a TV, its pairing key and its sleep timer
rimokon discover [--json]      just list the TVs and speakers found on the network
rimokon adapters [--json]      list this computer's HDMI-CEC adapters (Linux)
rimokon status [--json]        TV power/app/volume + speaker volume (--json: for the bar widget)
rimokon status --all [--json]  every configured TV and speaker, without waking or pairing
rimokon doctor [--json]        check the whole setup and say what to fix (changes nothing)
rimokon on | off               turn the TV on (Wake-on-LAN where it needs it) or off
rimokon tv <args>              the remote: on, off, key, app, input, youtube, ... (rimokon tv --help)
rimokon tv off --in <time>     a sleep timer: turn the TV off in 90s, 45m, 1h30m or N minutes,
                               even after the terminal closes (a new one replaces it)
rimokon tv off --cancel        stop the TV's sleep timer
rimokon youtube <url|id>       play a YouTube video on the TV (--stdin: the link on stdin)
rimokon youtube search [--on-tv] <query>
                               search YouTube: one JSON line per video, or with --on-tv, in the
                               TV's own YouTube app, its results filling the screen to pick with
                               the arrows (LG); --stdin takes the search from stdin
rimokon apps [--json] [--refresh]
                               your favourite apps (apps in config.toml) and which of them this TV can open
rimokon apps --all [--json]    the apps on the TV (--json: [{"id", "title"}]; Android TV: with network debugging)
rimokon app [<name|id>] [--params JSON]
                               open an app on the TV (rimokon app netflix); on LG, with no name,
                               list the TV's apps
rimokon close [--home] <app>   close an app; when it was on screen, go back to what was on
                               before rimokon opened it (--home: stay on the Home screen)
rimokon input --json           list the input IDs, labels and what is connected (LG)
rimokon input --exact <id>     switch by the exact input ID (LG)
rimokon input [<n|name>]       list the TV's inputs, or switch to one (rimokon input 2: HDMI 2)
rimokon key <key>...           press remote keys: up, down, left, right, enter, back, home, ...
rimokon key --hold <duration> <key>
                               hold one key on a supported TV
rimokon voice                  talk to an Android or Google TV that listens, and press Enter when
                               you're done (on Linux it needs pw-record or arecord, on a Mac
                               the Rimokon app)
rimokon notify [--wake] <message>
                               show a toast on the TV (LG)
                               -t <tv> notify --stdin reads one line (up to 160 characters)
                               exits 3 if the TV is off or can't be reached (alert too)
                               --wake turns the TV on first, if it's off (alert too)
rimokon alert [--for <duration>] [--wake] <message>
                               a small window with an OK button, low on the screen (LG)
                               --stdin requires an explicit exact TV name
rimokon sonos <command>        Sonos control: volume [N], relative_volume N, mute [on|off],
                               playback; with soco-cli installed, any of its commands too
                               state, play, pause, stop and track also work without it, on the
                               whole group through its coordinator
rimokon picture-mode [--list | <name>]  ask for a TV picture mode (not tried yet)
rimokon sound-mode [--list | <name>]  list a speaker's sound modes, or set one (--json too)
rimokon speaker group          list who plays along with a speaker (--json too)
rimokon speaker join <speaker>  play along with another one; rimokon speaker leave ends that
rimokon vol [N|up|down]        volume: the TV's own, or the speaker linked to it
                               (Sonos, Denon/Marantz HEOS or Yamaha MusicCast)
rimokon mute | unmute          mute or unmute the TV or linked speaker
rimokon remote                 a remote in this terminal: arrows, OK, back, home, volume,
                               typing where the TV takes it, and on LG its pointer (q quits)
rimokon remote --window [--toggle]
                               the remote in a window of its own (Linux, with Quickshell or Qt 6);
                               --toggle closes it when it's open, and --window --check says
                               whether it can open here; with -s NAME it's for a speaker
rimokon pipe                   one connection driven from stdin, for the bar widget: keys,
                               pointer and text in, what changes on the TV out as JSON lines
rimokon cast <file|dir|url>... play videos on the TV, with subtitles, in a queue that resumes
                               (--stdin: one a line on stdin, kept out of rimokon's and cast's
                               command lines; ffprobe and ffmpeg still get a file's path)
rimokon cast --library <id>... play from a Jellyfin or Plex library (ids from rimokon library)
rimokon cast <file|url> --to A,B | --all
                               one video on several TVs at once, or on every TV, of any make;
                               pause, seek, stop then go to all of them, and resync lines them up
rimokon cast --speakers A,B <file|dir|url>...
                               only the sound, on several Sonos speakers at once
                               (--all-speakers: on all of them)
rimokon cast vol [0-100|up|down]
                               how loud the speakers of a cast are
rimokon cast speakers A,B      what a cast there would change in their groups, without changing it
rimokon seek <secs|M:SS|H:MM:SS>
                               jump to a point in what's being cast
rimokon videos                 recent videos to cast, as JSON (for the bar widget)
rimokon cast --window          the caster window: library, queue, links (Linux, with
                               Quickshell or Qt 6)
rimokon gui                    the caster window too
rimokon library add <jellyfin|plex> <url>
                               set up a Jellyfin or Plex server to cast from (signs in once)
rimokon library search <query> [--json]
                               find movies and episodes there, to play with rimokon cast --library
rimokon library recent [--json]  what was added last; rimokon library list, remove <name>
rimokon library continue [--json]  what you were watching on Plex and Jellyfin
rimokon plex login             sign in to your Plex account with a code; no password is typed here
rimokon plex servers           the servers it reaches; rimokon plex use <server>, logout
rimokon plex continue          what you were watching, and where each was stopped
rimokon plex resume [TV] [N]   go on with one of them on a TV, at that second
rimokon plex bind [TV]         say which Plex app is on a TV, for rimokon move and the title in status
rimokon screen [on|off|toggle|extend|mirror|audio|headless|status|pair]
                               an LG or Android TV as a wireless 4K extra screen, or mirroring
                               this one (Sunshine + Moonlight)
rimokon headless [on|off|toggle]
                               toggle just the virtual Hyprland `TV` monitor
rimokon devmode [renew|status|fetch|set <tok>|gui]
                               LG Developer Mode session renewal & webOS Dev Manager
rimokon devmode install moonlight
                               install verified Moonlight over LG Developer Mode SSH
rimokon wait-tv [secs]         wait until the TV answers (default 40s)
rimokon firewall [remove]      let the TV reach this machine for casting (asks for sudo)
                               and for the wireless screen, once it has been used
rimokon firewall --speakers A,B [remove]
                               let speakers fetch what's cast to them (--all-speakers: all of them)
rimokon <scene>                run ~/.config/rimokon/scenes/<scene> (one rimokon command per line)
rimokon scenes                 list scenes
rimokon mpris                  on Linux, show TV playback and casting as a media player (MPRIS), so
                               media keys and the desktop's player widget control the TV
rimokon palette               search rooms, apps, shows and scenes on Linux (Quickshell or Qt 6)
rimokon palette --json        list local choices without connecting to a device
rimokon palette --run ID [--confirm]
                              recheck a choice and run it; confirm multiple targets
rimokon menu [install|remove]  add a TV submenu to the Omarchy menu (Super+Space)
rimokon omarchy [status [widget] [menu] [windows] [keys]]
                               what Rimokon added to an Omarchy desktop, and what's out of date
                               (then it exits 1)
rimokon omarchy install|remove [widget] [menu] [windows] [keys]
                               add all of it or these parts, or take them away; it asks first
                               (--yes: without asking; install --print: only say what it would do)
rimokon web [--port N] [--host ADDR] [--new-token]
                               a remote for phones and tablets on your network: prints a
                               private link (and a QR code with qrencode); Ctrl+C stops it
                               (--simple: the link to its layout with a few large buttons)
rimokon web --guest --tv NAME --expires 3h --max-vol 40
                               a link for a guest: one TV, until then, no louder than that
                               (--simple: to the layout with a few large buttons)
rimokon web --guest-list | --guest-revoke ID
                               the guest links there are; end one now
rimokon help <command>         details and options for one command
rimokon help all               every command, including advanced ones
rimokon help config            the config file
rimokon volume [N|up|down]     alias for rimokon vol
rimokon log COMPONENT LEVEL [--stdin|MESSAGE...]
                               write a log line for external components
rimokon --complete tvs|speakers|libraries|help
                               list candidates for shell completion
rimokon --widget-status        status for the desktop widget
rimokon --sleep-timer status [--json]
                               internal sleep-timer worker interface
rimokon mcp                    an MCP server on stdin/stdout, so AI apps (Claude Desktop,
                               Cursor, VS Code, ...) can control the TV; the app starts it
```

</details>

## In scripts

Each command ends with an exit code that says what became of it:

| Code | What it means |
|---|---|
| 0 | It's done |
| 1 | It was tried, and it failed: the TV is off or refuses, a server doesn't answer, a file isn't there |
| 2 | The command itself is the mistake (a wrong word, option, number or name), or that kind of TV or speaker can't do it at all. Trying again doesn't help |
| 3 | From `rimokon notify`, `rimokon alert` and `rimokon message`: the TV is off, so nobody saw the message. From `rimokon cast` for speakers: [their groups would change](#one-song-on-several-speakers), and nobody is there to say yes |
| 4 or 5 | Only from a command with `--window`, and `rimokon palette`: there's no window to open, as neither Quickshell nor Qt 6's `qml` command is installed (4), or as this install has no windows (5) |
| 130 | You stopped it with Ctrl+C. Another signal gives 128 plus its number, as in a shell |

What you asked for goes to the standard output. What went wrong goes to the standard error, and starts with `rimokon:`. `rimokon vol` prints the level and nothing else, so a script can put it back:

```sh
before=$(rimokon vol)
rimokon vol 8
rimokon notify "Dinner is ready"
rimokon vol "$before"
```

`rimokon status` ends with 0 also when the TV doesn't answer. What it couldn't read is on the standard error. A Roku never says how loud it is, so `rimokon vol` alone ends with 2 there.

An Android TV and a receiver over HDMI-CEC have only volume keys, which may go further than 1 each. There `rimokon vol 30` also prints the level that it got to. An Android TV ends at 30 or at the nearest level below it that its keys reach.

`rimokon status --json`, `rimokon tvs --json` and the other lists with `--json` are for programs to read. In `rimokon status --json`, `tv.reason` says [why a TV can't be controlled](#when-a-tv-cant-be-controlled).

## The log

Every part of Rimokon writes one log, `~/.local/state/rimokon/rimokon.log` (under `$XDG_STATE_HOME` when it's set; the same path on a Mac), readable only by you. Past 1 MB it moves to `rimokon.log.1`, and one older file is kept. Each line is one event:

```text
2026-12-11T15:48:11.120+0300 rimokon INFO [4242] tv youtube: exit 0 in 3.02s
2026-12-11T15:49:02.513+0300 rimokon ERROR [4310] tv volume: exit 1 in 4.10s: the TV doesn't answer; is it on?
2026-12-11T15:49:02.400+0300 plugin WARN [2210] rimokon tv volume: exit 1: rimokon: the TV doesn't answer; is it on?
2026-12-11T15:50:10.004+0300 cast INFO [5120] playing (url, 1 of 3)
2026-12-11T15:51:00.871+0300 web INFO [6001] POST /api/key 200 in 0.31s from 192.0.2.50
```

The time, the part of Rimokon (`rimokon` for a command, `cast` for the caster, `plugin` for the bar's widget, `mac` for the Mac app, `web`, `web-page`, `mcp`, `mpris`, `speaker`, `sleep`, `schedule`, ...), the level, the process and what happened. Each `rimokon` command gets a line as it ends, whoever ran it (you, the bar, a remote, `rimokon web`, an AI app through `rimokon mcp`): its command words, exit code and time, and its last error when it failed. Commands the bar asks every few seconds (`rimokon status`, `rimokon tv status`) get one only when they fail. The caster adds its errors, and events such as a cast starting or stopping; `rimokon web` adds a line per request (its path without the query) and errors in the page.

| Command | What it does |
|---|---|
| `rimokon logs` | Shows the last 50 lines |
| `rimokon logs -f` | Shows them, and new ones as they come |
| `rimokon logs -n 200 --level WARN` | Shows the last 200 warnings and errors |
| `rimokon logs --component cast` | Shows only the caster's lines |
| `rimokon logs --bundle` | Writes `~/rimokon-log-<time>.txt` for a bug report, with addresses and names taken out |
| `rimokon logs --bundle --keep-ips` | The same, keeping the IPv4 addresses |
| `rimokon logs --debug-on` | Adds DEBUG lines, until `rimokon logs --debug-off` |
| `RIMOKON_DEBUG=1 rimokon tv ytsearch cats` | Adds DEBUG lines for this one command |

DEBUG lines add detail: yt-dlp's errors, the LG connection's timings, the requests the page polls with. `rimokon logs --debug-on` keeps them on with `debug = true` under `[log]` in your config. A read-only config (one home-manager writes, say) can't be changed this way: it says so, and you set `debug = true` under `[log]` where the config comes from.

**Never in the log:** links, searches, text typed on the TV, what you say to it, file names and paths (of videos, subtitles, screenshots or anything else), library titles, quoted text, anything sent on stdin, pairing keys, tokens (the web link's included), passwords or MAC addresses. How:

- A line is built from Rimokon's own words (a command's words, `tv youtube`, never what followed; a state; a count; the web's method and path) and, where it says why something failed, free text: an error's message, a tool's last line on stderr, what the bar or the Mac app sends.
- Free text always goes through one redactor, the same in the Go core and the Mac app (held to one table of cases in `tests/redact_corpus.json`). It replaces links (percent-encoded ones too) with "the link" and a video's id (`?v=…`, `[youtube] …:`) with "an id"; quoted text (`'…'`, `"…"`, `“…”`, `‘…’`, `«…»`) with the quotes around "…"; paths and file names with "a file"; what follows "no such file", "can't read", "can't open", "no videos in", "has no file for" and the like, up to the next `: `, with "…"; MAC addresses (any form) with "the MAC"; long keys and tokens with "a key"; the value of any `token=` or `token%3D` (a Samsung TV's connection link has its pairing token there), and a token-like value after `token:` (6 or more letters, digits, `_` or `-`, with a digit), with "…"; and, in Go, the TV pairing keys and tokens kept in `~/.config/rimokon/keys/` (a link there to a file elsewhere, as sops-nix and agenix make, is followed) wherever they appear, even next to an escape such as `%22` or `\n`, so a Samsung TV's 8-digit token is "a key" too, while other numbers (sizes, PINs, times) stay. Media-library tokens (`keys/library/`) aren't part of that: `rimokon library` takes them out of its own messages, and the `token=` rule covers them in links. It keeps the text to one line (control characters and Unicode line breaks become spaces) and cuts it at 500 characters.
- Where Rimokon knows a message names a file or a video (a file it can't read, a link it can't play), the log gets fixed words instead ("can't read the file", "the link couldn't be played"); the full message is only in `rimokon cast status`.
- When the caster crashes, the log says at which command, and the error's message, redacted like any other. Where in the code it happened is only in the caster's own log (below).
- The same line again within a minute is left out, so a failure that repeats every few seconds doesn't fill the log.

IP addresses and TV names are in the log. `rimokon logs --bundle` redacts every line again, writes your home folder as `~`, and replaces your user name, IP addresses, host names and TV and speaker names with `user`, `ip1`, `host1`, `tv1` and so on; `--keep-ips` keeps the IPv4 addresses, which can help with a network problem (IPv6 addresses are always replaced: they can carry the MAC). The caster keeps its detailed log of each stream (ffmpeg, what the TV asked for) in `~/.local/state/cast/daemon.log`.
