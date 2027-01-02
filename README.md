<p align="center">
  <img src="assets/logo.svg" width="112" alt="The Rimokon logo: the Japanese letter ri, drawn as two keys of a remote control">
</p>

<h1 align="center">Rimokon</h1>

<p align="center">
  <b>Every TV at home, one remote.</b><br>
  Turn a TV on, change its volume or play a film on it, from your computer or your phone.<br>
  Rimokon is a free, open source program for Linux and macOS.
</p>

<p align="center">
  <a href="https://rimokon.dev/#demo"><b>Try the demo</b></a> ·
  <a href="#will-it-work-with-my-tv">Will it work with my TV?</a> ·
  <a href="#install">Install</a> ·
  <a href="#first-run">First run</a> ·
  <a href="#what-it-does">What it does</a> ·
  <a href="#learn-more">Guides</a>
</p>

<p align="center">
  <a href="https://github.com/eyadsibai/rimokon/actions/workflows/ci.yml"><img src="https://img.shields.io/github/actions/workflow/status/eyadsibai/rimokon/ci.yml?branch=main&label=CI&labelColor=3A1238" alt="CI status"></a>
  <a href="https://github.com/eyadsibai/rimokon/releases"><img src="https://img.shields.io/github/v/release/eyadsibai/rimokon?label=release&labelColor=3A1238&color=BCDCCB" alt="Latest release"></a>
  <img src="https://img.shields.io/badge/platform-Linux%20%7C%20macOS-BCDCCB?labelColor=3A1238" alt="Platforms: Linux and macOS">
  <a href="docs/using-beam.md#from-an-ai-agent"><img src="https://img.shields.io/badge/AI%20agents-skill%20included-BCDCCB?labelColor=3A1238" alt="AI agents: skill included"></a>
  <a href="#on-a-mac-with-homebrew"><img src="https://img.shields.io/badge/Homebrew-eyadsibai%2Ftap-BCDCCB?logo=homebrew&logoColor=F3FAF5&labelColor=3A1238" alt="Homebrew: eyadsibai/tap"></a>
  <a href="https://aur.archlinux.org/packages/rimokon-bin"><img src="https://img.shields.io/aur/version/rimokon-bin?label=AUR&labelColor=3A1238&color=BCDCCB" alt="AUR package: rimokon-bin"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-BCDCCB?labelColor=3A1238" alt="License: MIT"></a>
</p>

A *rimokon* (リモコン) is what people in Japan call a remote control. This one runs on your computer. It looks for compatible TVs and speakers on your home network and talks to them directly.

This page describes Rimokon 0.13.0 and what was added since. If yours doesn't know a command, update it, or wait for the next release. `rimokon version` says which one you have.

## Why Rimokon

