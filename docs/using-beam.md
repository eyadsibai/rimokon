# Using Rimokon

This page says how to use each part of Rimokon. If you don't have it yet, [install it](../README.md#install) first.

| Part | What's in it |
|---|---|
| [Try it without a TV](#try-it-without-a-tv), [First run](#first-run) | A simulated TV to play with, and setting up your own |
| [LG](#lg-tvs), [Samsung](#samsung-tvs), [Android TV and Google TV](#android-tv-and-google-tv), [Fire TV](#amazon-fire-tv), [Roku](#roku-tvs-and-players) | What to turn on in the TV's own settings, and what's special for it |
| [Several TVs and speakers](#several-tvs-and-speakers) | Names, the TV that commands go to, and taking what plays to another room |
| [Apps, keys and the screen](#apps-keys-and-the-screen) | App buttons, saved films and series, search, long presses, screenshots |
| [Speakers and volume](#speakers-and-volume) | Speakers that play together, sound modes, receivers, quiet hours |
| [Casting](#casting) | Files, links, media servers, music, several TVs or speakers, photos and slides, and where you stopped |
| [Messages on the TV](#messages-on-the-tv) | Over the whole screen, or a small notice on an LG |
| [Scenes, timers and schedules](#scenes-timers-and-schedules) | Several things with one word, later, or every day |
| [Media keys and calls](#media-keys-and-calls) | The keyboard's play key for the TV, and a pause while you're on a call |
| [Phone, AI agents and Home Assistant](#phone-ai-agents-and-home-assistant) | Other ways to control the same TVs |
| [Away from home](#away-from-home) | Your TV at home, over a private network |
| [When the TV doesn't answer](#when-the-tv-doesnt-answer) | What Rimokon says then, and a TV with a new address |
| [Everything Rimokon does](#everything-rimokon-does), [In scripts](#in-scripts), [The log](#the-log) | Every command, what it ends with, JSON, and what Rimokon writes down |

The windows on Linux, the Omarchy bar and the Mac app are on [a page of their own](omarchy-and-mac.md), and so are [the settings](configuration.md) and [the TV as a wireless screen](wireless-screen.md).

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

Which TV? [1-2, or a for all] 1
name for LG webOS TV OLED83C1PVA (192.0.2.20)? (one word, like living_room) [lg] living_room
setting up LG webOS TV OLED83C1PVA (192.0.2.20) as living_room
connecting (if the TV asks whether to allow this machine, accept it)...
Accept the pairing prompt on the TV...
save the speakers found (Living Room 192.0.2.40)? [Y/n]
send living_room's volume and mute to the speaker living_room? [Y/n]
your firewall (ufw) would block casting; allow the TV to reach this machine? (asks for sudo) [Y/n]
running:  sudo cat /etc/ufw/user.rules
adding:   rimokon cast (tcp+udp 8765)
running:  sudo ufw allow from 192.0.2.20 to any port 8765 comment 'rimokon: rimokon cast (tcp+udp 8765)'
done. 192.0.2.20 can now reach this machine for casting.

* living_room    lg         192.0.2.20       speaker=living_room

done. Try: rimokon status
```

- **Accept the prompt on the TV** the first time. An Android TV shows a code to type instead.
- Setup gives each TV a short name (you can pick your own, like `living_room`; names are `a-z`, `0-9` and `_`, and accented letters become plain ones), saves every speaker under its room name (folding accents there too), and asks which speaker plays each TV's sound.
- An LG without webOS, such as one of 2013 or older, and a Samsung from before 2016 are set up as TVs to cast to (`dlna`). Rimokon has no remote for them yet. If you have such an LG, [its answer helps](../CONTRIBUTING.md#a-tv-that-rimokon-cant-control-yet).
- It writes it all to `~/.config/rimokon/config.toml` ([Configuration](configuration.md#configuration)).
- It works with a host firewall on, and it is safe to run again, to add another TV, say.
- Nothing found? See [Troubleshooting](troubleshooting.md#troubleshooting); you can also give the TV's address: `rimokon setup 192.0.2.20`. `rimokon discover` just lists what's on the network.
- Your firewall may drop the answers to a search. So setup also asks the addresses near this computer one by one, for most kinds of TV and speaker. Only one search runs at a time: a second one says so and ends with 1. [How the search works](configuration.md#discovery-debugging-and-proxies).
- On Linux with `libcec` installed, it also offers the TV this computer is plugged into, over HDMI-CEC, with no network ([what that needs](install.md#a-tv-over-hdmi-cec)).

Then try:

```sh
rimokon status
rimokon tv vol 20
rimokon cast ~/Videos/some-movie.mkv
```

### Check where a command would go

`rimokon explain bedroom vol 20` says which device `rimokon bedroom vol 20` would go to: the TV, or the speaker linked to it. It goes by the same names, default TV, linked speaker and options (`-t`, `-s`) as the command itself. `rimokon explain bedroom tv vol 20` is about the TV's own volume.

`rimokon cast --plan movie.mp4` says how a video or music file on this computer would be cast: as it is, repackaged or converted, and which TV makes that necessary. With `--to den,box` or `--all` it's about several TVs. Write `--plan` right after `cast`.

Neither asks a TV or a speaker anything, and nothing changes. So some things can't be known beforehand. The plan then says that it's incomplete, and why: whether the TV still knows this computer, what a Cast device can play, or what's in a folder, a link, a playlist or a library. Addresses, links and keys are never shown.

If a TV has the same name as a scene, put `-t TV` before `explain` or `cast --plan`. With `--json`, both print [a plan for a program to read](#json-for-your-own-programs).

## LG TVs

**In the TV's settings,** turn on **LG Connect Apps** (or **Mobile TV On**) in the network settings: pairing needs it. To be turned on from here, the TV needs **Turn on via Wi-Fi** too, under General > Devices > TV Management, or under Mobile TV On.

This part is about what only an LG can do, and about its YouTube app. [Notices](#show-a-message-on-an-lg-tv), [alerts](#show-an-alert-with-an-ok-button-lg) and [activities](#activities) are for an LG only, too. You need LG's Developer Mode only for [the wireless screen](wireless-screen.md#by-hand-lg).

### YouTube playback on LG

`rimokon youtube <url-or-id>` plays a video. A TV that's off or in standby is turned on first, if its MAC address is saved. If YouTube is open on the TV and Rimokon can't connect to it, it closes the app and opens it again.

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

It works on LG TVs: their YouTube app takes a search link when it's launched. If YouTube wasn't open, it starts it and asks again once it's up (about ten seconds), unless you've switched to another app by then; if the TV is off or in standby, and its MAC address is saved, it's turned on first. Other kinds of TV can't do this, and the command ends with 2. A link isn't searched for: pasted into the remote's box, it plays (a YouTube video in the TV's YouTube app), and `--on-tv` refuses one. Without `--on-tv`, `rimokon youtube search "query"` lists the results in the terminal, one JSON line per video, with any kind of TV or none (it needs only yt-dlp).

### Screen off (LG)

`rimokon tv screen off` darkens an LG TV's panel and keeps the sound playing. While the screen is off, the TV counts as on. The Omarchy panel, the Mac menu-bar app and the phone remote say *On · screen off*, and the remote on Linux says *TV on · screen off*. Their power switch stays on and turns the TV off, and the volume still works. `rimokon tv screen on` or `rimokon tv on` brings the picture back, and so do the screen row in the Omarchy panel and the Mac app and the screen button in the Omarchy remote.

### Sound Share on LG

Sound Share is the LG's screen for playing a phone's sound over Bluetooth. While it's on, Rimokon says `Sound Share (Bluetooth speaker)`. It can't tell whether a phone is connected or the TV still waits for one. The [media keys](#media-keys) stay with the computer meanwhile.

`rimokon app "Sound Share"` opens the screen on an LG that has it, also when the TV's launcher leaves it out. `rimokon close "Sound Share"` closes it.

Some LGs don't let Rimokon close it. It then goes back to the HDMI input from before, if a remote of Rimokon's was open and saw the change in the last two minutes, and the input is still connected. Otherwise it asks you to choose one: `rimokon input` lists them. With `--home` it never changes the input. A phone may stay connected to the TV when the screen is closed, or connect again later.

Rimokon uses the same screen to play [this computer's sound on the TV](#this-computers-sound-over-bluetooth).

## Samsung TVs

Rimokon controls Samsung TVs from 2016 on. Run `rimokon setup`, choose the TV, and say yes to the question on its screen within 45 seconds. An older one can only be cast to. This has been tried with a simulated Samsung only. If you have a real one, [these checks](testing-on-a-real-tv.md#a-samsung-tv) help.

- **Turning it on from here** needs **Power On with Mobile** in the TV's network settings. `rimokon app NAME`, `rimokon youtube LINK`, the remotes' app buttons and an AI app that uses [`rimokon mcp`](#any-mcp-app-rimokon-mcp) turn it on first, and wait up to a minute for it. If nothing answers at the TV's address within about 20 seconds, Rimokon gives up: check the address, and that the TV is on the network.
- **The question doesn't come, or the TV refuses this computer:** open **Settings > General > External Device Manager > Device Connect Manager > Device List** on the TV, remove **Beam**, then run `rimokon pair` again. (That's the name Samsung TVs know this computer by, from before Beam became Rimokon. It stays, so that no TV has to be paired again.) External Device Manager is under **General & Privacy** on 2022 models, and under **Connection** on 2023 and 2024 ones.
- **A TV on a cable, or one that went from Wi-Fi to a cable,** may need `rimokon setup` once more: [why](#when-a-tv-changes-address).
- **What it can't do:** it takes no text from here, closes no app, and gives no picture of its screen. It doesn't say where a video is, and a YouTube link starts at the beginning.

**A TV that won't list its apps,** as many from 2020 on, still opens the ones whose IDs Rimokon knows. Some of these TVs give their list in Developer Mode, over Samsung's own `sdb` program. Put `sdb` from Tizen Studio on the `PATH`, connect with `sdb connect TV_IP:26101` (the address in your settings), and add `sdb = true` to the TV's table there. `rimokon apps --all` then lists its apps, and `rimokon app NAME` opens them by their names. Some apps that you installed yourself have only a Tizen ID in that list, and whether a TV opens an app by that one hasn't been tried. If yours says that it doesn't have the app, open it with the TV's own remote.

## Android TV and Google TV

`rimokon setup` pairs the TV with a code that it shows on its screen. This has been tried with a simulated TV and with Google's Android TV emulator, not with a real TV yet. If you have a real one, [these checks](testing-on-a-real-tv.md#android-tv-and-google-tv) help.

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
- **Seeking steps.** Android has no command to jump to a time, so `rimokon tv seek` presses fast-forward or rewind, checks where the app landed, and repeats, a few rounds at most. That's best effort: it gets within a few seconds of a nearby time, but an app that jumps 10 seconds a press can't cross an hour this way, so a long jump may end short; Rimokon then says where it got to (run it again, or seek in the app). An app that doesn't skip with those keys can't be sought this way, and Rimokon says so.
- **App names.** Android only gives app names to programs on the TV, so Rimokon names the apps it knows (Netflix, Plex, ...) and makes the rest from the package (`com.hbo.hbonow` is "Hbonow"); `rimokon tv apps` lists both.
- **Typing over adb** takes plain ASCII; other text goes through the remote's keyboard path.
- **Notifications** (`notify`) stay LG's: Android TV shows no pop-up for a notification posted from outside an app, and Rimokon installs nothing on the TV.

### Talking to an Android TV

Some Android TVs and Google TVs take what you say to this computer, the way they take what you say to their own remote: "play some jazz", for example. It works from Linux and from a Mac. It was tried on a simulator only, not on a real TV yet, so [your report](testing-on-a-real-tv.md#android-tv-and-google-tv) helps. On a Mac it hasn't been tried with a real microphone either.

| Where | How |
|---|---|
| In a terminal | `rimokon voice`, talk, and press Enter when you're done |
| In the terminal's remote | `rimokon remote`, press `v`, talk, and press Enter when you're done. With `RIMOKON_REMOTE_KEY_EVENTS=1` in a terminal that supports it ([which ones](#holding-a-remote-key)), hold `v` while you talk |
| In the Remote window | Hold the microphone key under Home, or `v`, while you talk. With VoiceOver on a Mac, press the key, and once more when you're done |

- **It has to be a TV that listens.** Each TV says whether it does when Rimokon connects. If yours doesn't, the Remote window has no microphone key, and `rimokon voice` says that the TV can't listen to what you say.
- **On Linux it needs `pw-record` or `arecord`.** Most desktops have one of them already, and `rimokon doctor` says whether yours does ([how to get one](install.md#what-each-program-is-for)). They record from your system's default microphone.
- **On a Mac it needs the [Rimokon app](omarchy-and-mac.md#on-a-mac-the-menu-bar-app),** in the terminal too. **Rimokon Sound**, a small app inside it, records from the microphone that **System Settings** has under **Sound**. The first time, and again after an update, macOS asks whether Rimokon Sound may use the microphone. Allow it, then talk again.
- **On Linux you can talk right away.** What you say while the TV gets ready isn't lost. On a Mac the microphone takes a moment to start, so wait until Rimokon says that the TV is listening.
- **You have half a minute each time.** Then Rimokon ends it.
- **Close the remote when you like.** The TV still hears your last word. The terminal's remote takes about two seconds to end then, and Ctrl-C ends it at once.
- **The sound goes to your TV and nowhere else.** It's encrypted on the way, as your key presses are. Rimokon never saves it and never logs it. What the TV does with it is up to the TV, as with its own remote: it may send it to Google, for example. On a Mac, once you have allowed Rimokon Sound to use the microphone, another program that you run there could have it record too. macOS shows its microphone sign then as well.

The phone remote, AI apps (`rimokon mcp`) and schedules have no command that turns the microphone on, and a scene can't have one.

### The touchpad on an Android TV

An Android TV and a Fire TV have no pointer, so in the Remote window (on Linux and the Mac) the touchpad moves the focus instead: swipe for arrow keys, click for OK, right-click for Back, and scroll a row at a time. The speed (`[` and `]`) sets how far a swipe goes for each arrow. It needs nothing extra.

The Info key (ⓘ, and `rimokon tv key info`) is a long press of OK on an Android TV, as on Google's own remotes, which have no Info key: Google TV uses it for the details and actions of what's selected. `rimokon tv key KEYCODE_INFO` sends Android's own Info key, which few apps act on. On a Fire TV the Info key is the Menu key (≡), which shows what you can do with what's selected. Over HDMI-CEC the Remote window and the phone page have no Info key, as no TV is documented to act on it.

## Amazon Fire TV

Rimokon controls Fire TV sticks, boxes and TV sets with **Fire OS**, over the TV's own ADB debugging. You need no `adb` program and no app on the TV. This was tested with Rimokon's simulator only, not with a real Fire TV yet. [These checks](testing-on-a-real-tv.md#an-amazon-fire-tv) say what to try on a real one.

### Which ones work

Fire OS is made of Android, and Rimokon needs that. The newest sticks run Vega OS instead. That isn't Android, so Rimokon can't control them:

| Model | Model number |
|---|---|
| Fire TV Stick 4K Select (2025) | AFTCA002 |
| Fire TV Stick HD (2026) | AFTCL001 |
| Fire TV Stick 4K, 3rd generation (2026) | AFTCR001 |

These are the ones with Vega OS in [Amazon's table of devices](https://developer.amazon.com/docs/device-specs/device-specifications-comparison-table.html) on 2 January 2027. To see what yours runs, open **Settings > My Fire TV > About** on it: the version of Fire OS begins with 5, 6, 7, 8 or 14, and that of Vega OS with 1 or 2. `rimokon setup` knows these three sticks and says it too.

### Set it up

Turn on the TV, run `rimokon setup` and choose the Fire TV. Setup finds it also while ADB debugging is still off. It says what to do on the TV and waits for you, up to 10 minutes:

1. Open **Settings > My Fire TV > Developer Options** and turn on **ADB Debugging**. On some models, My Fire TV is called Device.
2. If there's no Developer Options, open **About** beside it and press the select button 7 times on the TV's name, the first line. Then go back one screen.
3. The TV asks whether to allow this computer. Tick **Always allow from this computer** and choose **OK** within 2 minutes.

If the search misses the TV, run `rimokon setup <its address>`. The address is under **Settings > My Fire TV > About > Network**. Each computer that controls the TV is allowed there once.

### What you can do

- `rimokon remote` opens the terminal remote, and the remote window, the bar, the phone page and the Mac app work too. Their touchpad moves the focus, as [on an Android TV](#the-touchpad-on-an-android-tv).
- `rimokon app netflix` opens an app by its name, and `rimokon app com.example.app` by its package. `rimokon apps --all` lists the apps in the TV's launcher.
- `rimokon youtube VIDEO_ID` plays a video in the TV's YouTube app. A YouTube link that goes to [several TVs](#one-video-on-several-tvs) opens there too. `rimokon type 'the big race'` types into the field on screen: unaccented letters, digits and signs, as the TV takes no others this way.
- `rimokon tv playing` says what plays, in apps that tell the TV, and `rimokon tv seek 12:30` goes there, in the steps that the app's own fast-forward and rewind have.
- `rimokon shot` saves a picture of the screen, and `rimokon peek` shows the screen in a window. Protected video (Netflix, say) is black in both.
- `rimokon off` puts the Fire TV to sleep, and `rimokon on` wakes it. With HDMI-CEC on in both, the TV that a stick is plugged into may go off and on with it. If only that TV is off, try `rimokon key home`.
- `rimokon vol up`, `rimokon vol down` and `rimokon mute` work on all of them. A stick hands the volume keys to the TV or soundbar it's plugged into, and doesn't know how loud that is. Only a TV set with Fire OS 6 or newer shows its level and goes to one (`rimokon vol 8`).

Casting files, switching inputs, messages on the screen and holding a key don't work on a Fire TV.

### When something is wrong

| Rimokon says | What to do |
|---|---|
| `ADB debugging is off on the Fire TV …` | Turn on ADB Debugging again (the steps above). If another device has that address now, run `rimokon setup`. |
| `the Fire TV hasn't allowed this computer yet` | Run `rimokon pair` and choose OK on the TV. |
| `nobody allowed this computer on the Fire TV` | Nobody chose OK within 2 minutes, or somebody chose Cancel: the TV doesn't say which. Run `rimokon pair` again. |
| `the Fire TV refused this computer` | The TV ended the connection while it asked. Run `rimokon pair` again and choose OK. |
| `the Fire TV didn't answer` | The TV is off, isn't connected or has another address. Turn it on with its own remote and try again. |

If the TV asks each time, *Always allow from this computer* wasn't ticked: run `rimokon pair` once more. With Fire OS 8 and 14 the TV may also ask again after 7 days in which this computer didn't connect, as Android does.

### What to know about ADB debugging

ADB isn't encrypted: whoever can read the traffic in your network sees what you type on the TV. A computer that you allow can also install apps there and see the screen. Use it only in a network that you trust. Rimokon makes a key of its own for each Fire TV, in `~/.config/rimokon/keys/`, which only you can read. To end all access, turn off ADB Debugging on the TV.

## Roku TVs and players

Run `rimokon setup` and choose the Roku, or give its address: `rimokon setup <host>`. There's no pairing. If the Roku refuses commands, turn on **Settings > System > Advanced system settings > Control by mobile apps** there. All of this has been tried with a simulated Roku only.

- `rimokon remote` opens the terminal remote. `rimokon key home` presses a key, `rimokon key --hold 1s right` holds one, and `rimokon type 'The big race'` types into a search box that's open on the TV.
- `rimokon apps --all` lists the channels that are installed, and `rimokon app netflix` opens one. `rimokon youtube VIDEO_ID` plays a video if the YouTube channel is installed. A YouTube link that goes to [several TVs](#one-video-on-several-tvs) opens there too.
- On a Roku TV, `rimokon input` lists the inputs, `rimokon input 2` switches to HDMI 2, and `rimokon off` puts the TV in standby. To be turned on from here, it may need **Fast TV Start** in its settings. A streaming player has no inputs, and is always on.
- `rimokon vol up` and `rimokon vol down` go a step. A Roku never says how loud it is, so Rimokon can't set a level. Its mute key turns the sound off or on, whichever it isn't, so `rimokon unmute` goes a step up and a step down instead. During [quiet hours](configuration.md#volume-limits) only turning down works.

A Roku takes no cast files: pick another TV for those. What goes to it isn't encrypted, and it obeys whoever is in your network, so use it in a network that you trust.

## Several TVs and speakers

Set up as many TVs and speakers as you have. `rimokon setup` offers to do all the TVs it finds at once, and saves each speaker. `rimokon setup <speaker ip>` adds a speaker, also with the TV off, and offers to link it to the current TV. Commands go to one TV, the current one, and to the speaker linked to it:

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

**Names.** If a name isn't set up, or is the start of several, Rimokon lists the TVs there are (or the ones that match), changes nothing and ends with 2. In a script, write `=` before the full name: `-t =living_room`, `-s =kitchen`, `rimokon use =living_room`. When that one is gone, no other with a similar name is taken instead. `rimokon use` and `rimokon forget` work even when the current TV in your settings is gone, so they can put that right.

**Linking** doesn't move the TV's sound. The speaker must already play it: an HDMI ARC soundbar or receiver, or a speaker that the TV streams to. `rimokon link` only has `rimokon vol`, `mute` and `unmute` go to that speaker. Without a linked speaker they control the TV's own.

**Only speakers, no TV?** That's a complete setup. `rimokon vol`, `mute` and `unmute` go to the first speaker, and `-s` picks another. The Mac app, the Omarchy panel and the Linux remote start on the first speaker too, without a TV's controls.

**All of them at once:** `rimokon status --all` shows every TV and speaker in one table. It asks all of them at the same time and waits three seconds at most. It searches for nothing, wakes no TV and opens no app.

- A dash (`-`) means that the device didn't say. `no answer` means that Rimokon couldn't read the device. Then *last seen* says when it last could.
- Only a device that says so itself is shown as off. A DLNA player or a Cast device that answers doesn't tell whether the screen is on.
- An LG is asked for its power and its app only if it took this computer's key in the last 7 days. If it has forgotten the key since, a question may flash on its screen. Rimokon asks no further then.

**A speaker's own commands.** `rimokon speakers` lists your speakers with their kind. A Sonos, a Denon or Marantz and a Yamaha need nothing extra, as Rimokon speaks to each itself. `rimokon sonos` has more for a Sonos: `volume`, `relative_volume`, `mute`, `playback`, and `state`, `play`, `pause`, `stop` and `track`, which go to the whole group that the room is in. Other Sonos commands are handed to the `soco-cli` program, if you have it.

On the Omarchy bar, the name at the top of the panel opens a list once there's more than one TV or speaker: picking one there changes what the panel controls, and **Make … the default** does what `rimokon use` does ([more](omarchy-and-mac.md#on-the-omarchy-bar)). Scenes can name TVs too: `-t bedroom tv off` works as a line there.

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
stays on.) The phone page has it only while something can move, and none of
them has it for a live stream.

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

## Apps, keys and the screen

`rimokon remote` is the remote in the terminal, and on Linux `rimokon remote --window` opens one in a window. The windows, the Omarchy bar and the Mac app are on [a page of their own](omarchy-and-mac.md).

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

`rimokon app NAME` opens any app the same way, favourite or not. `rimokon apps --all` lists the apps on the TV (`--json`: `[{"id", "title"}]`), and on LG `rimokon app` alone does too. On LG those are the apps in the TV's launcher; it can leave out Home and the HDMI inputs. On Samsung it's the TV's own list. Many of them give none: then Rimokon says so, and there's [another way](#samsung-tvs) to get it. On Android TV it needs network debugging (`rimokon tv adb setup`) and lists the apps with a TV launcher entry (before Android 9, the apps installed beside the system's); without it, `rimokon apps --all` lists only the apps Rimokon knows by name, and `--json` fails.

You can also give a part of the name, or the app's ID. On LG, `rimokon app com.webos.app.home` opens Home even when it isn't in the list. A name or ID that matches exactly comes first, then a part of a name. A word with a dot in it that no name has is taken as an ID, exactly as you typed it.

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

### Holding a remote key

On Android TV and Samsung, hold an arrow to move through a list, or hold OK, Home or Back for the app's long-press action. Rimokon tells the TV when the key goes down and when it comes up, and the TV repeats it by itself. For example, `rimokon key --hold 1s ENTER` holds OK for one second. Choose a duration up to 30 seconds. Ctrl-C releases the key early. The command works on a Roku too; the remotes below hold keys on Android TV and Samsung only. All of this has been tried with simulated TVs only. If you have a real Samsung, [these checks](testing-on-a-real-tv.md#a-samsung-tv) help.

The Remote window, on Linux and on the Mac, handles holds with the mouse and keyboard. On a TV without long presses, an arrow or the TV's volume buttons repeat while held. In Kitty or another terminal that supports the Kitty keyboard protocol's key-up events, run `RIMOKON_REMOTE_KEY_EVENTS=1 rimokon remote` for Android TV or Samsung. A quick press sends one tap. The first keyboard repeat starts a hold, and letting go or leaving the window ends it. Other terminals keep the usual taps. Volume changes remain separate steps, each subject to the TV's volume limits.

The [phone page](#from-your-phone) holds a key while your finger stays on it. On a TV without long presses, an arrow repeats there too, and any other key goes once. Each tap of its volume buttons is one step, and a guest's page takes taps only. If the phone goes away meanwhile, Rimokon lets go of the key within three seconds.

### Closing an app

`rimokon close netflix` closes an app on an LG, a Fire TV, and an Android TV with [network debugging](#android-tv-network-debugging-adb).

On an LG, the TV goes back to what was on before, an app or an HDMI input, if Rimokon opened the app over it in the last 12 hours (with `rimokon app`, `rimokon youtube` or `rimokon open`). If the TV didn't say what that was, or doesn't open it again, it shows its Home screen, as when you close an app with its remote. `rimokon close --home netflix` always goes to Home. Closing an app that runs in the background changes nothing on the screen. Rimokon keeps what was on before in `~/.local/state/rimokon/lg-previous.json`, which only you can read.

### See the TV's screen from the laptop

On an LG TV, a Fire TV, or an Android TV with [network debugging](#android-tv-network-debugging-adb), `rimokon shot` saves a screenshot to `~/Pictures` (`rimokon shot - | wl-copy` copies it instead), and `rimokon peek` opens a window that follows the TV's screen at about one frame a second (it needs `mpv` with `--input-ipc-client` support). The camera and eye buttons at the top of the Remote window do the same. The TV hides protected video (Netflix, Prime Video, live TV, HDMI inputs) from both, so those come out black.

### Check the TV panel visually

`rimokon test-screen` helps you look for burn-in, uneven areas and dead or stuck pixels. It fills the TV's screen with white, greys, red, green, blue, black and a moving gradient, which FFmpeg makes. Type `next` or `prev` and Enter to go through them, and `stop` or Ctrl-C to end. A colour stays for an hour at most, and the gradient plays for 30 seconds. You do the looking: Rimokon can't see the panel, and doesn't repair it.

It works with TVs that take video over DLNA or Google Cast. The TV has to be on. If it says it's off, or a Chromecast says so of its TV, Rimokon shows nothing and tells you how to turn it on. It asks before each colour, so a TV that you turn off meanwhile stays off. Finish any cast first, and run `rimokon cast quit`. Your queue and the places where you stopped stay as they are.

**At the end,** an LG goes back to the app or input from before, and so does an Android TV that says what was on. It doesn't go back to the place in a video. On other TVs, choose the input or app yourself. If somebody has started something else on the TV, the check ends and leaves that on. If the TV doesn't say any more what it shows, Rimokon tells you, and stops the colour only if it can still see that it's on.

On an LG, `rimokon test-screen --panel-care` opens the TV's settings, where you find the page for OLED or panel care if your model has one. You decide whether the TV runs its own care.

## Speakers and volume

Which device `rimokon vol` goes to, the TV or a speaker, is said in [Several TVs and speakers](#several-tvs-and-speakers).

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
| HEOS | None: its protocol has no command for them |

Write a mode's short name with underscores, such as `sci_fi` for `sci-fi`. An unknown name changes nothing. After setting a mode, Rimokon asks the speaker for it again, and says so if it isn't the one you asked for. For `movie`, `music`, `game`, `auto`, `standard`, `dolby_digital` and `dts_surround`, a receiver picks one of its own modes by what's playing, and Rimokon prints which.

The same line works in a scene. In an [activity](#activities) the old mode comes back at the end, if the mode is still the one that the activity set. For that, Rimokon first checks that it can set the old mode again. A receiver may be in a mode that it picked for the film, such as `DTS NEO:6 C`, and that it doesn't take by name: choose one from its list before you start. Rimokon also has to know the device again later. If it can't, it leaves the mode alone.

A TV's own sound and picture modes are something else. Nobody has tried them yet: `rimokon tv sound-mode` and `rimokon picture-mode --list` say so, and end with 2.

All of this has been tried with simulated speakers only. [How to check a real one, and put its old mode back](testing-on-a-real-tv.md#a-yamaha-musiccast-or-denonmarantz-ip-control-receiver).

### Denon and Marantz AV receivers

Rimokon controls a Denon or Marantz receiver over its **IP Control** (TCP port 23), also a model without HEOS. This has been tried with a simulated receiver only. One that you set up as a HEOS speaker can stay that way.

Turn on **Network/IP Control** (*Always On*) in the receiver's settings. Then run `rimokon setup` and choose it. If the search doesn't find it, give its address: `rimokon setup <ip>`. There's no pairing, and nothing else to install.

```sh
rimokon -s avr vol
rimokon -s avr vol -35.5dB
rimokon -s avr vol up
rimokon -s avr mute
rimokon -s avr speaker power on
rimokon -s avr speaker input TV
rimokon -s avr sound-mode direct
```

**The volume is in dB**, as on the receiver's display. A level needs the `dB` and goes in half steps from `-79.5dB` to `+18dB`; `min` is the lowest. Above 0 the plus sign is needed too: `vol 5dB` is refused, because a forgotten minus sign could make it very loud. `up` and `down` go half a dB. Choose a level that suits your speakers, as the receiver's own limit may be lower. The Omarchy panel, the Linux and Mac apps and the phone remote show the dB as well, with buttons instead of a slider.

**The TV can turn it on.** In the settings, link the receiver to the TV and say which of its inputs the TV is on:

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

After `rimokon on` has turned the TV on, it turns on the receiver too, if that was in standby, and chooses the input. If the input can't be chosen, Rimokon says so and leaves the receiver on. `rimokon off` doesn't turn it off: `rimokon -s avr speaker power off` does. For this, both need an IP address in the settings, not a host name. (A TV over HDMI-CEC needs its adapter and its logical address instead.)

Your yes counts for these two devices only. If you set up another TV or receiver under the same name, or link another speaker or input, Rimokon takes the yes back, and you write it again. Where it can't change your settings, as with home-manager, it refuses the new device until you have changed them.

Some receivers take one IP Control connection at a time. If Rimokon can't connect, close other apps that control the receiver. Rimokon closes its own connection after each command.

### Volume limits and app startup levels

Rimokon can keep the volume down at night. Set the loudest volume for a TV or speaker between two times, and every command, scene and remote of Rimokon's keeps to it: a request for more is refused, with the highest level allowed. You can also give an app the volume it starts with. [How to set them, and what's different on some devices](configuration.md#volume-limits).

## Casting

`rimokon cast` plays videos and music on the TV: files and folders of this computer, links, and what's on a media server. `rimokon cast pause`, `resume`, `seek 12:30`, `next` and `stop` control it, `rimokon cast add another.mkv` puts one more into the queue, and `rimokon help cast` has the rest. The Cast window does the same with the mouse: `rimokon cast --window` opens it on Linux, and the menu bar on a Mac. The TV usually fetches the video from this computer, so leave that on meanwhile.

### While a video is cast

- **The order of the queue:** `rimokon cast move 1 3` moves the first video to the third place. (`rimokon move` is for [another TV](#move-playback-to-another-tv).)
- **The ends of the queue:** at the last video or song, `rimokon cast next` says `there's nothing after this one in the queue` and ends with 1. That one goes on. `rimokon cast prev` goes back to the start of one that has played for more than ten seconds, and otherwise to the one before it. If the first one waits for `rimokon cast resume`, `prev` plays it from its start.
- **A jump on an LG TV** can land some seconds before the time you asked for, because the TV can only start at certain pictures of the video (keyframes). `rimokon cast status` then shows where the TV really is. If a jump forward, such as `rimokon cast seek +10`, lands before where you were, Rimokon tries once more. With several TVs it doesn't, so that they stay together.
- **A jump the TV refuses:** the command says `the TV didn't take the jump` and ends with 1. With several TVs it names them. The video goes on where it was. A jump made while the video is starting waits until it plays, and the command has ended by then. If the TV refuses it, the video plays from its start, and `rimokon cast status` says `The TV didn't take the jump to 3:20` until your next command. So do the Cast window and the remote window on Linux, both windows on the Mac, and the phone page. It's the same for the place a video was to resume from, which stays saved until the video has come past it.
- **A jump while the video is paused:** an LG TV takes none then, and other TVs may not either. Rimokon keeps the place, and the TV goes there once the video plays again, however you resume it. The command says so and ends with 0. Until then the TV keeps its picture. `rimokon cast status` shows the new place, and says that the video goes on from there. So do the Cast window and the remote window on Linux, both windows on the Mac, the phone page and the Omarchy panel. Another jump replaces it: `+10` and `-10` count from the new place. A stop or another video forgets it. If the TV refuses the jump once it plays, too, the video goes on from where it was paused, and `rimokon cast status` says so as above. With several TVs, those that do take it go there at once. The command names the ones that go there later, and `rimokon cast status`, the Cast window and the phone page say it of each.
- **A pause that comes too late:** if the video is already over when you pause it, in its last second say, the queue stops at the next video, paused, until you resume it. It waits for as long as that takes, also after `rimokon cast quit` or a restart of the computer: `rimokon cast resume` starts it on the TV it was on, `rimokon cast add` only adds to the queue, and `rimokon cast stop` ends the wait. If that TV isn't in the settings any more, `resume` says so and uses the default one. While it waits there's nothing to jump in, so the cast windows offer no jump then. That goes for a pause made with Rimokon. After one from the TV's own remote the queue goes on, because Rimokon can't tell that from a TV that says it's paused at the end of each video.
- **A TV that's turned off between two videos:** the queue doesn't turn it on again. It stops at the next video, and `rimokon cast status` says `The TV was turned off`, or `Lost the TV` if the TV doesn't answer any more. `rimokon cast resume` turns the TV on and starts that video. Over Google Cast this needs a device that says whether its TV is on: with one that doesn't, or that always says it's off, the next video can turn the TV on again.
- **Somebody else's video:** if another phone or computer starts a video on the TV while the queue's next one is being prepared, theirs plays on. The queue stops there, and `rimokon cast status` says `Something else was started on the TV`. A video you ask for (`rimokon cast FILE`, `next`) still replaces what's on. Over DLNA, Rimokon can only see what was sent to the TV's player, not what plays in one of the TV's own apps.
- **An LG that's off:** in standby it can take a video, and would play it with its screen off. So Rimokon asks it first, and turns it on before it sends anything. If it stays off, nothing is sent, and `rimokon cast` says so.
- **An LG that has just woken:** its player needs a moment more. Rimokon shows "Waiting for the TV's player…", for up to a minute, and sends the video as soon as the player answers.
- **After an update of Rimokon,** `rimokon cast add another.mkv` first goes on with the video that was playing, and adds yours once that plays. If it can't, yours isn't added. `rimokon cast status` says what's playing. A broadcast that the older version still plays goes on, and takes nothing more: end it with `rimokon cast stop`.

### Where each video was stopped

Rimokon remembers where you stopped each video that you cast from this computer, also after it left the queue, and goes on from there the next time. It starts over if you stopped in its first 30 seconds, or in its last 5% (a minute at most), when it counts as watched.

- `rimokon cast --from-start movie.mkv` plays it from the start this once, whatever is remembered, also a place that Jellyfin or Plex keeps or the time in a YouTube link. It works with `rimokon cast add`, `--folder` and `--to` too. In the Cast window, choose **Play from start** (`0` on Linux) next to a video that would go on.
- `rimokon cast --at 1:02:03 movie.mkv` starts it there this once (`--at 90` is 90 seconds in). With several videos, only the first starts there. It works with `rimokon cast add` and `--to` too.
- `rimokon cast history` lists the last 1,000 videos, the latest first: when, how far, and what. Music is in it too, as `played` where a video is `watched`. It shows a file by its name without its folder, and never a link's address.
- It isn't [`rimokon cast recent`](#recent-plays), which is off until you turn it on, and lists every play with its time and its TV or speaker for 30 days.
- `rimokon cast history --clear` forgets them all. A video that's playing is saved again, so stop it first if the list is to stay empty. Your Jellyfin or Plex server keeps its own places.

If another file has taken a video's path, the new one plays from its start, and `rimokon cast status` says so.

The places are in `$XDG_STATE_HOME/cast/positions.json` (normally `~/.local/state/cast/positions.json`), which only you can read. The file has the full paths and links, since that's how a video is found again. None of it goes in the log or anywhere else.

### Subtitle timing

For a video with subtitles on one TV, `rimokon cast sub-offset +0.5` shows them half a second later, and `-0.5` half a second earlier. `reset` goes back to how they were. The Cast window on Linux has the same controls. `rimokon cast status` shows the timing, and whether it still waits to be used.

The TV takes the new timing when it loads the video the next time. To have it now, run `rimokon cast stop` and then `rimokon cast resume`, or press **Stop** and then **Play** in the Cast window. The video goes on where you stopped it, but for [its beginning and its end](#where-each-video-was-stopped). If you'd rather keep watching, a jump has it loaded again too, when the video is converted for the TV.

Your file stays as it is, and each new video starts with its own timing.

### HDR when casting

A TV that can play an HDR video as it is gets it as it is, also when Rimokon repackages it or converts only its sound. `rimokon cast --plan movie.mkv` says, without asking the TV, whether the picture has to be encoded again.

When it has to be:

- **It stays HDR** when a TV gets it over DLNA and your graphics card encodes HEVC (up to 4K).
- **It's mapped to SDR**, at 1080p at most, on a Cast device, on a computer without such a graphics card, and with `--transcode`. Its brightness and colours are fitted to an ordinary picture, so it doesn't look grey.

If a video plays but looks dim or grey, your TV may not show HDR: try `rimokon cast --transcode movie.mkv`. The file stays as it is.

Mapping needs an [FFmpeg](install.md) with `zscale`, `tonemap`, `setparams`, `format` and `sidedata`. Without them the video still plays, with dull colours, and `rimokon logs` says why. The processor does this work, even with a hardware encoder, so a slow computer may not keep up.

Rimokon goes by what the video says of itself: PQ (HDR10, HDR10+) or HLG. A Dolby Vision link that names neither is left alone.

### Recent plays

`rimokon cast recent` lists what was played, with the time, the TV or speaker, and the title. This is **off by default**. `rimokon cast recent enable` turns it on for this computer. It then keeps up to 128 plays for 30 days: one for each TV or speaker, once it really plays.

- `rimokon cast recent remove ID` takes one out, by the ID that `rimokon cast recent --json` gives.
- `rimokon cast recent clear` empties the list, and goes on recording.
- `rimokon cast recent disable` stops recording and keeps the list. With `--purge` the list goes too.

The file is in `$XDG_STATE_HOME/cast/recent/` (normally `~/.local/state/cast/recent/`), and only you can read it. It can have the whole path or link of a video, with a key that's in the link. The list shows neither.

The places where you stopped are something else: [`rimokon cast history`](#where-each-video-was-stopped) has one line a video, and is always kept.

### Casting web links

`rimokon cast LINK` plays a video from a page that yt-dlp knows, or from a link straight to a file or a stream.

- **Cookies.** Some sites give yt-dlp cookies that go with a video. Rimokon sends each one only to the host that it's for, also when the site passes the video on to another one. If parts of a video are on a host that wants a cookie which isn't for it, the video doesn't play. The cookies never go on a command line, into the status or into the log.
- **Videos in many small pieces.** Some sites have their best version in a form that can't be cast, called segmented DASH. Rimokon then asks yt-dlp once more, for a version of the same video that can. It tells you, and the log, when that one has a lower resolution or frame rate, or isn't in HDR. If there's none, it says that it can't play the link.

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

`rimokon library search arrival` finds movies and episodes (a show brings its episodes), and `rimokon library recent` lists what was added last. A search that starts with `-` goes after `--`: `rimokon library search -- -30-`. With `--stdin`, it's read from the first line of the standard input, so that it doesn't show up in the list of processes. `rimokon library continue` lists what you were watching and didn't finish, with the place where each was stopped. The Cast windows show those first, before what was added last.

Copy the whole ID from the first column, including the library name, to replace `<id>`:

```sh
rimokon cast --library <id>
```

To play an episode and the rest of its season, replace `<id>` with that episode's whole ID:

```sh
rimokon cast --folder --library <id>
```

From Jellyfin, when the TV can play the file as it is, it fetches it from the server itself, so seeking is as quick as with a file of your own. Everything from Plex comes through this computer, so that no TV gets the key to your Plex server. So does anything else, and anything from an `https://` server (TVs' players rarely speak HTTPS) or one added as `localhost`, and it is converted as for a link where the TV needs that. External subtitles come along. Playing an item again resumes where it was stopped last, in Rimokon or on the server, whichever is later. (Rimokon doesn't report your position back to the server, so your Plex or Jellyfin app doesn't know where a cast was stopped.) In the Cast window on Linux and the Mac, the switch above the search box picks *This computer* or a library (`l` on Linux), and the search goes to the server.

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

### From a DLNA media server

A NAS or router can share its videos over DLNA, without Jellyfin or Plex. Rimokon finds them there and plays them on a TV. This has been tried with a simulated server only.

```sh
rimokon library discover dlna
rimokon library add dlna http://<server>:8200/description.xml --name nas
rimokon library search --library nas "Arrival"
```

The first command lists the servers in your network, with the address that the second one needs. If you know the address, you can leave it out. In the Cast window, choose **nas**: open a folder, play what's in it, or type a title to search the whole server. The arrows go up, or to the next page.

On the command line, `browse` goes through the folders. Each line begins with an ID: a folder's is for `--container`, and a video's, with `library:` in front, is for `cast`. The ones here stand for those in your list:

```sh
rimokon library browse --library nas
rimokon library browse --library nas --container '<folder-id>' --limit 25
rimokon cast play 'library:nas:<video-id>'
rimokon cast add 'library:nas:<video-id>'
rimokon cast play --folder 'library:nas:<video-id>'
```

The last one plays that video and then the ones after it in the folder. With the folder's ID instead, it begins with the first. A page has 50 lines, or as many as `--limit` says, up to 200. The end of a page says how to get the next one.

- **Searching** uses the server's own search if it has one. Otherwise Rimokon looks through the folders, for 20 seconds at most. If it doesn't find a video, open its folder.
- **What was added last** isn't something that DLNA tells, so `rimokon library recent` leaves these servers out.
- **Subtitles** come along if the server has them as text with the video. The video goes on from where you stopped it, as others do.
- **Use a server without a password, in a network that you trust.** Its videos and subtitles have to come from the same address and port as its description. If you see no videos, look whether the server uses a second port for them.
- **This computer has to stay on** while a video plays, and needs FFmpeg, unless it's a plain MP4 on a server with a private IP address. The TV fetches that one from the server itself.
- **If another server has taken the address,** nothing is played from it. Add the server again at its new address.
- **With settings that Rimokon can't change,** write the library into them yourself. Without its `server` ID, which `rimokon library discover dlna --json` shows, you can look through its folders, but not play.

### From the browser

The **Send to TV** extension, for Firefox and Chrome (and Edge, Brave and other Chromium browsers), sends the page you're on to the TV in a click: a YouTube video, any site yt-dlp plays, or a plain video file. Its button picks the TV and plays now or adds to the queue, and on a YouTube video it can start where you are. Right-click a link or a video for **Send to TV** or **Add to the TV's queue**.

It goes through `rimokon web`, so that must be running, on this computer or another one on the Wi-Fi:

1. Load the extension from the repo's [`extension`](../extension/README.md) folder (it isn't in the add-on stores yet): in Chrome, `chrome://extensions`, **Developer mode**, **Load unpacked**; in Firefox, `about:debugging`, **Load Temporary Add-on**, `extension/manifest.json`.
2. Run `rimokon web` and paste the link it prints into the extension's options page. It checks the link and lists your TVs.

When `rimokon web` isn't running, the extension says so (*start it with `rimokon web`*); after `rimokon web --new-token` it says the pairing was rejected, and you paste the new link. The key stays in the browser's extension storage and goes only to the `rimokon web` you paired, in a header; the page's link goes in the request's body, and `rimokon web` hands it to `cast` on stdin, never on a command line. The extension asks for no access to your sites: only to the tab you click it on, when you click.

**The bookmarklet**, for a browser without the extension: after pairing, the options page shows a **Send to TV** link to drag to the bookmarks bar. Clicking it opens a small window from `rimokon web` with the page and the same choices. It carries no key: open `rimokon web`'s link once in that browser, which signs it in as it does a phone.

Scripts can use the same endpoint, `POST /cast` with the key in the `X-Rimokon-Token` header and a JSON body `{"url": ..., "mode": "now"|"queue", "tv": NAME, "start": SECONDS}` (or `"all": true` instead of `tv`: every TV at once); [the extension's README](../extension/README.md#the-api-it-uses) has the details. A YouTube link's own `t=` (`t=90`, `t=1m30s`) also works with `rimokon cast`: the video starts there.

### Cast local music

```sh
rimokon cast song.mp3
rimokon cast ~/Music/album
rimokon cast --folder ~/Music/album/track2.m4a
rimokon cast pause
rimokon cast seek 0:30
rimokon cast next
```

Local music has the same queue, controls and [remembered place](#where-each-video-was-stopped) as video. A song can also play on [several TVs](#one-video-on-several-tvs) at once, and a song or an album on [several Sonos speakers](#one-song-on-several-speakers). A folder gives its video and music files, track 2 before track 10, without hidden files or subfolders. MP3, and AAC in M4A, go to the TV as they are, with the cover that's in them. So do FLAC, WAV, Ogg Vorbis, raw AAC and WMA to a DLNA TV that says it plays them. Other audio, such as Opus and AIFF, is converted to stereo MP3 with ffmpeg on the way, and `--transcode` does that to any file. An LG gets WAV instead of MP3, as it doesn't play an MP3 that's still being made.

The TV is told each song's title, artist and album, from the file's own tags, and where to fetch its cover: the picture in the file, or else one beside it that's called `cover`, `folder` or `front` (`.jpg`, `.jpeg` or `.png`). That's so for converted files too. A file without a title goes by its name, and so does one whose title isn't readable, as in some older Arabic or Russian files. What the TV shows of all this, and whether it goes on to the next track with its screen off, is up to the TV. `rimokon cast status`, the Cast windows, `rimokon web` and your media keys' player show the title and the artist as well. Songs that wait in the queue go by their files' names until they're played. Subtitles are for video only.

**What a real LG did** (an OLED C1, on 2 January 2027). It played MP3, FLAC, WAV, Ogg Vorbis, raw AAC and WMA files. AAC in an M4A wasn't among them. The TV showed its own music player, with the file's name, a note and a time bar. Rimokon sends the title, the artist, the album and the cover since then, and nobody has looked at those on a real TV yet. After about two minutes the TV's screen saver covered the player. The music went on under it, and so did the queue. It was quiet for 9 to 11 seconds between two songs. Other TVs and Google Cast devices have only been tried with simulators.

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

Radio stations, the sound of a video and [web links](#casting-web-links) work too. It's always only the sound, so `--speakers` needs no `--audio`.

**Speakers or TVs, not both.** A command that names TVs and speakers is refused, and nothing changes. There's also only one cast at a time: a new one on a TV ends the one on the speakers, and the other way round.

**It asks before it changes a group.** Sonos speakers that play the same are a group. Rimokon makes the rooms that you name one group for as long as the cast lasts. If that takes a room out of another group, or if something else plays in one of these rooms, it says so first:

```text
$ rimokon cast --speakers kitchen,bath song.mp3
kitchen and bath play together until this is over.
bath leaves office, which goes on without it.
Go on? [y/N]
```

A room that you didn't name never plays your song, and what it plays goes on. Each speaker keeps its own volume, so turn a loud one down first.

**The old groups come back** after the last song, after `rimokon cast stop`, when you cast to a TV, and when a song can't start. What a room played before doesn't start again by itself. If somebody has changed one of these groups since, in the Sonos app for example, it stays as it is now. If somebody plays something else on these speakers, your cast ends, theirs goes on, and the speakers stay together. `rimokon cast status` says so each time.

If Rimokon or the computer stops in the middle, `rimokon cast status` says which groups are still changed. `rimokon cast stop` puts them back, and so does any other cast.

**In a script** nobody is there to answer. The command then says what it would change, does nothing, and [ends with 3](#in-scripts). `--yes` says yes to everything. With `--json`, the question comes as JSON: `rooms`, `groups` (whether a new group is made), `leaves`, `stops` and a `key`. Give the command again with `--yes=KEY` to say yes to just that. If something else would change by then, it asks again. `rimokon cast speakers kitchen,bath --json` prints the same JSON and never plays anything. `resume`, `toggle`, `next`, `prev`, `jump` and `restart` may ask too, when they start a queue again after its groups have gone back. They don't ask twice about the same change.

MP3, AAC in M4A, FLAC, Ogg Vorbis and WMA go to the speakers as they are, in stereo and up to 48 kHz. Everything else is converted to MP3 with FFmpeg on the way.

**Let the speakers in.** They fetch the sound from this computer. If its firewall (ufw) is on, run `rimokon firewall --speakers kitchen,bath` once, or `--all-speakers`. It shows each command before it asks for your password. `rimokon firewall remove --speakers kitchen,bath` takes the rules away.

In the [Cast window](omarchy-and-mac.md) on Linux, pick the speakers above the search box. On a Mac, pick them in the **Play on** menu of its Cast window. On the [phone remote](#from-your-phone), paste a link and tap **On speakers**. All three show the question and wait for your answer.

It has been tried with simulated Sonos speakers only. HEOS and MusicCast speakers can't do this yet.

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

### One video on several TVs

A broadcast plays one video or one song, from a file or a link, on several TVs at once, whatever their make:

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

When some TVs can't follow a jump or a re-sync, the others do. The command then names those that stayed as they were, and ends with 1.

An LG's YouTube may [ask who's watching](#youtube-asks-whos-watching) first. `rimokon cast status`, the Cast window and every phone page then say that it waits for an account. If nobody chooses one within a minute and a half, the video is cast to that TV instead. Otherwise that TV may be behind the others by as long as it waited, and `rimokon cast resync` takes it to where they are.

A TV that's turned off, or that leaves its YouTube app for half a minute, is out of the broadcast. `rimokon cast status` says why, and the others play on. While its video is paused, a screen saver may cover it. So only an app that Rimokon knows, such as Netflix, an HDMI input or an LG's live TV counts as leaving then. Once no TV plays the video any more, the broadcast ends by itself. When Rimokon can't tell that the video has ended on a TV, that TV's line says so. Its part is over when the others are done, or 10 minutes after the video's length has passed. An LG may show a notice when Rimokon connects to its YouTube app.

One video on several TVs has been tried with simulated TVs only, and so has what each of them does in its own YouTube app. Both still have to be checked on real ones.

A TV that starts late (one that had to be woken, or was slow to answer) joins where the leader is, not at the start: a file seeks there once it plays, and a converted video gets a conversion of its own from that point, as the shared one has moved on. A TV still getting ready when the broadcast is stopped never starts, and one getting ready while it's paused waits, then joins on resume. If the conversion fails partway, the TVs playing it say so (failed, not finished), and the place is kept for next time.

The TVs aren't kept in step frame by frame: each buffers on its own, so expect a second or two between them. `rimokon cast resync` seeks every TV to where the *leader* is: the first TV in `--to`'s order (or in your settings, for `--all`) that's playing. One in its own YouTube app leads only when no other TV can. A converted stream starts again from that point on every TV.

A broadcast has no queue, and `rimokon cast next` and the like say so. It takes no folder, and nothing from a library (Jellyfin, Plex). It ends when you cast something else, to one TV or to speakers.

In the [Cast window](omarchy-and-mac.md) on Linux, pick the TVs above the search box, or **All TVs**. On a Mac, pick them in the **Play on** menu of its Cast window. On the [phone remote](#from-your-phone), paste a link and tap **On all TVs**. Its Send to TV page has **All TVs at once**. All of them offer a Fire TV and a Roku once you paste a YouTube link, and say that the TVs aren't in step.

## Messages on the TV

A full-screen message works on a TV that takes video over DLNA or Google Cast. An LG can also show a small notice, or a window with an OK button, over what's on.

### Show a full-screen message

`rimokon message` shows a text over the whole screen of a TV:

```sh
rimokon -t living message "Dinner is ready!"
rimokon -t living message --for 20s --size large "العشاء جاهز"
printf '%s\n' 'العشاء جاهز — Dinner is ready' | rimokon -t living message --stdin
rimokon -t living message --clear
```

The TV has to be on, and to take video over DLNA or Google Cast. The message stays for 15 seconds, or for as long as `--for` says, from `5s` to `10m`. Ctrl-C ends it sooner, and so does `message --clear` for the same TV, which does nothing when there's no message. Only one message can be on at a time, also with several TVs: another is refused until the first has ended. It also ends, within a few seconds, when another video takes its place on the TV.

The TV fetches the message from this computer as a short silent video, so the casting port must be reachable from the TV. FFmpeg makes the video, and needs libass and libx264 for it. Homebrew's normal FFmpeg has no libass: on a Mac, also run `brew install ffmpeg-full`. Rimokon finds that by itself when Homebrew's `bin` folder is on the PATH.

**A TV that's off stays off.** If the TV says that it's off or has its picture off, or if it can't be reached, the command says how to turn it on, and ends with 3. It does the same if someone turns the TV off before the message appears. A plain DLNA TV or a Chromecast you turn on with the TV's own remote. A Chromecast knows that its TV is off only if the TV tells it over HDMI-CEC. If the TV doesn't, the message may turn it on. A separate DLNA player can't tell whether its screen is on.

**While Rimokon casts a film to this TV,** it asks you to choose whether to interrupt it. `rimokon -t living message --over "Dinner is ready!"` pauses the film, shows the message and goes on from the same place. A film that you had paused stays paused. If it doesn't go on, check the TV and use `rimokon cast resume`.

- A film that's still starting: wait until it plays.
- A film that waits for `rimokon cast resume` isn't on the TV, so the message needs no `--over`.
- What's live (a live stream, a radio station, this computer's sound), and a YouTube video that a Google Cast device plays in its own YouTube app, can't be paused for a message. End those first with `rimokon cast stop`.
- Several TVs with the same film: end that first too, as a pause would interrupt them all.
- A film on another TV: wait until it ends.

**Afterwards,** an LG goes back to the app or input that was on, and so does an Android TV that says what was on. You may have to press Play again, or choose the input yourself. If someone opens another app while the TV still loads the message, Rimokon leaves that on and ends with 1. Once the message is there, anyone can change to another app.

If someone turns the TV off while the message is on it, the TV stays off. Rimokon doesn't open the app from before, and a film that `--over` paused stays paused at its place. `rimokon cast resume` goes on with it once the TV is on. The film waits for that command too if the TV stops answering, or if someone starts a video from another phone or computer over the message. That video plays on.

**When something goes wrong:**

- **The command ends with 1:** the TV may have got the message without confirming it. Look at the TV before you send it again.
- **The TV stops answering while the message is on it:** Rimokon can't know whether it's still there. After up to 20 seconds the command says so and ends with 1, and so does `message --clear`. End the message with the TV's own remote then, and also if the command says that it couldn't stop the message.
- **Another device answers at a saved LG's address:** Rimokon sends it neither the pairing key nor the message. Check the address, and run `rimokon setup`.

On an LG, the bar of the TV's own player covers the foot of the message for its first 5 seconds or so.

#### Preview a full-screen message

This saves the picture as a 1920×1080 PNG on this computer. It needs FFmpeg with libass, and no TV or settings.

```sh
rimokon message --save dinner.png "Dinner is ready!"
rimokon message --save dinner-ar.png --size large --font rounded "العشاء جاهز"
rimokon message --save bedtime.png --size medium --color '#BCDCCB' --background '#3A1238' "Bedtime in 10 minutes"
printf '%s\n' 'العشاء جاهز — Dinner is ready' | rimokon message --save mixed.png --stdin
```

- **The size** is `small`, `medium` or `large`, which is the default. Long text goes on more lines, and then gets smaller until it fits. Text that still doesn't fit is refused, and so are more than 1,200 characters or 24 lines.
- **The font** is `rounded`, the remote's own, for English, Arabic and both in one sentence. You can also give the name of an installed font (this needs `fc-match`, from fontconfig) or a `.ttf`, `.otf` or `.ttc` file of up to 32 MiB.
- **The colours** are written as `#RRGGBB`. They have to differ enough to be read, with a contrast of at least 4.5 to 1. The default is plum on mint.
- **A dash between words** is left out where a line ends on it.
- `--stdin` keeps the text out of the computer's list of processes. A PNG or a link that's there already is never overwritten.

### Show a message on an LG TV

`rimokon notify "Dinner is ready"` shows a short message on an LG TV for a few seconds. Put `--` before a message that begins with a dash.

With `--stdin`, the text doesn't show up in the computer's list of processes. It then has to be one line of up to 160 characters, and the TV has to be named in full, as `living` is here:

```sh
printf '%s\n' "Your attention is needed" | rimokon -t living notify --stdin
```

Control characters are refused there, and so are the invisible ones that turn the direction of the text around. Everybody in the room can read the message, so send no secrets. Rimokon doesn't log it.

The TV has to be paired. If it's off, in standby, has its picture off or can't be reached, the message isn't shown. The command says so, and how to turn the TV on, and ends with 3. With `--wake` the message turns the TV on (below). Rimokon can't tell a TV that's fully off from one that isn't on the network. If the TV has forgotten this computer's key, it may ask whether to allow it: Rimokon ends the connection then, and pairs nothing. With `--stdin` it tries only the saved address, and looks for the TV nowhere else.

#### Turn the TV on for a message (LG)

`rimokon notify --wake "Dinner is ready"` and `rimokon alert --wake "Dinner is ready"` turn the TV on if it's off, wait until it's ready (up to a minute), and show the message once. If only the picture is off, they turn the picture on. The TV stays on afterwards.

- It works at any hour, as `rimokon on` does. The quiet hours limit the volume, which a message doesn't change.
- The TV must be paired, and turning on needs what `rimokon on` needs: Turn on via Wi-Fi in the TV's settings, and a connection made before while the TV was on.
- If the TV doesn't turn on, the message isn't shown, and the command ends with 3. If you stop the command while it waits, the message isn't shown, but the TV may still turn on.
- Put `--wake` before the message of an alert. To show the text `--wake` itself, put `--` before it.

### Show an alert with an OK button (LG)

An alert is a small window with an OK button, low on the screen. It stays until someone presses OK, or until the time you give is over. LG decides its size and place.

```sh
rimokon alert "Dinner is ready!"
rimokon alert "العشاء جاهز"
rimokon alert --for 30s "The washing machine is done"
printf '%s\n' "Your attention is needed" | rimokon -t living alert --stdin --for 30s
```

- **The message** is up to 160 characters. Put `--` before one that begins with a dash. `--stdin` and a TV that's off work as [above](#show-a-message-on-an-lg-tv).
- **The button** only closes the window. It says OK in Arabic when the text is Arabic, or when this computer's messages are.
- **With `--for`,** the command runs until the time is over, and then closes its own window. It tries to also when you stop it. If someone has pressed OK before, that's fine. If the TV doesn't say that the window is closed, Rimokon tells you that it may still be there: close it on the TV.
- **If a scene has the same name as the TV,** use `-t NAME`.

`rimokon -t living explain alert --stdin` says what the alert would do, without reading its text or asking the TV. What a real LG does with alerts, and what hasn't been tried yet, is in the [by-hand checks](testing-on-a-real-tv.md#lg-alerts).

## Scenes, timers and schedules

A scene does several things with one word. A sleep timer turns the TV off later, and a schedule does something at a time that comes again. An activity is a scene on an LG that Rimokon can put back.

### Scenes

A scene is a file in `~/.config/rimokon/scenes/` with one `rimokon` command per line. For example, save these lines as `~/.config/rimokon/scenes/movie` (they're also in [`examples/scenes/movie`](../examples/scenes/movie)):

```text
tv on
wait-tv
vol 28
tv app plex
```

`rimokon movie` runs it, and `rimokon scenes` lists the scenes you have.

- **The name** can't be one of Rimokon's commands (`status`, `web`, `app`, `show`, ...), as the command would run instead. `rimokon scenes` and `rimokon doctor` say when that's so. Only a scene called `youtube`, from before that was a command, still runs as `rimokon youtube` with nothing after it.
- **Quotes** keep words with spaces together, as in a shell (`cast "/tmp/My Film.mkv"`).
- **A comment** begins with a `#` at the start of a line or after a space, but not inside quotes (`notify "Movie #1"`).
- **A mistake** stops the scene before its first line, with nothing done: a quote that isn't closed, a command that isn't one, a TV or speaker that isn't set up, a scene that runs itself, or scenes inside scenes more than 10 deep. The message names the file and the line.

### A sleep timer

`rimokon tv off --in 45m` turns the TV off in 45 minutes. The time is `90s`, `45m`, `1h30m`, or a plain number of minutes (up to a day). A new timer replaces the old one, and `rimokon tv off --cancel` stops it. For another TV, name it: `rimokon -t bedroom tv off --in 1h`.

- **It goes on after you close the terminal,** and ends when you log out or restart. On Linux it's a systemd user timer (`systemctl --user list-timers 'rimokon-sleep-*'` shows it), which also fires after the laptop wakes from sleep. On a Mac, or without systemd, a small background process waits instead.
- **Each TV has its own timer,** which turns off that TV only, also after `rimokon use`. A new address is no problem when Rimokon has the TV's MAC address. If no TV has exactly that name any more, or another one has it by then, nothing is turned off, and [the log](#the-log) says so. `rimokon forget` stops the timer of the TV it removes.
- **Turning the TV off through Rimokon in another way** cancels its timer (`rimokon tv off`, a scene, the Off switch on the bar, the Mac app or the phone remote). So a TV that you turn on again later isn't switched off in the middle of a show.

`rimokon status` shows it (`sleep:   off in 32 min`). The Omarchy panel, the Mac menu-bar app and the phone remote say *Off in 32 min*, and can cancel it.

### Recurring schedules

Rimokon can do something at the same time each day, on weekdays or on weekends. That takes a Mac, or a Linux computer with systemd, which is on at that time. For example, turn the living-room TV off at 23:00 every weekday:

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

**The time** is on the 24-hour clock, in the zone that you give with `--zone`, such as `Europe/London` or `UTC`. Without it, Rimokon takes the computer's zone if it can tell which that is. The schedule keeps its zone when the computer's changes later. A time that the clock skips in spring is skipped that day, and one that comes twice in autumn counts once, the first time.

**The TV or speaker** is given by its full name, with `=` in front. `-t '=living' vol 20` is the TV's own volume. `-s '=kitchen'` is a speaker, also one that's linked to a TV. The default TV never counts. In a scene, each line has its own name, or the one that you gave with the schedule. A TV has to be paired, and needs its address in the settings; one over HDMI-CEC needs its adapter there.

**What it can do:** `on`, `off`, `mute`, `unmute`, `vol N` (0 to 100), `play`, `pause`, `stop`, `wait-tv [seconds]` (up to 60), `app NAME` for the apps that Rimokon knows, on LG, Samsung, Android TV, Fire TV or Roku, [`message TEXT`](#scheduled-messages), and `scene NAME`. The scene may have these same commands and other scenes, with `wait-tv` for two minutes in all. A speaker takes the volume and mute only. Typing, links, casting and other programs can't be scheduled.

Only `on` turns a TV on. It sends a wake packet if the TV needs one, as `rimokon on` does. If you [turned discovery off](configuration.md#discovery-debugging-and-proxies), none is sent, and the last result is `TV not woken: discovery is off`.

**If something has changed since:** a schedule remembers which device it's for, and what its scene says. When another device has that name, or the scene was changed, the schedule does nothing and needs review: remove it by its ID and add it again. A device at a new address is still the same one when Rimokon has its MAC address. If the settings or the scene's file is missing, the result is `unavailable`, and the schedule goes on the next time the file is there.

**When it's skipped:** if the computer is off, asleep or busy at that minute, or you're logged out (on Linux, unless systemd keeps your services running then). A Mac needs you to be logged in at its screen, which may be locked; a login over SSH alone isn't enough. Nothing runs late, and nothing is tried twice, also when it isn't known whether it worked. When two are due and the first takes longer than a minute, the second is marked `missed`. A scene begins no new line after two minutes. `rimokon schedule list` has the last result of each, and a failure is in `rimokon logs` too. Disabling or removing a schedule doesn't stop an action that has begun.

**On a Mac from macOS 15 on,** a schedule also needs the Mac's leave to reach your local network. The leave that you gave the Mac app (**System Settings**, **Privacy & Security**, **Local Network**) counts for schedules too, so the sure way is to have the app and allow it there. Without the app, macOS has to ask for `rimokon` itself when a schedule first runs, and it may not ask: the run is over too soon. This follows [Apple's note on the subject](https://developer.apple.com/documentation/technotes/tn3179-understanding-local-network-privacy) and hasn't been tried on a Mac yet. `rimokon doctor` names this permission when nothing on the network can be reached.

`rimokon status` says what a schedule does next to the TV (`next:    off, tomorrow 23:00`), and so do the Omarchy panel, the Mac menu-bar app and the phone remote (*Next: turn off · tomorrow 23:00*).

A scheduled `off` cancels the TV's sleep timer too. If it can't, the last result is `off delivered; sleep timer cleanup failed`: cancel the timer yourself.

**Where they are:** in `$XDG_STATE_HOME/rimokon/schedule` (normally `~/.local/state/rimokon/schedule`), which only you can read. While one is on, Rimokon is started once a minute: on Linux by the systemd user timer `rimokon-schedule.timer`, and on a Mac by the launch agent `io.github.eyadsibai.rimokon.schedule` in `~/Library/LaunchAgents`. They belong to the settings and state folders that they were added with. Disable or remove them before you use other folders, and also if the timer or the launch agent is gone, before you add a new one.

This suits a computer that stays on. For triggers and conditions, use [Home Assistant](#home-assistant).

#### Scheduled messages

`message TEXT` shows the text full-screen for 15 seconds, as [`rimokon message`](#show-a-full-screen-message) does with its default look. It takes no options, so there's no `--over`: while Rimokon plays something, the message is refused and the occurrence is marked `failed`. Put `--` before text that starts with a dash. The computer needs FFmpeg.

A TV that's off stays off. The last result is then `TV off`, also for a TV that can't be reached, and the next occurrence runs as usual. A message never comes late: an occurrence that was missed is skipped. In a scene, the lines after a message that wasn't shown don't run.

The text is kept only in the private schedule file, and in the scene if it comes from one. `rimokon schedule list` and the log say that it's a message, not what it says.

### Activities

An activity runs a saved scene on a paired LG TV, and remembers what it changed there and on the linked speaker. When you stop it, Rimokon puts back what nobody has changed since. For example, with these lines in `~/.config/rimokon/scenes/movie`:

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

`--plan` checks the words and the names, and changes nothing. The start also checks, before it changes anything, that the app and the input are there, that the TV and the speaker say how they are now, and your volume limits.

**What the scene may have:** one `app NAME` or `input ID`, a `vol N`, `mute` or `unmute`, a [`sound-mode NAME`](#sound-modes), `wait SECONDS` (up to a minute in all), and `off` as the last line. Each thing may be set once. `tv on` as the first line wakes the TV, and `wait-tv` right after it says how long to wait. Other scenes, saved shows, text, links, keys, other programs and apps with [a startup volume](configuration.md#volume-limits) are refused.

**The volume** is the linked speaker's, and that has to be a Sonos. A Yamaha or a Denon or Marantz receiver with IP Control can only have its sound mode set, and with a HEOS speaker linked no activity starts. With no speaker linked, `vol N` and `mute` are the TV's own, and with one, `tv vol N` and `tv mute` are.

**Stopping** goes through the changes, the last one first. If the activity opened a film app and you have chosen an input since, that input stays. If the volume is still the one that it set, your old one comes back, within the limits that count then. The TV stays on. `rimokon activity stop --keep` ends the activity and leaves everything as it is.

Meanwhile you can use the remote, open another app, choose an input and change the volume. The TV's own remote may change something between Rimokon's last look and its command. And no app says how far you got in a film.

**If the start fails,** look at the list of changes, and run `rimokon activity stop` to put back what was done. If a command got no answer, Rimokon leaves that step alone, also after a restart. `rimokon activity status` says what to check.

If the TV or the speaker has been replaced, the new one gets no command. `rimokon activity forget ID`, with the ID that `status` shows, removes the [private record](configuration.md#activities). The record of a TV that you renamed or removed goes when another activity uses the same TV or speaker.

## Media keys and calls

Both are the work of `rimokon mpris`, on Linux only.

### Media keys

On Linux, while something plays on the TV (an app like YouTube or Netflix is open) or is being cast, it shows up as a media player named after your TV: play/pause, next and previous on the keyboard, and your desktop's player widget (Omarchy's media widget, for one), control it. When nothing plays on the TV it disappears, so the keys go back to the laptop. Rimokon asks a TV that's on every 30 seconds, and one that's off every two minutes at least, so the player can come or go that much later than the app on the TV. After a key it asks at once. While the bar or a remote is open it goes by what they learn, and while you cast it doesn't ask.

This is `rimokon mpris`. Omarchy's bar widget runs it for you. If you leave *Media keys control the TV* on, skip the service below. On other Linux desktops, or if you turn that setting off, use the service. When [updating](install.md#coming-from-013-or-older), stop the old service first.

**From the AUR, `.deb` or `.rpm` package**, which installs the service, just enable it:

```sh
systemctl --user enable --now rimokon-mpris.service
```

If you installed from source before, [take the old copy out first](install.md#ubuntu-debian-fedora), or it runs in place of the package's.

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
- **Left alone** are a [presentation](#present-photos-a-pdf-or-slides), this computer's own sound or screen on the TV, and a TV [away from home](#away-from-home), where somebody else may be watching. If the computer slept during the call, the TV stays paused.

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

## Phone, AI agents and Home Assistant

These use the TVs and speakers that you have set up on this computer. For a phone, `rimokon web` has to run here, and for Home Assistant `rimokon mqtt`.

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
- On a phone in Arabic the page is in Arabic too, from right to left, and so is [a guest's](#a-link-for-a-guest). The arrows, the volume and the playback keys stay where they are. A button at the bottom changes the page to English and back, and the phone remembers it. What a TV or the computer reports, such as an error, stays in English.
- Typing and YouTube search need an LG, an Android TV, a Fire TV or a Roku; **Search on TV**, which shows the results on the TV itself, an LG TV. A TV over HDMI-CEC gets the D-pad, power, volume and play/pause, without the app buttons. A TV for casting only has no power button and no arrows: a Google Cast device has volume, play and pause, and a DLNA TV just its volume. What you cast to either has its own buttons.

#### Large buttons

The page has a second layout, for someone who doesn't see well, or for a dark room. It has power, the volume and mute, the arrows and OK, Back, Home, Play and Pause, and up to four of your apps. Every button says what it does, in large words with strong contrast, in English or Arabic.

**Large buttons**, at the bottom of the page, changes to it, and **All buttons** goes back. The phone remembers the choice. To set it up on someone else's phone, run:

```sh
rimokon web --simple
```

The link it prints opens that layout, and so does a home-screen app made from it. It works for [a guest's link](#a-link-for-a-guest) too.

- The words grow with the phone's text size. On Android that takes Chrome 146 or newer. When they get too large for three buttons side by side, the buttons take more lines. An iPhone with iOS 15 or older can't do that: its buttons stay side by side, and the words grow less.
- If the phone asks for more contrast, the page is black and white. Only the power button and the messages keep their colours.
- It shows the buttons that the TV takes. A TV for casting only has no power button and no arrows, and a speaker on its own has just its volume and playback.
- The button for Arabic is there on every phone. It changes the page with all buttons as well.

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

### From an AI agent

Rimokon comes with an [agent skill](../skills/rimokon/SKILL.md), so you can ask an AI agent instead of typing: *"put the movie scene on"*, *"bedroom TV to 15"*, *"find the new Veritasium video and play it on the living room TV"*. The skill teaches the agent Rimokon's commands, how to see which TVs, speakers and scenes you have, and which commands to ask you about first (forgetting a TV, the firewall, the wireless screen). It doesn't give the agent anything new: it runs the same `rimokon` commands you would, on your machine.

Run `rimokon agents install`. It finds the agents you use by their settings folders and installs the skill from your copy of Rimokon. It needs no download, TV or setup. You can also name just the agents you want:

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
loopback address, or a `.local` name that resolves to one. Rimokon opens no
MQTT listener.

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
unavailable. Depending on the device, controls include power, volume,
mute, approved apps, and play and pause for a speaker. A linked speaker has its own audio controls when you export it.
A receiver reports its native dB level without a percentage slider.
Rimokon casts expose playback and timing, with pause, resume and stop tied
to the observed movie. Titles, file names, links and device addresses stay
out of the published state.

**Turning a sleeping TV on.** When a local TV stops answering, its power
switch stays available as **Off** if Rimokon can turn on that kind of TV and
the TV has a saved MAC address. A network fault can look the same as
sleep. Switch it on to request a wake. Rimokon waits for an actual reading
before showing **On**. It looks every three seconds for that, for up to a
minute. Its other missing readings stay unavailable.
Without a saved MAC address, or for a TV that's away, silence leaves the
power switch unavailable too. Only this switch and `on` in a scene send a
wake packet: polling never does, nor does any other control.

Apps are an exact list. Omit `apps` for read-only app status. When a
different app is open, the selector shows an unknown current app and still
lets you choose an approved one.

An exported scene starts on the TV you name. Share each TV and speaker
it addresses, including those in nested scenes. Review the local files
before enabling a scene. For example, `on`, `wait-tv 40` and `show movie`
wake the TV, wait up to 40 seconds, then open the saved title or its app.
If you change the title behind that name, review the scene again.

The complete list is `on`, `off`, `wait-tv` (up to 60 seconds), absolute
`vol` or `volume` (0–100), `mute`, `unmute`, `play`, `pause`, `stop`,
`app` with a known app name, `show` with a saved name, and `scene` with
another reviewed scene's name. Select a TV with `-t` or a speaker with
`-s`, using the exact exported name. What plays and pauses depends on the device.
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
says so.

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

## When the TV doesn't answer

Run `rimokon doctor` first. It says what's wrong and what to do about it. [Troubleshooting](troubleshooting.md) has the messages that you may see.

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

### When a TV changes address

Your router may give a TV or speaker another address. When nothing answers at the saved one, or another device does, Rimokon sends one search to the local network, for at most 2 seconds. It goes on with a device there only if it's the one you set up:

| Device | How Rimokon knows it |
|---|---|
| LG, Samsung, Denon and Marantz receivers with IP Control | By its MAC address |
| Android TV | By the key of its certificate |
| Roku, Fire TV | By the MAC address that it gives, if this computer sees the same one there |
| Chromecast, other DLNA TVs, Sonos, HEOS, MusicCast | By the ID that it gives and its MAC address, together |

This computer sees a device's MAC address in its own neighbour table, the list of who has which address in your network. What a device says of itself isn't enough. Rimokon saves the new address, and volume limits, schedules and casting go with the device. Another device gets no command.

**If Rimokon doesn't find it,** run `rimokon setup`, or `rimokon setup <ip>` with the address that the device itself shows. For an LG or an Android TV, setup asks for a name: give the one that the TV has already. If setup asks whether it's the one you have, or whether to replace it, say yes only if you recognise it. You need this:

- when the device went from Wi-Fi to a cable, or back, as it has another MAC address then (an Android TV is known by its key all the same),
- when this computer's firewall drops the answer to the search,
- when no command had reached the device yet to save what it's known by.

Or reserve the addresses in your router, and none of this happens.

Nothing is searched for by `rimokon status`, with [discovery disabled](configuration.md#discovery-debugging-and-proxies), or when you give an address yourself, in a variable such as `RIMOKON_LG_HOST` or with `-s 192.168.1.41`. When the MAC address isn't known, as for a device behind a router or a VPN, the saved address is used as it is.

#### What's special for each kind

**LG:** Rimokon also looks up the name `LGwebOSTV.local`. In a home with several LG TVs only one has that name, so the MAC address decides. It's checked again before the pairing key is sent. A TV that's saved without a MAC address can't be looked for; the first command that reaches it saves the address. If setup replaces a TV and the pairing fails, the old settings and key come back.

**Samsung:** the pairing token lets whoever has it control the TV. So Rimokon sends it only where the neighbour table has the MAC address saved for the TV, or one at which the TV took this token before. A TV has another MAC address on a cable than on Wi-Fi, and behind a Wi-Fi extender it often has the extender's. At one that isn't known for the TV, Rimokon sends no token and says so, while volume and status go on. Run `rimokon setup` in a terminal and say that it's your TV. It stays paired, and setup doesn't ask about that MAC address again.

- **A TV on a cable that was paired with Rimokon 0.13 or earlier needs this once**, as setup saved its Wi-Fi's MAC address and nothing else.
- A TV that changes between Wi-Fi and a cable often gets another address too. Setup recognises it by the Wi-Fi's MAC address that it gives, and asks whether it's yours. From then on Rimokon follows it from the one to the other.
- Two limits: this computer can't tell your TV from a device that took its MAC address too, or from one behind the same Wi-Fi extender, unless that says it's another TV. Such a device gets the token.
- A TV saved without a MAC address is known by the one at which it first takes the token.
- The packet that wakes the TV goes to each of its MAC addresses, as a TV on a cable doesn't wake by its Wi-Fi's.
- Rimokon keeps these MAC addresses beside the token, in a file that only you can read. They aren't logged.

**Android TV:** Rimokon saves the fingerprint of the key when it pairs with the TV, or at the first command that reaches the TV at its saved address. Another TV gets neither this computer's certificate nor a command. One limit: at the saved address, a TV with another key is still used when the MAC address in its certificate is the saved one, or when there's none to compare, as an update may have given your TV a new key. After a factory reset the TV may have a new key. If it says that it doesn't know this computer any more, pair it again.

**Chromecast, other DLNA TVs, Sonos, HEOS and MusicCast:** these have no pairing, so nothing proves which one answers. The ID is a Chromecast's Cast ID, the ID of a DLNA TV's player, a Sonos or HEOS player ID, or a MusicCast device ID. Any device can claim one. So the MAC address has to match too.

- Nothing moves while the device at the saved address still gives the ID, or when two devices give it. Setup says so. It sets such a device up as a new one only if you say yes, and never without a terminal.
- If another speaker has taken the address of a saved one, setup asks whether it's that speaker from now on. Without a terminal it changes nothing.
- `rimokon status` leaves out a device that has taken another one's place.
- A DLNA TV can be followed only while its player answers, and not at all when the player gives a new ID each time it starts.
- Rimokon keeps the ID and the MAC address in `~/.local/state/rimokon/known/`, one file for each device, which only you can read. They aren't logged. `rimokon forget` removes the file of a TV.

**Roku and Fire TV:** setup saves the MAC address in the settings. A Fire TV gives it once it has allowed this computer. Without one, the device isn't followed.

**Denon and Marantz receivers with IP Control:** these give no ID at all. No receiver but the one with the saved MAC address gets a command, and none elsewhere is even connected to. This also holds when a TV turns its linked receiver on. One that went from Wi-Fi to a cable and has a new address too is set up as a new speaker, as nothing tells that it's the old one. One that doesn't answer searches can't be found at a new address: run `rimokon setup <ip>`, or change `host` in the settings.

**With settings that Rimokon can't change**, as when home-manager writes them, the new address goes into a file of Rimokon's own, `~/.local/state/rimokon/learned`, together with the old one that it stands for. Only the first command searches. Every later one goes straight to the new address, and so do status, schedules, casting, the remotes and the phone page. `rimokon tvs`, `rimokon speakers` and `rimokon doctor` show it, and `rimokon setup` ends with the lines to put into your settings. Your settings come first: what Rimokon remembers stops counting once you change the address there, rename the device or take it out.

### Finding a DLNA player

The first time you cast to a TV, or control one that's set up as a DLNA TV, Rimokon searches for the player at that address. It remembers where it found it, in a private file under `$XDG_STATE_HOME/rimokon/renderers/` (normally `~/.local/state/rimokon/renderers/`).

From then on it asks there directly, while it searches too. So a firewall that drops the answers to a search is only in the way the first time. If another player answers there, as after a reset of the TV, Rimokon goes by the search again.

Finding the player isn't all: the TV must also be able to fetch the video from this computer. `rimokon doctor` checks the route and the firewall, and `rimokon firewall` lets the TV in. With `RIMOKON_CAST_HOST` set, it lets that address in for casting, whichever TV is picked; the wireless screen's ports stay the picked TV's.

## Everything Rimokon does

`rimokon`, `rimokon --help` and `rimokon help` show the short guide grouped by Everyday, Your TVs and speakers, and More. For full options use `rimokon help <command>` or `rimokon <command> --help` (for example, `rimokon help cast`). `rimokon help all` lists every command, and `rimokon help config` explains the TOML settings. With `--help` or `-h` after it, a command only shows its help and does nothing, `rimokon tv off --help` too. To type the text itself, put `--` before it: `rimokon tv type -- --help`.

| Area | Commands |
|---|---|
| Setting up | `rimokon setup` looks for compatible TVs and speakers on your network, then pairs and names them. If it doesn't find yours, give its address: `rimokon setup <address>`; `rimokon tvs`, `rimokon use`, `rimokon link`, `rimokon forget` |
| Checking | `rimokon version` identifies the installed build. `rimokon doctor` checks the whole setup (tools, settings, pairing, each TV and speaker, casting and the firewall, the wireless screen) and says what to fix; it changes nothing |
| The remote | `rimokon on`, `off`, `vol`, `input`, `app`, `close`, `key`, `notify`, `alert`, `play`, `pause`, `stop`, `ff`, `rew`, `type` (and on LG `gridtype`, for Plex's, Prime Video's and Shahid's own letter grid), `open <url>` (the TV's browser), `pair`, `rimokon youtube`, and `rimokon remote`, a full remote in the terminal (with a mouse pointer on LG). `rimokon tv --help` lists what your TV can do. Over HDMI-CEC (Linux): power, volume, keys and `rimokon input`, which switches the TV to this computer |
| App buttons | `rimokon apps` lists your favourite apps (`apps` in config.toml) and which of them the current TV can open ([more](#app-buttons-your-favourites)); `rimokon apps --all` lists the apps on the TV (on Android TV, with network debugging) |
| Casting | `rimokon cast` plays files, folders and links with subtitles, in a queue that resumes, over DLNA or Google Cast; `rimokon cast pause`, `resume`, `next`, `prev`, `seek`, `status`, `stop` and `quit` control it (to cast a file with one of those names, write `./next`). `--to living,bedroom` or `--all` plays one video on several TVs at once ([more](#one-video-on-several-tvs)). `--speakers kitchen,bath` plays the sound on several Sonos speakers ([more](#one-song-on-several-speakers)) |
| Media servers | `rimokon library add jellyfin URL` or `rimokon library add plex URL` once, then `rimokon library search arrival`, `rimokon library recent` and `rimokon cast --library ID` ([more](#from-jellyfin-or-plex)) |
| Plex | `rimokon plex login` signs in with a code, `rimokon plex continue` lists what you were watching, and `rimokon plex resume bedroom 1` goes on with it on a TV. `rimokon plex bind`, `unbind` and `titles` are for the Plex app on a TV ([more](#your-plex-account)) |
| Sleep timer | `rimokon tv off --in 45m` turns the TV off later (`90s`, `45m`, `1h30m`, or a number of minutes), even after the terminal closes; `rimokon tv off --cancel` stops it ([more](#a-sleep-timer)) |
| Sound | `rimokon vol`, `rimokon mute`, `rimokon unmute`: the TV's own sound, or the speaker linked to it (Sonos, HEOS, MusicCast, or a Denon or Marantz receiver) |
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

Each command ends with a number, its exit code, that says what became of it:

| Code | What it means |
|---|---|
| 0 | It's done |
| 1 | It was tried, and it failed: the TV is off or refuses, a server doesn't answer, a file isn't there |
| 2 | The command itself is the mistake (a wrong word, option, number or name), or that kind of TV or speaker can't do it at all. Trying again doesn't help |
| 3 | From `rimokon notify`, `rimokon alert` and `rimokon message`: the TV is off, so nobody saw the message. From `rimokon cast` for speakers: [their groups would change](#one-song-on-several-speakers), and nobody is there to say yes |
| 4 or 5 | Only from a command with `--window`, and `rimokon palette`: there's no window to open, as neither Quickshell nor Qt 6's `qml` command is installed (4), or as this install has no windows (5) |
| 130 | You stopped it with Ctrl+C. Another signal gives 128 plus its number, as in a shell |

What you asked for goes to the standard output. What went wrong goes to the standard error, always in the same form:

```text
rimokon: the volume is a number from 0 to 100, up or down
rimokon: bedroom: the Roku didn't answer
rimokon: living: pipe: key: unknown key 'OKAY'
rimokon: web: can't listen on 127.0.0.1:8770 (Address already in use); try --port
```

- It starts with `rimokon:`.
- Next comes the name of the TV that it's about, when more than one TV is set up. A message about a speaker has the speaker's name, when more than one speaker is set up.
- Next comes the part of Rimokon that says it, for what goes on running: `web`, `mcp`, `mqtt`, `mpris` and `pipe`. A command that you typed doesn't repeat which one it was.
- Then comes the reason, and what you can do about it. With `warning:` in front, the command did its work, and there's something to know about it.

When a TV or speaker doesn't answer, the message doesn't say its address: `rimokon tvs` and `rimokon speakers` show the addresses. Commands that ask you something or take a while, such as `rimokon setup`, `rimokon pair`, `rimokon library add`, `rimokon discover` and `rimokon firewall`, also talk on the standard error, without `rimokon:` in front.

`rimokon vol` prints the level and nothing else, so a script can put it back:

```sh
before=$(rimokon vol)
rimokon vol 8
rimokon notify "Dinner is ready"
rimokon vol "$before"
```

`rimokon status` ends with 0 also when the TV doesn't answer. What it couldn't read is on the standard error. It ends with 1 only when an HDMI-CEC adapter is busy or doesn't answer. To ask whether a TV answers, use `rimokon tv status`: it ends with 1 when the TV doesn't, and also when it says that it's in standby. Only an LG in standby ends with 0, with `power:   Active Standby`. A Roku never says how loud it is, so `rimokon vol` alone ends with 2 there.

An LG may take a moment to mute. `rimokon mute` and `rimokon unmute` wait until the TV says that it's done, for 3 seconds at most, and say so if it doesn't. So the next command finds it muted. If another mute or unmute comes meanwhile, the first one ends with 1.

An Android TV and a receiver over HDMI-CEC have only volume keys, which may go further than 1 each. There `rimokon vol 30` also prints the level that it got to. An Android TV ends at 30 or at the nearest level below it that its keys reach.

### JSON for your own programs

Most lists take `--json`: `rimokon tvs --json`, `rimokon apps --all --json`, `rimokon schedule list --json` and others. These have more in them than their names say.

**`rimokon status --json`** has the TV as `tv`, and as `speaker` the one that `rimokon vol` goes to. All that's set up is in `tvs` and `speakers`.

| Field | What it says |
|---|---|
| `setup.configured` | `true` once a TV or a speaker is set up. In a home without a TV, `speaker` is the first one, or the one picked with `-s` |
| `tv.reason` | [Why the TV can't be controlled](#when-a-tv-cant-be-controlled). It isn't there for a TV that can |
| `tv.via` | `tailscale` or `routed`, for [a TV that's away](#two-ways-to-reach-the-tv) |
| `tv.app`, `tv.app_name` | The ID of the app that's on, in the TV's own words, and its name |
| `tv.screen_off` | `true` for an LG that plays [with its screen off](#screen-off-lg). `tv.on` is `true` then as well |
| `tv.sleep_at`, `tv.sleep_in` | When [the sleep timer](#a-sleep-timer) turns the TV off, with the time zone, and the seconds left |
| `tv.playing.actions` | Which of `play`, `pause`, `stop`, `prev`, `next`, `rew` and `ff` the app says it takes, on a Fire TV and on an [Android TV with network debugging](#android-tv-network-debugging-adb). It isn't there when the app doesn't say, or isn't the one on the screen |
| `tv.schedule`, `speaker.schedule` | What a [schedule](#recurring-schedules) does next: `id`, `at`, and either `scene` or `command` with its `level` or `app` |
| `tv.can_cast`, `speaker.can_level` and the like | What this kind of device can do. `can_level` is a level from 0 to 100, and `can_group` says that another speaker is set up that could [play along](#speakers-that-play-together) |
| `speaker.volume_db`, `volume_minimum`, `power`, `input`, `sound_mode` | Only for [a receiver over IP Control](#denon-and-marantz-av-receivers), in its own words. Its `volume` is `null` |
| `cast` | What this computer casts, or `null`. Asking starts nothing |
| `screen` | The [wireless screen](wireless-screen.md): `active`, `streaming`, its `layout`, and where the `audio` goes |

`cast` has the `title`, for a song the `artist` too, and the `tv` that has it. That's `null` for a cast on speakers, which are in `speakers`, and for one on several TVs, which `rimokon cast status --json` lists. `state` is `preparing`, `starting`, `playing` or `paused`. `position` and `duration` are in seconds, and `index` (from 0) and `count` are the place in the queue. With `"kind": "desktop"` it's [this computer's sound](#cast-only-the-sound), and the `title` only says so in English. With `"stop_only": true` it can't be paused, as [this computer's sound over Bluetooth](#this-computers-sound-over-bluetooth) can't. With `"jump_waits": true`, a jump waits until a paused TV plays again, and `position` is where the video goes on then.

**`rimokon cast status --json`** has the whole queue. `"waiting": true` says that the next video waits for `rimokon cast resume`. With several TVs, `group` has a row for each (`name`, `kind`, `state`, `message`, `position`, and `jump_waits` as above), and `leader` is the TV that the others follow. `waits_for` is there for a TV whose YouTube holds the video back: `waking` while the TV is turned on, `account` while it may be asking who's watching. `subtitle_offset_ms` and `subtitle_offset_pending` are [the timing of the subtitles](#subtitle-timing).

**`rimokon status --all --json`** has `tvs` and `speakers`, with the same fields in each row: `id`, `kind`, `reachable`, `power`, `on`, `app`, `playback`, `volume`, `muted` and `last_seen` (in UTC), and `speaker` for a TV with a linked one. What a device didn't say is `null`. `reachable` means that it answered, and not that its screen is on. The command ends with 0 also when none of them answers.

**`rimokon explain --json bedroom vol 20`** and **`rimokon cast --plan --json movie.mp4`** have `schema` (1), `command`, `verb`, `complete`, `notes` and `targets`. Each target has its `role`, `name`, `kind`, `selection` (how it was chosen), `address_source` and `capability`. With a media plan come `mode`, `reason` and `forced_by`, the TVs that make a conversion necessary, and `hdr` or `dash` when the file is one. A refused plan has an `error`.

**`rimokon sound-mode --list --json`** has `modes`, each with an `id` in the speaker's own spelling and a `name`, and `current`, the ID of the one that's on.

**`rimokon library search --json`**, `recent`, `continue` and `browse` have for each video its `id` and `src` (what `rimokon cast` takes: `library:<name>:<id>`), `title`, `year`, `show`, `season`, `episode`, `duration`, `position` (where you stopped), `subtitles`, `thumb` (a picture that Rimokon saved in `~/.cache/rimokon/thumbs`), `added` (in Unix seconds) and `stream` (the server's own address for it, without the key). `continue` adds `watched`, when that was. `browse` has the `next_offset` for the next page, or `null`.

### One connection for many keys: the pipe

`rimokon tv pipe` keeps one connection to the TV open and takes commands on its standard input, a line each. The bar's widget and the remotes use it. It answers in lines of JSON, and says in one of them when it's ready.

On an Android TV and a Samsung, `hold_keys` in the line with `"ready": true` lists the keys that it can hold. Send `hold ENTER`, and then `release ENTER` through the **same** pipe. Whatever else you send lets go of the key first, and so does closing the pipe. When the connection was lost, begin with a new press: Rimokon never holds a key again by itself on another connection. It only tells a Samsung TV there that the key is up.

On an Android TV [that listens](#talking-to-an-android-tv), `VOICE` is among them. What you say goes to the TV from `hold VOICE` to `release VOICE`, or until the next command. The pipe prints `{"talk": "listening"}` once the TV listens, `{"talk": "over"}` when it has stopped before you let go, and `{"talk": "tapped"}` when you let go too soon to say a word. When the pipe ends, the TV still hears what you said last, so the pipe may take two or three seconds longer.

## The log

Every part of Rimokon writes one log, `~/.local/state/rimokon/rimokon.log` (under `$XDG_STATE_HOME` when it's set; the same path on a Mac), readable only by you. Past 1 MB it moves to `rimokon.log.1`, and one older file is kept. Each line is one event:

```text
2026-12-11T15:48:11.120+0300 rimokon INFO [4242] youtube: exit 0 in 3.02s
2026-12-11T15:49:02.513+0300 rimokon ERROR [4310] vol: exit 1 in 14.06s: TV not reachable (no answer in 14 s). Is it on? Try: rimokon on
2026-12-11T15:49:02.525+0300 plugin WARN [4322] rimokon vol …: exit 1: rimokon: TV not reachable (no answer in 14 s). Is it on? Try: rimokon on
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

DEBUG lines add detail: yt-dlp's errors, the LG connection's timings, the requests the page polls with. `rimokon logs --debug-on` keeps them on with `debug = true` under `[log]` in your settings. If Rimokon can't change those, as when home-manager writes them, it says so, and you write that line yourself.

**Never in the log:** links, searches, text typed on the TV, what you say to it, file names and paths (of videos, subtitles, screenshots or anything else), library titles, quoted text, anything sent on stdin, pairing keys, tokens (the web link's included), passwords or MAC addresses. How:

- A line is built from Rimokon's own words: a command's words (`tv youtube`, and never what followed), a state, a count, the web page's path. Only where it says why something failed does it have free text: an error's message, a tool's last line, or what the bar or the Mac app sends.
- Free text always goes through the same rules first, in the program and in the Mac app:

| In the text | In the log |
|---|---|
| A link, also percent-encoded | `the link` |
| A video's ID (`?v=…`, `[youtube] …:`) | `an id` |
| A path or a file's name | `a file` |
| Anything in quotes (`'…'`, `"…"`, `“…”`, `‘…’`, `«…»`) | `…`, in the quotes |
| What follows "no such file", "can't read", "can't open", "no videos in", "has no file for" and the like, up to the next `: ` | `…` |
| A MAC address, in any form | `the MAC` |
| A long key or token, and each of your TVs' pairing keys in `~/.config/rimokon/keys/`, wherever it appears. So a Samsung's 8-digit token is a key too, while other numbers (sizes, PINs, times) stay | `a key` |
| What follows `token=` or `token%3D`, and a word like a token after `token:` | `…` |

- The keys of your media servers (`keys/library/`) are taken out by `rimokon library` itself, and out of links by the rule for `token=`. A text becomes one line, of 500 characters at most.
- Where Rimokon knows a message names a file or a video (a file it can't read, a link it can't play), the log gets fixed words instead ("can't read the file", "the link couldn't be played"); the full message is only in `rimokon cast status`.
- When the caster crashes, the log says at which command, and the error's message, redacted like any other. Where in the code it happened is only in the caster's own log (below).
- The same line again within a minute is left out, so a failure that repeats every few seconds doesn't fill the log.

IP addresses and TV names are in the log. `rimokon logs --bundle` redacts every line again, writes your home folder as `~`, and replaces your user name, IP addresses, host names and TV and speaker names with `user`, `ip1`, `host1`, `tv1` and so on; `--keep-ips` keeps the IPv4 addresses, which can help with a network problem (IPv6 addresses are always replaced: they can carry the MAC). The caster keeps its detailed log of each stream (ffmpeg, what the TV asked for) in `~/.local/state/cast/daemon.log`.