- **One remote for every room.** TVs and speakers from different makers take the same commands, each by the name you give it. If a TV can't do something, Rimokon says so.
- **Nothing to install on the TV.** The remote and casting use what the TV already has. Only a [second screen](docs/wireless-screen.md) needs an app on it.
- **It talks straight to your TV.** No account, no cloud relay, no analytics. [What it sends, and where](#privacy).
- **Quick.** On our simulator, the volume changed about a hundredth of a second after the command started on three kinds of TV. The fourth kind needs a pause first, and took about a quarter of a second. Your Wi-Fi and your TV add their own time. [How we measured](docs/performance.md).
- **Small.** The program is one file of about 18 MB on Linux. Casting also needs FFmpeg, which most packages bring.
- **Tested on every change** against simulated TVs. We also use one real TV, and [this table](#will-it-work-with-my-tv) says how each kind is tested.

Here is Rimokon beside two other ways to control a TV: a remote made for one device, and an app that you install on the TV. What Rimokon can do depends on the TV, so [look up yours](#will-it-work-with-my-tv).

| | A remote for one device | An app on the TV | Rimokon |
|---|---|---|---|
| **TVs and speakers** | One TV, or TVs of one make | TVs that can run its app | TVs and speakers from different makers |
| **What goes on the TV** | Nothing | Its app | Nothing for the remote and casting. A second screen needs an app |
| **Beyond the remote** | Usually nothing | What its app can do | Films with subtitles, YouTube, Jellyfin and Plex, one video on several TVs, and on some Linux desktops the TV as a second screen |
| **Where you use it** | In your hand, or in its own app | In the program that goes with it | In a terminal, in the Omarchy bar or the Mac menu bar, on your phone, in your browser, or through an AI agent |
| **What you install** | Nothing, or its own app | The app on each TV, and the program that goes with it | One program, on a computer with Linux or macOS. That computer has to be on, also when you use your phone |

With Rimokon you can:

- **Control any TV by name.** Turn it on or off, change the volume, open an app, press its keys.
- **Presentations:** `rimokon present living_room talk.pdf` shows a PDF, slides or a folder of photos on one TV or several. Turn the pages from the terminal, a key binding or your phone. See [presentations](docs/using-beam.md#present-photos-a-pdf-or-slides).
- **Play a film from your computer** on one TV or on [several at once](docs/using-beam.md#one-video-on-several-tvs), with subtitles.
- **Start movie night with one command.** You write the steps once; [here's how](#movie-night-in-four-lines).
- **Use it your way:** from the terminal, from a window on your desktop, from [your phone's browser](docs/using-beam.md#from-your-phone) with controls that follow what's on screen, or by [asking an AI agent](docs/using-beam.md#from-an-ai-agent).
- **Make a TV your second screen**, [without a cable](docs/wireless-screen.md) (on some Linux desktops).

Coming from version 0.13 or older, or from Beam, as Rimokon was called before? [How to update](docs/install.md#coming-from-013-or-older).

**Try it without a TV.** Run [`rimokon demo`](docs/using-beam.md#try-it-without-a-tv) for a simulated TV, a speaker and a browser remote. It stays on this computer and leaves your settings alone.

## First run

First [install Rimokon](#install). On a Mac that's `brew install eyadsibai/tap/rimokon`, on Arch `yay -S rimokon-bin`, and with Nix `nix profile install github:eyadsibai/rimokon`.

Then turn on your TV and run:

```sh
rimokon setup
rimokon status
rimokon status --all
```

The first looks for compatible TVs and speakers on your network, and pairs the one you pick. The second says whether the TV is on, what it's showing and how loud it is. The third shows all configured TVs and speakers together.

On LG, the remote names the [Sound Share screen](docs/using-beam.md#sound-share-on-lg). `rimokon close "Sound Share"` asks to leave it. Only the TV can tell you whether a phone is still connected.

Run `rimokon setup` again for each other TV. You don't have to pick speakers: it saves each one it finds. `rimokon tvs` lists your TVs and marks the one commands go to when you don't name one.

- **TV changed address?** Rimokon can find an LG or Samsung TV again by its saved MAC address, an Android TV by its certificate's key, a Chromecast, another DLNA TV or a Sonos, HEOS or MusicCast speaker by its ID and MAC address together, and a Fire TV, a Roku or a Denon or Marantz receiver by its MAC address. If a different device answers and yours can't be found, check its address and run `rimokon setup`.
- **Setup missed your TV or speaker?** Give it the address: `rimokon setup <address>`.
- **Away from home?** [Control a TV or a speaker over a private route](docs/using-beam.md#away-from-home) such as Tailscale, and cast a link straight to a video. The guide says what works from there and what doesn't.
- **Something doesn't work?** `rimokon doctor` checks your setup, and [`rimokon logs`](docs/using-beam.md#the-log) shows what failed. `rimokon version` says which version you have.
- **Looking for a command?** `rimokon --help` is a short guide. `rimokon help cast` explains one command, as `--help` after any command does, `rimokon help all` lists every one, and `rimokon help config` is about the settings.
- **Only speakers, no TV?** That works too: `rimokon -s <speaker> vol 20`. Without a name, volume and mute go to the first speaker you set up. The Omarchy panel, the Linux remote and the Mac app then show the speaker's controls, with a button or a list to pick another.
- **Sound modes.** `rimokon sound-mode --list` marks the current mode. Use `rimokon -s NAME sound-mode MODE` to set one on a speaker. [Which speakers work](docs/using-beam.md#sound-modes).
- **Coming from v0.10 or older?** Its settings file isn't read any more. [What to do](docs/configuration.md#coming-from-v010-or-older).

Two commands show what would happen, without contacting any TV or speaker. Both take `--json` for other programs. This one says which device a command would reach:

```sh
rimokon explain bedroom vol 20
```

And this one says whether each TV would play a file as it is:

```sh
rimokon cast --plan movie.mp4 --to living,bedroom
```

Put `--plan` right after `cast`. It doesn't work with the queue's commands.

### Movie night in four lines

Rimokon keeps the names of your TVs and speakers in [one TOML settings file](docs/configuration.md#configuration), `~/.config/rimokon/config.toml`. A [scene](docs/using-beam.md#scenes) is a separate text file with one Rimokon command per line.

For a TV with Plex installed, save these four lines in `~/.config/rimokon/scenes/movie`. Create the directory if needed and pick a comfortable volume for your room.

```text
tv on
wait-tv
vol 28
tv app plex
```

Now run `rimokon movie`. Rimokon waits for the TV to wake before it sets the volume and opens Plex. If a [linked speaker](docs/using-beam.md#several-tvs-and-speakers) plays the TV's sound, `vol` controls that speaker. Otherwise it controls the TV.

On a paired LG, `rimokon activity movie` starts your movie scene.
[Stop the activity](docs/using-beam.md#activities) to put back the settings
you’ve left alone. Add `--keep` to leave the room as it is.

## What it does

| Command | What it does |
|---|---|
| `rimokon on` | Wakes the selected TV |
| `rimokon bedroom on` | Wakes another one, by name |
| `rimokon cast ~/Videos/movie.mkv` | Plays a file, with subtitles, seeking and resume |
| `rimokon cast movie.mkv --all` | Plays it on every TV that can cast |
| `rimokon youtube dQw4w9WgXcQ` | Plays a YouTube video |
| `rimokon vol 25` | Sets the volume |
| `rimokon screen extend` | Adds a wireless screen, on Linux with Hyprland |

On Linux, [`rimokon palette`](docs/omarchy-and-mac.md#find-a-room-app-show-or-scene) searches your rooms, favourite apps, saved shows and scenes by keyboard.

On Linux Rimokon has a remote app (`rimokon remote --window`), which runs on [Quickshell](https://quickshell.org) or on your system's own Qt 6. The [Omarchy](https://omarchy.org) bar widget opens it too. And on a Mac it has a menu-bar app. Each has a full remote (a touchpad, typing, YouTube search) and a caster window:

<table align="center">
  <tr>
    <td align="center"><img src="assets/remote.gif" width="300" alt="A recording of the remote window on Omarchy: scenes, a search box, a touchpad, app buttons and a round D-pad. The touchpad turns on, and ? lists every key"></td>
    <td align="center"><img src="assets/mac-remote.png" width="384" alt="The same remote in the Mac app: scenes, a YouTube search box, the touchpad, app buttons and a round D-pad"></td>
  </tr>
  <tr>
    <td align="center"><sub>Linux: the Omarchy bar's remote</sub></td>
    <td align="center"><sub>macOS: the menu-bar app's remote</sub></td>
  </tr>
</table>

### A full remote, driven by your keyboard

The same remote window on both desktops, and one in the terminal (`rimokon remote`). Arrow keys drive the round D-pad, and <kbd>?</kbd> lists every key.

[Roku TVs and players](docs/using-beam.md#roku-tvs-and-players) have a remote, app launch and text entry over ECP. Tested in the simulator only. Pick another TV to cast a file.

[Amazon Fire TV](docs/using-beam.md#amazon-fire-tv) sticks, boxes and TV sets have a remote, apps, typing, YouTube, what's playing and screenshots, over the TV's own ADB debugging. No `adb` program is needed. Tested in the simulator only. The newest sticks run Vega OS and [can't be controlled](docs/using-beam.md#amazon-fire-tv). Pick another TV to cast a file.

On Android TV and Samsung you can [hold a remote key](docs/using-beam.md#holding-a-remote-key) in the Remote window (Linux and Mac), on the phone page, in a compatible terminal or from the command line. Try `rimokon key --hold 1s ENTER` to hold OK.

While the desktop remote is connected to an LG TV, its own remote's volume and mute changes appear at once. The Mac menu panel also updates when it shows that TV. Linked speaker controls continue to show the speaker's level.

- **A touchpad for the TV's pointer** (LG). Drag to move, click to select. On Android TV and Fire TV, which have no pointer, swipes move the focus and a click is OK.
- **Type on the TV from a real keyboard** (LG, Android TV, Fire TV, Roku), into the TV's search boxes. On LG, `gridtype` also types on Plex's, Prime Video's and Shahid's own letter grids by computer vision, in English, and on Shahid's in Arabic too. [What can search, TV by TV](docs/using-beam.md#searching-from-your-computer-or-phone).
- **Talk to an Android TV that listens** (from Linux or a Mac). Hold the microphone key in the Remote window, or run `rimokon voice`, and say what you want. This was tried on a simulator only. [More](docs/using-beam.md#talking-to-an-android-tv).
- **[A button for a show](docs/using-beam.md#a-button-for-a-film-a-series-or-a-clip)**. Run `rimokon shows add family`, paste a title link, then press **family** on the phone or Omarchy bar. `rimokon show family` does the same. For many services only the app opens so far, and no title has been tried on a real TV yet.
- **Your favourite apps, one tap away** (LG, Samsung, Android TV, Fire TV, Roku). Pick them once (`apps = ["Netflix", "YouTube", "Shahid", "Plex"]`) and the Omarchy remote, the Mac app and `rimokon web` show the same buttons, only for the apps the current TV can open. `rimokon apps` says which; `rimokon apps --all` lists the apps on the TV (on Android TV, with network debugging set up; without it, only the apps Rimokon knows by name). [More](docs/using-beam.md#app-buttons-your-favourites).
- **YouTube** (LG, Samsung, Android TV, Fire TV, Roku). Play any video on the TV. If your LG asks “Who's watching?”, choose an account on the TV, or [have Rimokon choose it](docs/using-beam.md#youtube-asks-whos-watching). The remote window searches YouTube, and a YouTube link pasted into any of its boxes (or the caster's, or `rimokon web`'s) opens in the TV's YouTube app (from its `t=` start time, on LG, Android TV and Fire TV), and on LG you also get the live position and seeking, and can show a search's results on the TV itself, full screen, to pick with the arrows (Shift+Enter in the remote, or `rimokon youtube search --on-tv "query"`). On a Fire TV, and on an Android TV with network debugging, the position of whatever plays, in any app, and seeking.
- **See the TV's screen from your desk** (LG, Fire TV, Android TV with network debugging). `rimokon shot` saves a screenshot of the TV, and `rimokon peek` opens a window that follows its screen.
- **Large buttons on the phone**, for someone who doesn't see well. `rimokon web --simple` prints a link to [a few large buttons](docs/using-beam.md#large-buttons) that say what they do, in English or Arabic.
- **A remote for a guest**. [A link](docs/using-beam.md#a-link-for-a-guest) for one TV that ends by itself, with the arrows, playback and the volume up to a limit you set.
- **A sleep timer**. `rimokon tv off --in 45m` turns the TV off later, even after you close the terminal; the bar widget, the Mac app and the phone remote show it and can cancel it.
- **[Home Assistant](docs/using-beam.md#home-assistant)**. Choose saved TVs, speakers and scenes to share through your own MQTT broker. `rimokon mqtt review` checks the list offline.
- **Recurring schedules**. `rimokon schedule add weekdays 23:00 --zone Europe/London -t '=living' off` turns a named TV off on weekdays, skipping missed occurrences and reporting queued misses. It can also show a message: `message "Bedtime in 10 minutes"`. [Schedules](docs/using-beam.md#recurring-schedules).
- **Quiet hours**. Set the loudest volume for the night, for each TV or speaker. [How to set them](docs/configuration.md#volume-limits).
- **Media keys** (Linux). While something plays on the TV, your keyboard's play/pause, next and previous control it. If you turn it on, the TV also [pauses while you're on a call](docs/using-beam.md#pause-the-tv-during-a-call) on this computer, and plays on afterwards.
- **From Raycast** (Mac). [The extension](raycast/README.md) turns a TV on or off, sets the volume, plays video files and runs scenes. It isn't in the Raycast Store yet, so you [load it from the source](docs/omarchy-and-mac.md#from-raycast).

Power, inputs, apps and keys work on LG, Samsung and Android TV, each with a remote in the terminal. On Linux and the Omarchy bar, the remote window works with LG, Android TV and Fire TV, touchpad included, and with Samsung and Roku by its keys. Over HDMI-CEC, power, volume and the keys the TV accepts work through the cable.

An Android TV does more with its **network debugging** (ADB) turned on, the way an LG does with Developer Mode: screenshots, every app on the TV's home screen, what's playing and where, and seeking. It's optional, and `rimokon setup` asks; see [Android TV: network debugging](docs/using-beam.md#android-tv-network-debugging-adb).

### Cast files and links, subtitles included

Casting works with most smart TVs, even ones Rimokon has no remote for, and plays in the background while you work. It speaks DLNA, and Google Cast to a Chromecast, a Nest display, or a Google TV / Android TV with Chromecast built-in. A Cast device that can't play 4K gets it converted to 1080p (720p for a Nest Hub, and 30 frames a second for a Hub Max). When a YouTube link plays in a Cast device's YouTube app and the app goes on to the next video by itself, Rimokon doesn't notice and follows that one as if it were yours. For [web links](docs/using-beam.md#casting-web-links), Rimokon uses scoped cookies from yt-dlp and tries a file or HLS if the first choice is segmented DASH.

- **Casting through a firewall**. After the first successful DLNA lookup, Rimokon can [check the same player directly](docs/using-beam.md#finding-a-dlna-player) even if search replies are blocked. The TV still needs to reach this computer to fetch the video.
- **A queue that survives restarts**, and it resumes where you stopped. `rimokon cast --from-start movie.mkv` starts over, and `rimokon cast history` lists [where you stopped](docs/using-beam.md#where-each-video-was-stopped). Control it from any terminal: `rimokon cast pause`, `rimokon cast next`, `rimokon cast status`.
- **Keep watching in another room.** `rimokon -t =living move =bedroom` moves your cast with its queue, a YouTube video at the same second, or opens the same app there. The first TV goes on until the second one plays. Only a film in Plex is paused first. [How it works](docs/using-beam.md#move-playback-to-another-tv)
- **Several TVs at once**, of any make: `rimokon cast movie.mkv --to living,bedroom`, or `--all` for every configured TV that can cast. When conversion is needed, TVs that start together share a stream per protocol (DLNA or Google Cast). `rimokon cast pause`, `seek` and `stop` then go to every TV, and `rimokon cast resync` lines them up again: each TV buffers on its own, so they drift a second or two apart. A YouTube link opens in the YouTube app of each LG, Samsung, Android TV, Fire TV, Roku or Google Cast TV, and the others get a cast. Not [every one of those apps](docs/using-beam.md#one-video-on-several-tvs) can jump. The Cast windows and `rimokon web` have an *All TVs* choice.
- **Local music** plays in the same queue: `rimokon cast song.mp3` or `rimokon cast ~/Music/album`. MP3, and AAC in M4A, go to the TV as they are, and so do FLAC and some others to a DLNA TV that says it plays them. Other audio is converted on the way. The TV gets [each song's title, artist, album and cover](docs/using-beam.md#cast-local-music).
- **Only the sound**: `rimokon cast --audio LINK` plays the sound of a video link or a radio station, and `rimokon cast --audio desktop` what your computer is playing, live and some seconds behind (on a Mac it needs the Rimokon app and macOS 14.2). [More about sound](docs/using-beam.md#cast-only-the-sound)
- **Several Sonos rooms at once**: `rimokon cast --speakers kitchen,bath song.mp3` plays a song, an album, a radio station or a link's sound in both, and you need no TV for it. If that changes who plays with whom, it asks first. The old groups come back when it's over. Tried with simulated speakers only. [How it works](docs/using-beam.md#one-song-on-several-speakers)
- **Subtitles** from `.srt` files or the video itself. `rimokon cast sub-offset +0.5` delays them by half a second on the next load of the current item.
- **This computer's sound over Bluetooth** (Linux): `rimokon cast --audio desktop --bluetooth` opens Sound Share on your LG TV and has this computer play there. With the name of a Bluetooth speaker after it, it plays on that one. `rimokon cast stop` sends the sound back to where it went before, and the TV shows again what was on. Tried with simulated devices only so far. [How it works](docs/using-beam.md#this-computers-sound-over-bluetooth)
- **Recent plays** are off by default. `rimokon cast recent enable` starts a private, 30-day list. [Manage the list](docs/using-beam.md#subtitle-timing-and-recent-plays).
- **Web links**: YouTube and most video sites, not just files. On a Google Cast device, YouTube links open in its own YouTube app.
- **Send to TV from the browser**: a Firefox and Chrome [extension](extension/README.md) (and a bookmarklet) sends the page you're on, or a link or video on it, to the TV or its queue in a click, through `rimokon web`. On YouTube it starts where you are.
- **Your Jellyfin or Plex library**: search it in the Cast window or with `rimokon library search arrival`, and play movies and episodes with the same queue, resume and subtitles.
- **Go on with your film from Plex**: sign in with a code, and `rimokon plex resume bedroom` starts what you were watching where you stopped. `rimokon move` takes a film from one TV's Plex app to another's, at the same second. Tested with simulators. [How it works](docs/using-beam.md#your-plex-account)
- **A [DLNA media server](docs/using-beam.md#from-a-dlna-media-server)** such as a NAS. Choose a folder in Cast or find a video with `rimokon library search`. Tested with a simulator.
- **Plays almost any video.** Rimokon converts video as it streams, up to 4K on a graphics card that can encode HEVC. HDR [stays HDR where it can](docs/using-beam.md#hdr-when-casting), and is mapped to ordinary colours where it can't. Try `rimokon cast --transcode movie.mkv` if a file won't play.
- Use `rimokon seek 0:30` to jump to thirty seconds. After an LG TV wakes, Rimokon allows time for its casting renderer and audio controls to become ready.

<p align="center">
  <img src="assets/omarchy-cast.png" width="640" alt="Rimokon's Cast window on Omarchy: a video library with thumbnails and keyboard hints, now playing with a seek bar, and the queue">
  <br>
  <sub>The Cast window on Omarchy: your videos, now playing, the queue, with keyboard shortcuts</sub>
  <br><br>
  <img src="assets/mac-cast.png" width="640" alt="Rimokon's Cast window on a Mac: a video library with thumbnails, now playing and the queue">
  <br>
  <sub>The same window in the Mac app</sub>
</p>

Check the physical TV panel for burn-in and stuck pixels with [`rimokon test-screen`](docs/using-beam.md#check-the-tv-panel-visually). It shows solid colours and a moving pattern for you to inspect.

[Show a full-screen message](docs/using-beam.md#show-a-full-screen-message) on a TV that's already on with `rimokon message "Dinner is ready!"`. Add `--save picture.png` to preview it locally. If the TV is off or unreachable before sending, the command exits with code 3. Rendering uses FFmpeg with libass, and playback also needs libx264.

### Your TV as a wireless 4K monitor

`rimokon screen` streams your desktop to an LG or Android TV over Wi-Fi.

- **extend**: a separate 4K@60 monitor beside yours, with its own workspaces.
- **mirror**: the TV shows the same thing as your screen.

It opens Moonlight straight into the stream, routes the audio, and puts the TV back on what it was showing when you stop. Either way it needs Linux with Hyprland, and Moonlight on the TV: on LG through Developer Mode (`rimokon devmode install moonlight`), on Android TV from Google Play. For the one-time setup, run `rimokon screen setup`: it checks each piece, says what to do next, and pairs Moonlight from the terminal ([details](docs/wireless-screen.md#the-tv-as-a-wireless-screen)).

## Will it work with my TV?

It runs on any Linux and on macOS. Find your TV here:

| Your TV | What works | What doesn't |
|---|---|---|
| **LG** (webOS, 2014 or newer) | Power, volume, apps, typing, YouTube, casting, screenshots, a second screen | Seeing what plays in apps other than YouTube |
| **Samsung** (Tizen, 2016 or newer) | Power, volume, apps, keys, YouTube, and casting on most models | Typing, screenshots, a second screen, the remote window's touchpad |
| **Android TV or Google TV** (Sony, Philips, TCL, Hisense, Nvidia Shield, ...) | Power, volume, apps, typing, YouTube, a second screen, and casting on most models. Screenshots after [one more step](docs/using-beam.md#android-tv-network-debugging-adb) | A short message over what's on. A [full-screen one](docs/using-beam.md#show-a-full-screen-message) works |
| **Amazon Fire TV** with Fire OS (sticks, boxes, TV sets) | Power, volume up and down, apps, typing, YouTube, what's playing, screenshots, after [turning on ADB debugging](docs/using-beam.md#amazon-fire-tv) | Casting, messages, switching inputs, a second screen. The newest sticks, with Vega OS |
| **Roku** TV or player | A remote: keys, volume up and down, channels, typing, YouTube. On a Roku TV, power and inputs too | Casting, screenshots, a second screen |
| **Chromecast or a Nest display** | Casting, volume, YouTube | Power, apps, typing |
| **Any other TV that takes DLNA** | Casting on most models, and volume on most while casting | Power, apps, typing |
| **A TV plugged into your Linux computer** by HDMI, with [a CEC adapter](docs/install.md#a-tv-over-hdmi-cec) | Power, volume up and down, keys. It needs no network | Apps, YouTube, casting |

Another TV? [Tell us what it answers](CONTRIBUTING.md#a-tv-that-rimokon-cant-control-yet): that can decide which brand comes next.

It also sets the volume of **Sonos**, **Denon and Marantz (HEOS or IP Control)** and **Yamaha MusicCast** speakers, and [sound modes](docs/using-beam.md#sound-modes) such as night sound on those that have them. Sonos and HEOS speakers can also [play together](docs/using-beam.md#speakers-that-play-together). A second screen needs [Linux with Hyprland](docs/wireless-screen.md).

We test on a real LG TV. The other kinds are tested with emulators and simulators, so a report from a real one helps a lot. [Tell us about yours](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml), working or not.

Each kind has a page with what to switch on first, how to pair it and the usual fixes: [LG](https://rimokon.dev/tv/lg.html), [Samsung](https://rimokon.dev/tv/samsung.html), [Android TV and Google TV](https://rimokon.dev/tv/androidtv.html), [Fire TV](https://rimokon.dev/tv/firetv.html), [Roku](https://rimokon.dev/tv/roku.html), [Chromecast](https://rimokon.dev/tv/chromecast.html), [other TVs with DLNA](https://rimokon.dev/tv/dlna.html) and [HDMI-CEC](https://rimokon.dev/tv/cec.html).

<details>
<summary><b>Every feature, TV by TV, and how it's tested</b></summary>

| Feature | LG webOS (2014+) | Samsung Tizen (2016+) | Android TV / Google TV | Fire TV (Fire OS) | Roku | Chromecast, Nest displays | Other DLNA TVs | Plugged in, over HDMI-CEC (Linux) | Needs |
|---|---|---|---|---|---|---|---|---|---|
| `rimokon setup` looks for it | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ | ✅ with a CEC adapter | TV on, same network (not a guest network); for HDMI-CEC, `libcec` and an adapter ([setup](docs/install.md#a-tv-over-hdmi-cec)) |
| Power, inputs, apps, keys, terminal remote | ✅ | ✅ | ✅ | ✅ but not its inputs | Keys and apps; power and inputs on a Roku TV, not on a player | No | No | Power, keys, and switching to this computer; no apps | Pair once (accept the prompt, or type the code, on the TV); a Fire TV needs ADB debugging on; HDMI-CEC needs no pairing |
| Volume and mute | ✅ | ✅ | ✅ | Up, down and mute; a level on a TV set | Up, down and mute | ✅ | Most, while casting | Up, down and mute; a level through an audio system | Nothing extra |
| Turn on from the laptop | ✅ | ✅ | ✅ most models | ✅ from sleep | Roku TVs; a player is always on | Casting turns the TV on (HDMI-CEC) | No | ✅ | The TV's "Turn on via Wi-Fi / network standby" setting, or CEC on in its settings |
| Typing into the TV's search boxes | ✅ | No | ✅ | ✅ unaccented letters, digits and signs | ✅ | No | No | No | Nothing extra |
| Talk to it through this computer's microphone (`rimokon voice`) | No | No | Those that listen, tried on a simulator only | No | No | No | No | No | On Linux `pw-record` or `arecord`, on a Mac the Rimokon app ([more](docs/using-beam.md#talking-to-an-android-tv)) |
| Remote window on Linux | ✅ (touchpad too) | ✅ (keys) | ✅ (touchpad moves the focus) | ✅ (touchpad moves the focus) | ✅ (keys) | No | No | ✅ (keys) | Quickshell or Qt 6 |
| YouTube playback | ✅ with live position and seeking | ✅ | ✅ | ✅ | ✅ with its YouTube channel | ✅ in its YouTube app, with position and seeking | No | No | Nothing extra |
| What's playing and where, in any app, and seeking (`rimokon tv playing`, `seek`) | YouTube only | No | ✅ with ADB (no length, so no seek bar; seeks in the app's steps) | ✅ (no length, so no seek bar; seeks in the app's steps) | No | No | No | No | Android TV: network debugging (ADB) |
| List the installed apps, open any by name | ✅ | Some models | ✅ with ADB (without it, the apps Rimokon knows) | ✅ | ✅ | No | No | No | Android TV: network debugging (ADB) |
| Cast files and web links (`rimokon cast`) | ✅ | ✅ most models | ✅ over Google Cast with Chromecast built-in (most); else DLNA on some (Sony, Philips, TCL) | No | No | ✅ over Google Cast | ✅ most models | No | Comes with the Homebrew, AUR and Nix packages; from source, see [What you need](docs/install.md#what-you-need) |
| Type on Plex / Prime Video / Shahid's own keyboards (`gridtype`) | ✅ | No | No: typing reaches the boxes that open the TV's own keyboard | No | No | No | No | No | Plex as it was on 2 January 2027, the other two as they were on 29 November 2026 ([more](docs/using-beam.md#searching-from-your-computer-or-phone)) |
| A toast, or a small window with an OK button (`rimokon notify`, `rimokon alert`, LG already paired and screen on) | ✅ | No | No: Android TV shows no pop-up without an app on it | No | No | No | No | No | Nothing extra |
| A full-screen message (`rimokon message`, on a TV that's on) | ✅ | ✅ most models | ✅ over Google Cast with Chromecast built-in (most); else DLNA on some (Sony, Philips, TCL) | No | No | ✅ over Google Cast | ✅ most models | No | FFmpeg with libass and libx264 ([more](docs/using-beam.md#show-a-full-screen-message)) |
| See the TV's screen on the laptop (`rimokon shot`, `rimokon peek`) | ✅ | No | ✅ with ADB | ✅ | No | No | No | No | `mpv` with `--input-ipc-client` support for `peek`; protected video shows black. Android TV: network debugging (ADB) |
| The TV as a wireless screen (`rimokon screen`) | ✅ | No | ✅ (with ADB, straight into the stream) | No | No | No | No | No | Linux, Sunshine on the laptop, Moonlight on the TV ([setup below](docs/wireless-screen.md#the-tv-as-a-wireless-screen)) |

ADB is an Android TV's **network debugging**, in its Developer options: optional, and set up once with `rimokon tv adb setup` (it needs `adb`, from Android's platform-tools). [What it adds and how to turn it on](docs/using-beam.md#android-tv-network-debugging-adb).

And the speakers a TV's sound can play through, for `rimokon vol`, `rimokon mute`, the bar and the Mac app:

| Speaker | `rimokon setup` looks for it | Volume and mute | Needs |
|---|---|---|---|
| Sonos | ✅ | ✅ | Nothing extra (Rimokon speaks to it itself; `soco-cli` only for other `rimokon sonos` commands) |
| Denon / Marantz (HEOS) | ✅ | ✅ | Nothing extra (the HEOS CLI, TCP port 1255) |
| Yamaha MusicCast | ✅ | ✅ | Nothing extra (Yamaha Extended Control, HTTP) |
| Denon / Marantz AV receivers (IP Control) | ✅ or explicit address | Native dB, mute, manual power, input, sound mode and opt-in linked wake ([setup](docs/using-beam.md#denon-and-marantz-av-receivers)) | Network/IP Control set to Always On, TCP port 23 |

Sonos speakers can also [play what you cast](docs/using-beam.md#one-song-on-several-speakers), several of them together.

The IP Control receiver driver has been tested only with a simulator.

Tested on an LG webOS TV with an Intel Arc laptop on Omarchy. The Android TV support is tested on every change against Google's own Google TV emulator (pairing, status, keys, apps, typing, volume and mute, standby and back, and the bar remote), but not yet on a real Android TV set, and talking to one was tried on a simulator only; the Google Cast support is new, and Fire TV, Roku, HDMI-CEC and the HEOS and MusicCast speakers haven't been tried on real hardware yet. Every change is also tested in CI against a real DLNA renderer (casting, the queue, volume), against simulators of the control APIs of LG, Samsung, Fire TV and Roku, which check Rimokon's side of those protocols but not the TVs' own software, and, when the CI machine allows it, against a virtual HDMI-CEC bus ([how](CONTRIBUTING.md#testing-against-emulators-and-simulators)).

</details>

### How it's built

The program is written in Go, with the [MIT license](LICENSE). Your TVs, speakers and settings are in one text file that you can read and edit, `~/.config/rimokon/config.toml`.

- **Tested as a whole.** Every change to the program is tested with a simulated TV of each kind. The tests run Rimokon itself, and check what it prints and what reaches the TV.
- **Tried on two real devices.** They are an LG TV and a Sonos speaker. Everything else has only been tried with programs that play its part, such as simulators and Google's own TV emulator.
- **Keys stay private.** Pairing keys are in files that only you can read. Rimokon keeps them and the pairing codes out of its log, and off the command lines of the programs it starts, which other programs can read.

## Privacy

There's no account to make, no cloud service of ours and no analytics, and it never looks for updates by itself. It talks to your TVs and speakers over your home network. These are the only things it sends further:

- **YouTube.** Your searches and the videos you play go to YouTube, and so do requests for their titles and pictures. While you use a remote window or the phone remote and an LG TV shows YouTube, it also asks YouTube what's playing.
- **Links you cast.** The video is fetched from the website it's on.
- **Your Jellyfin or Plex library.** Only if you add one: requests go to that server, wherever it is. When the TV plays a file straight from a Jellyfin server, the TV gets your sign-in for that server too.
- **Your Plex account.** Only if you sign in to it: Rimokon asks plex.tv which servers you can reach and where they are. Your account lists Rimokon as a device.
- **LG's Developer Mode.** Only if you save its token: checking and renewing it sends the token to LG.

**Your microphone** is used only while you [talk to an Android TV](docs/using-beam.md#talking-to-an-android-tv). The sound goes to that TV, and is never saved or logged. What the TV does with it is up to the TV.

Installing and updating download from the usual places, your TV's apps talk to their own services, and an AI app you connect sees the answers to what it asks, such as your TVs' names. The [security notes](docs/configuration.md#security-notes) have the details.

## Install

Pick the way that fits your system, then go to [First run](#first-run). What it does on your network is under [Privacy](#privacy).

### On a Mac, with Homebrew

```sh
brew install --cask eyadsibai/tap/rimokon
rimokon setup
```

That brings the menu-bar app and the `rimokon` command. The app needs a Mac with an M1 or newer, and macOS 13 or newer. For the command alone, the first line is `brew install eyadsibai/tap/rimokon`.

Homebrew brings the packages Rimokon needs, and `brew upgrade` keeps both current. If it ever skips Rimokon, run `brew trust eyadsibai/tap` once: Homebrew leaves out packages from taps you haven't trusted. To remove the command: `brew uninstall --formula rimokon`. More about [the menu-bar app](docs/omarchy-and-mac.md#on-a-mac-the-menu-bar-app).

### On Arch / Omarchy, from the AUR

```sh
yay -S rimokon-bin
rimokon setup
```

`paru -S rimokon-bin` works too.

On Omarchy, Rimokon and its bar widget can come in either order. Install Rimokon first, and `rimokon setup` offers to put the widget on the bar, with a TV menu, keys for the TV and a place for the remote's window (it asks first; `rimokon omarchy install` does the same later). Or add the widget first, with `omarchy plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable`: until Rimokon is there, its panel shows **Install Rimokon**, which runs `yay -S --needed rimokon-bin` in a terminal (or `paru`, or Nix or Homebrew off Arch).

There are two packages; pick one:

- [`rimokon-bin`](https://aur.archlinux.org/packages/rimokon-bin): the latest release, prebuilt. Nothing is compiled on your machine, so it installs in seconds.
- [`rimokon`](https://aur.archlinux.org/packages/rimokon): the latest release, built from its source (needs Go to build).

Each installs the command system-wide, a copy of the bar plugin and example settings under `/usr/share/rimokon`, and the systemd user units; the install message lists the optional steps (the Omarchy menu entries, media keys, LG Developer Mode). `yay -Syu` keeps it current; on Omarchy, `rimokon omarchy install` then renews the bar's widget too.

### With Nix

```sh
nix profile install github:eyadsibai/rimokon
rimokon setup
```

To update it: `nix profile upgrade rimokon`. To try it without installing: `nix run github:eyadsibai/rimokon -- setup`. In your own flake, `overlays.default` adds `pkgs.rimokon`.

The flake (for Linux on x86_64 and aarch64, and for a Mac with an M1 or newer) brings the Go executable, ffmpeg (the headless build), and tab completion for bash, zsh and fish. Examples and the agent skill are under `share/rimokon`. On Linux it also has the systemd user units under `share/systemd/user` and a copy of the bar plugin under `share/rimokon/omarchy-plugin`. The optional extras (yt-dlp for web extraction and listed YouTube search, avahi, Sunshine for `rimokon screen`, libcec for HDMI-CEC, [and the rest](docs/install.md#what-each-program-is-for)) aren't included: install them alongside if you want them.

### On Ubuntu, Debian or Fedora

Download the `.deb` (Ubuntu, Debian) or `.rpm` (Fedora) for your computer from the [release page](https://github.com/eyadsibai/rimokon/releases/latest), and follow [these steps](docs/install.md#ubuntu-debian-fedora). They also say how to change over from a source install. The remote and caster windows are in them, and what those need is installed along with them.

Nix (above), [Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux) (`brew install eyadsibai/tap/rimokon`) and the source work too.

### From source (Linux, or a Mac)

Install the packages under [What you need](docs/install.md#what-you-need) first, then:

```sh
git clone https://github.com/eyadsibai/rimokon.git ~/dev/rimokon
~/dev/rimokon/install.sh
rimokon setup
```

`install.sh` links the command into `~/.local/bin` and copies the bar plugin into `~/.config/omarchy/plugins/eyad.rimokon` (Omarchy won't validate or update a plugin made of links). Make sure `~/.local/bin` is on your `PATH`. On Omarchy it also adds a **TV** submenu to the Omarchy menu.

`install.sh` needs [Go](https://go.dev/dl/) 1.24 or newer: it builds the single Go executable `rimokon`, including all TV and speaker drivers and the caster. Without Go it stops and installs nothing.

To update: `git pull && ./install.sh`; the caster's background service picks up the new version by itself. More in [Installing Rimokon](docs/install.md#installsh).

## Learn more

- **[AI agents](docs/using-beam.md#from-an-ai-agent)**: `rimokon agents install` adds the skill for Claude Code, Codex, Gemini CLI and OpenCode, and prints the MCP settings for Claude Desktop, Cursor and VS Code
- **[The website](https://rimokon.dev/)**: the tour, with a demo
- **[Installing Rimokon](docs/install.md)**: what it needs, tab completion, and how to update from an older version
- **[Using Rimokon](docs/using-beam.md)**: several TVs and speakers, scenes, media keys, your phone as a remote, AI agents, every command
- **[On Linux, Omarchy and a Mac](docs/omarchy-and-mac.md)**: the remote app, the bar widget, keys, languages, the menu-bar app
- **[The design of the remotes](docs/design/remote-controls.md)**: why the panel, Remote and Cast are as they are, with examples to try in a browser, and a preview of a [future Windows tray](docs/design/remote-controls.md#windows-tray-preview)
- **[The TV as a wireless screen](docs/wireless-screen.md)**: the one-time LG setup
- **[Configuration and security](docs/configuration.md)**: every setting, and what Rimokon does on your network
- **[Speed and size](docs/performance.md)**: what we measured, and the commands to repeat it
- **[Troubleshooting](docs/troubleshooting.md)**: `rimokon doctor`, and `rimokon logs` for what failed
- **[Testing on a real TV](docs/testing-on-a-real-tv.md)**: the automated checks on your own TV, and what to check by eye and ear

## Contributing

New here? Start with the [contributor jobs](CONTRIBUTING.md#contributor-jobs), and comment on the issue before you start.

Issues and pull requests are welcome, especially [reports of which TV models work](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) (Android TV and Fire TV ones most of all), [letter-grid layouts for more apps](https://github.com/eyadsibai/rimokon/issues/new?template=grid_layout.yml), and more TV brands. Before opening a PR, check formatting with `gofmt -l core`, run `go vet ./...` and `GOOS=darwin go vet ./...` from `core/`, and follow the sealed race and contract test instructions in CONTRIBUTING.md. A change people will notice also updates the README or [the guides](docs/), [the agent skill](skills/rimokon/SKILL.md) and, if it shows there, [the website](site/index.html), in the same PR. [CONTRIBUTING.md](CONTRIBUTING.md) explains how Rimokon is put together and how it's tested.

## License

[MIT](LICENSE)

Rimokon is an independent, free and open source project. It isn't connected with other products called Rimokon, and it isn't affiliated with, sponsored or endorsed by the makers of the TVs, speakers and apps it works with.
