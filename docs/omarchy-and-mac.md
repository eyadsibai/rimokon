# On Linux, Omarchy and a Mac

The remote and caster windows on Linux, the bar widget on Omarchy, and the menu-bar app on a Mac.

## The remote and the caster on Linux

Rimokon comes with a remote app for Linux: a floating **remote** (touchpad, buttons, [your favourite apps](using-beam.md#app-buttons-your-favourites), live typing, YouTube search, scenes, a TV screenshot and live view) and a **caster** (your video library or a Jellyfin or Plex one, links, the queue, resume). Open them from a terminal, a key binding or the bar widget:

| Command | What it does |
|---|---|
| `rimokon palette` | Searches rooms, apps, saved shows and scenes locally. [Choose a shortcut](#find-a-room-app-show-or-scene) |
| `rimokon remote --window` | Opens the remote |
| `rimokon cast --window` | Opens the caster (so does `rimokon gui`) |
| `rimokon remote --window --toggle` | Opens the remote, or closes it when it's open |
| `rimokon -t bedroom remote --window` | Opens it for another TV (so does `rimokon bedroom remote --window`). A remote that's already open asks first |
| `rimokon -s kitchen remote --window` | Opens it for a speaker: its volume, mute, [group](using-beam.md#speakers-that-play-together) and, on a Sonos, Play and Pause. A remote that's already open asks first |
| `rimokon remote --window --check` | Says what the remote opens with here, or what to install. It doesn't look for each module of Qt; a window that lacks one names it |

The app runs on [Quickshell](https://quickshell.org) (the `qs` command) where that's installed: Omarchy has it already, on Arch it's `pacman -S quickshell`, and on Fedora `dnf install quickshell`. Ubuntu and Debian's stable release have no package for it. There the same windows run on Qt 6's own `qml` command, [from your system's packages](install.md#ubuntu-debian-fedora). Every Linux package of Rimokon has the app in `share/rimokon/apps/linux`, without Quickshell or Qt themselves; a source checkout runs it from `apps/linux`. Where there's neither, `rimokon web` (the remote in a browser) and `rimokon remote` in a terminal work too. A window that can't open from the menu or a key says so in a notice. Run its command in a terminal to read why.

The windows bring the icons on their buttons, so you need no font for them.

Inside Omarchy the windows follow the current theme (its colours, type, corners and controls), so they look like the rest of the desktop; elsewhere they have Rimokon's own colours: light or dark as your desktop is set, and dark where it doesn't say (Sway, for example). The D-pad and the keys are round, and keys that belong together sit in one pill, everywhere. One copy of the app runs at a time, and the app quits when its last window closes. On a Mac, `--window` points to the Mac app instead.

The app controls one TV: the one the command named, else the default (`rimokon use`), and its windows are headed with that TV's name. It stays on that TV when the default changes later. Asking for a window shows it in the running copy. With `--toggle`, an already open window closes even if you name another TV. Asking to open for another TV doesn't move the app at once: with the remote on the den TV, `rimokon -t bedroom remote --window` shows the remote asking *Switch Remote from den to bedroom?*, and it stays on den until you accept. A window that opens for the question connects to no TV and wakes none until it is answered. Accepting closes the den connection, lets go of anything still held there (pointer mode, a press on the touchpad, a volume not yet sent goes to den), and takes keys again once bedroom answers. `rimokon` says which happened: `the remote is controlling bedroom`, or `the remote asks whether to switch from den to bedroom; it stays on den until you accept`. A copy of the app from an older Rimokon can't be told which TV to use, so `rimokon` says so and exits with an error instead of showing it on the wrong TV; close its windows and run the command again.

A link pasted into any box of the remote or the caster plays: a YouTube video opens in the TV's YouTube app (a TV that only takes casting gets it cast), any other link is cast, and a YouTube link with no video in it (a playlist, a channel, YouTube's home page, or a link cut short) says why. A start time in the link (`t=1m30s`) is kept on LG, Android TV and Fire TV. A link is never searched for or typed on the TV. The Mac app and `rimokon web` do the same.

For a TV controlled over HDMI-CEC, the remote keeps what works through the cable (power, volume, the D-pad, Back, Home, play and pause) and a **Show this computer** button that switches the TV to it; the touchpad, typing, app buttons, screenshots and the Cast tab are hidden.

If an LG TV drops the connection used for buttons and the touchpad, the remote reconnects automatically, even when the TV still reports that it is on.

While there's no connection, the remote says [why the TV can't be controlled](using-beam.md#when-a-tv-cant-be-controlled) and tries again every 3 seconds. Those tries don't turn the TV on, and don't have a TV that isn't paired ask about this computer. Opening the remote does.

On an Android TV or a Fire TV, which have no pointer, the remote's touchpad moves the focus instead: swipe for arrow keys, click for OK, scroll a row at a time ([more](using-beam.md#the-touchpad-on-an-android-tv)). On a Fire TV, and on an Android TV with [network debugging](using-beam.md#android-tv-network-debugging-adb), the screenshot and live-view buttons work too, the panel names what's playing, and the remote shows its title and position.

Hold an arrow, with the mouse or on the keyboard, to move through a list: it goes once when you press it and repeats after 400 ms. The TV's volume buttons repeat too, in single steps, so each stays within your [volume limits](configuration.md#volume-limits). On Android TV and Samsung, holding an arrow, OK, Home or Back is a real long press on the TV ([more](using-beam.md#holding-a-remote-key)). Let go of the key or drag off the button to stop. A hold also ends when the window loses focus or closes, when the connection drops, when the Remote changes to another TV, and when you go to the text box. A key held for 30 seconds is let go.

An Android TV that listens has a microphone key too, between Home and Info. Hold it, or `v`, while you talk to the TV. The key is filled while the TV listens, and a line over the touchpad says how it goes. Nothing of the sound is saved or logged. This was tried on a simulator only ([more](using-beam.md#talking-to-an-android-tv)).

The bottom row of the Remote follows what's on the TV. While YouTube is open on an LG, an Android TV, a Fire TV or a Roku, a key between the volume and the playback keys goes to the search box. While an LG or a Roku TV shows one of its HDMI inputs, that key lists the inputs at the top of the touchpad: pick one by the name the TV gives it. When the TV doesn't say what's on, the row has its usual keys. No other key ever moves.

A cast shows under the touchpad, with its place in the queue, subtitles, a bar to move through it, ten seconds back and forward, pause, next and stop. With more than one video in the queue, a button opens the queue in the Cast window. If the cast is on another TV than the Remote's, it says so (*Casting on den*), and its buttons are for that TV. Then it has no bar to move through it, and no ten seconds back or forward. [This computer's sound over Bluetooth](using-beam.md#this-computers-sound-over-bluetooth) only has stop: to pause it, pause what plays on the computer.

With Sonos speakers set up, the caster has a button for each above the search box, beside the TVs. Pick one or several to hear only the sound there, [together](using-beam.md#one-song-on-several-speakers). Before it changes the speakers' groups or stops something that plays there, it says what would change and asks. While it plays there, two buttons under the playback keys make all of these speakers quieter or louder. In a home without a TV the caster plays on speakers only, and the Remote of a Sonos speaker has a **Caster…** button for it.

## Find a room, app, show or scene

Run `rimokon palette` on Linux, with Quickshell or Qt 6. Search by room and action together, for example `den YouTube`. The arrows move the selection. Check the name below the action, then press Enter. Escape closes the window. Opening, searching and cancelling use saved data only. Selecting a room opens its Remote without turning it on or changing your default. With speakers alone you can mute or unmute a named speaker.

Favourites come from `apps` in your settings. A saved list from the TV can narrow the choices. **Unverified** and **Old app list** mean installation is uncertain. To ask the TV, run `rimokon -t =den apps --refresh` separately. Only known apps with a launch action for that driver are offered. On a Roku or a Fire TV, apps and shows are offered once it has listed what's on it.

Your [saved shows](using-beam.md#a-button-for-a-film-a-series-or-a-clip) come after each TV's apps, in the order of your settings, as on the remotes: *Open family night in Netflix*. Search by the show's name, its service and the room. A row says before you choose it that only the app opens. An app or a show from the palette does what its button does: it starts at the app's [own volume](configuration.md#volume-limits), and a Samsung or a Fire TV that's asleep is turned on first. The TV must be paired already. The palette never has a TV ask. The window closes once it's done. If the app opened without its own volume, the window stays and says why: press any key or click to close it.

The palette accepts the [same safe actions and exact device names as schedules](using-beam.md#recurring-schedules), and `show NAME` for a saved show. A scene with no room specified is offered separately for each eligible TV. Lines using `-t` or `-s` name their own targets. For example, a scene containing `-t den mute` and `-s bar mute` shows both destinations. Press Enter a second time to run it, or Escape to cancel. If a device, favourite or scene changed, reopen the palette. If a later step fails, earlier steps can already have run.

Omarchy uses **Super+Shift+Space** for the top bar. If **Super+Alt+P** is free in your bindings, add this line to `~/.config/hypr/bindings.lua`:

```lua
o.bind("SUPER + ALT + P", "Rimokon palette", "rimokon palette")
```

On Omarchy, [`rimokon omarchy install keys`](#keys-the-menu-and-the-media-keys) adds it, with the others, if it's free. There is no automatic binding. What you type stays in the window, and none of it is saved. Other launchers can read `rimokon palette --json` and pass the selected row's `id` as one argument to `rimokon palette --run ID`. Show every target. For rows with `confirm: true` ask first, then add `--confirm`. A row of the kind `show` has the `service` too, and `app_only: true` if only its app opens: say so first. Discard the old list on a refusal. Never substitute search text for the ID.

## On the Omarchy bar

On [Omarchy](https://omarchy.org) (4.6 or newer), the `eyad.rimokon` plugin puts the TV on the bar. Click its icon for the panel, from the top:

- **What it controls**, and how that is: *LG webOS · On · YouTube*. With more than one TV or speaker set up, click the name for a list of them. The round button turns the TV, or an AV receiver, on or off.
- **What plays there**, when that's known: a cast from this computer, with its place in the video and previous, pause and next, or what the TV says it plays. A click on the title opens the caster, or the Remote. [This computer's sound over Bluetooth](using-beam.md#this-computers-sound-over-bluetooth) has a stop button instead of those, and the key that pauses says where to pause it.
- **The volume**, under the name of what it changes: the TV's own speakers, or the speaker linked to the TV. An AV receiver says its level in dB, and goes up and down.
- **Use as display**: the TV as [a wireless screen](wireless-screen.md), beside this one or showing the same. With two TVs or more, **Move to…** [goes on with what's on the TV on another one](using-beam.md#move-playback-to-another-tv). The first TV goes on until the other one plays (a film in Plex is paused first), and what the move did, or why it couldn't, is said below.
- **Remote** and **Cast**, which open the windows above for the same TV.

Picking another TV changes only what the panel controls, and the TV its **Remote** and **Cast** open on (a running remote asks before switching, as above); every action goes to the TV it was started for, a volume change still being sent included. If a room is removed, an action already accepted for it fails instead of matching a similarly named room. **Make … the default** at the end of the list makes the picked TV the one `rimokon` and new windows start on (`rimokon use`). A title set in the widget's settings shows under the TV's name, as a note.

A speaker picked from the list is there on its own: its volume, mute and, on a Sonos, Play and Pause. If another speaker could [play along with it](using-beam.md#speakers-that-play-together), **Group** shows who does, and has one join or leave. The TV's controls are hidden meanwhile, and the default TV and its linked speaker stay as they are. **Remote** then opens the Remote on that speaker; in the Remote too there's a button for each TV and speaker. An open Remote asks before it changes to another one, and the caster stays on its TV. With only speakers set up, both start on the first one. On a speaker the Remote's window is only as tall as its controls, and it has a TV's height again when you go back to one. A tiled window, or one you made taller, keeps its height, with the speaker's controls in the middle. If a speaker is taken out of your settings, its controls are gone until you pick another speaker or TV: nothing goes to another speaker in its place.

**From the keyboard**, everything in the panel works too. The arrow keys go through it, and Enter presses what's lit:

| Key | Does |
|---|---|
| ↓ ↑ ← → | Go through the panel. On the volume, and before you've gone anywhere, ← and → make it quieter and louder (in Arabic the other way round, as the slider goes) |
| Enter | Presses what's lit, else opens the Remote |
| Space | Presses what's lit, else pauses or plays |
| P, M, + and − | The power, mute, and the volume |
| D | The list of TVs and speakers |
| S | The TV as a display, on or off |
| O, C | Opens the Remote or the caster |
| R | Asks the TV and the speaker again |
| Escape | Closes the list that's open, then the panel |

One icon says how the TV is: a TV, one with a play sign while something plays, or one crossed out while it's off or away; two screens while it's a display of this computer; or a speaker. With two monitors or more, the icons on all the bars show the same, and the TV is asked once for all of them. While the screen is locked or the bar is hidden, nothing is asked at all.

While the Remote is open on LG, the TV’s own volume and mute reach the panel immediately for that same TV; a linked speaker’s level still comes from the speaker.

If the remote loses its connection while typing, it keeps the draft in the text box and pauses live typing. Check and clear the search field on the TV, copy any text you want to keep, and click **Start fresh** after the remote reconnects. Typing resumes from an empty box. Text typed before the remote first connects is not lost: it waits in the box and is typed on the TV once the connection is ready.

<p align="center">
  <img src="../assets/omarchy-panel.png" width="250" alt="The panel under its icon on the Omarchy bar: the living room TV is on and plays a video from this computer. Below are the volume of its soundbar, Use as display, Move to, and two buttons: Remote and Cast">
  <img src="../assets/omarchy-panel-light.png" width="250" alt="The same panel in a light theme">
  <img src="../assets/omarchy-panel-ar.png" width="250" alt="The same panel in Arabic, laid out from right to left">
  <br>
  <sub>The panel in two themes, and in Arabic</sub>
</p>

### Install, update and remove

Rimokon (the `rimokon` command) and the widget install separately, in either order:

- **Rimokon first** (from the AUR, say: `yay -S rimokon-bin`): `rimokon setup` sets up your TV and then, on Omarchy, offers to add the widget and [the rest](#rimokon-omarchy) to your desktop. It shows what it would change and asks first, and changes nothing without a yes; with no terminal to ask in, it doesn't ask or change anything.
- **The widget first:** add it from [its own repository](https://github.com/eyadsibai/omarchy-rimokon-plugin):

  ```sh
  omarchy plugin add https://github.com/eyadsibai/omarchy-rimokon-plugin --enable
  ```

  Until `rimokon` is on the `PATH`, its panel shows **Install Rimokon**, which opens a terminal running the install: `yay -S --needed rimokon-bin` (or `paru -S --needed rimokon-bin`) on Arch and Omarchy, else `nix profile install github:eyadsibai/rimokon` or `brew install eyadsibai/tap/rimokon` when you have Nix or Homebrew, else a pointer to the [install steps](../README.md#install). While `rimokon` is missing, the widget looks for it on the `PATH` (every 20 seconds for 10 minutes after **Install Rimokon**, else every 2 minutes); once it's there, the panel offers **Set up**.

After `install.sh`, which copies the widget in, `rimokon omarchy install widget` puts it on the bar.

**To update:** Rimokon comes with your system's updates, but the widget doesn't, and each release of Rimokon has a widget that goes with it. The panel says when there's a newer one: press **Update** in its last row. Or run this, which looks after the other parts too:

```sh
rimokon omarchy install
```

It shows what's out of date and renews it once you say yes, and offers the parts that you don't have. `rimokon omarchy` and `rimokon doctor` only look. (By hand, it's `omarchy plugin update eyad.rimokon` and then `omarchy restart shell`. Without the second one, the bar goes on with the old widget.) If Rimokon says that your settings are still in a folder with the old name, the panel's **Move my settings** [moves them](configuration.md#the-new-name-rimokon).

If the widget on your bar is still `eyad.beam`, from v0.12 or older, run `omarchy plugin remove eyad.beam`, then `rimokon omarchy install`. In your own key bindings, write `eyad.rimokon` for `eyad.beam`.

**To remove:** `rimokon omarchy remove` takes the widget off the bar, and the menu, the window rules and the keys away if you had them. Rimokon itself and your settings stay.

### Use the widget

The widget is a single icon, so it fits a vertical bar (at the left or right) as well as one at the top or bottom. Click it for the panel, right-click it to ask the TV again. Scroll over it to change the volume, 2 for each notch, and middle-click it to mute: on the speaker picked in the panel, else the linked speaker, else the TV, as the panel's slider does. Several notches at once are sent as one change, within your [volume limits](configuration.md#volume-limits). While the TV is off or the speaker doesn't answer, scrolling and middle-clicking do nothing.

While a [sleep timer](using-beam.md#a-sleep-timer) runs (`rimokon tv off --in 45m`), the panel says when the TV turns off, *Off in 32 min*, with a button to cancel it, and the widget's tooltip says so too. The panel also says what a [schedule](using-beam.md#recurring-schedules) does next to the TV or speaker it controls.

Until a TV is set up, the widget's panel offers **Set up**, which runs `rimokon setup` for you, and later **Set up devices** does the same. If the TV doesn't take commands from this computer, the panel offers **Pair the TV**. Opening the standalone Remote with nothing set up shows the setup command. If you have only a speaker, the panel and the Remote control it, and you can add a TV with `rimokon setup`.

While the TV is a display of this computer, Omarchy's screensaver and lock wait, so the screen doesn't go dark in the middle of it. The widget's setting **Stay awake while the TV is a display** switches that off, and **Stay awake while casting** does the same for a video that goes from this computer to a TV.

### `rimokon omarchy`

The widget is one of four things that Rimokon can add to an Omarchy desktop. One command adds all of them:

```sh
rimokon omarchy install
```

It shows what it would change and asks first. To have only some of them, name them: `rimokon omarchy install menu keys`.

| Part | What it adds |
|---|---|
| `widget` | Rimokon on the bar |
| `menu` | The **TV** submenu in the Omarchy menu (Super+Space) |
| `windows` | The Remote opens at the right edge, halfway up, and is there on every workspace; drag it by its header to move it. The caster and the palette open in the middle |
| `keys` | [Keys for the TV](#keys-the-menu-and-the-media-keys), but only those that do nothing else on your computer |

`rimokon omarchy` says which of them are there, and whether one is out of date after an update. `rimokon omarchy install --print` shows the changes without making them, and `rimokon omarchy remove` takes all of it away again, or the parts you name.

The windows and the keys are in a file of Rimokon's own, `~/.config/hypr/rimokon.lua`, and one line at the end of your `hyprland.lua` reads it. Nothing else in your Hyprland settings changes. To have a key or a window otherwise, write it in `hyprland.lua` below that line; a later `rimokon omarchy install` leaves it alone. If another tool manages your settings, so that they can't be written, the command says which line to add there yourself.

### <a name="keys-the-menu-and-the-media-keys"></a>Keys and the menu

`rimokon omarchy install keys` adds these, but for those that already do something on your computer:

| Keys | What they do |
|---|---|
| Super+Shift+R | Open the Remote, or close it |
| Super+Alt+P | [Find a room, app, show or scene](#find-a-room-app-show-or-scene) |
| Super with the volume keys or the mute key | The volume of the TV, or of its speaker |
| Super with the play key | Pause what plays on the TV, or go on with it |
| Super+Alt+D | The TV as [a wireless screen](wireless-screen.md), on or off (only offered with Sunshine installed) |

The volume, play and screen keys ask the widget, so they need it on the bar. What a key did shows on the screen for a moment, as it does for this computer's own volume, and a notification says why it couldn't.

To bind the Remote to another key, add it to `~/.config/hypr/bindings.lua` yourself (it needs no widget on the bar):

```lua
o.bind("SUPER + F10", "TV remote", "rimokon remote --window --toggle")
```

That always toggles the Remote without switching a running app to another TV. The widget's `omarchy-shell eyad.rimokon remote` shortcut also closes an open Remote, even if the panel has selected another TV. Closing the Remote with either shortcut also dismisses a pending TV-switch question raised by that window. If the Remote is closed, the widget opens it for the selected TV, asking before switching a running app.

Anything the widget does can be bound the same way, with `omarchy-shell eyad.rimokon <command>`:

| Command | Does |
|---|---|
| `remote` / `caster` | Open (or close) the remote / open the caster window (both run `rimokon ... --window`) |
| `toggle` / `open` / `close` | The bar panel |
| `togglePower` | TV on or off |
| `volumeUp` / `volumeDown` / `toggleMute` | The volume of the speaker picked in the panel, else of the one linked to the TV, or the TV's own when none is linked. On a Denon or Marantz receiver a press is half a dB |
| `toggleScreen` / `mirrorScreen` / `extendScreen` / `toggleHeadless` | The TV as a wireless screen |
| `scene <name>` | Run a scene |
| `playPause` / `next` / `previous` | What plays, as the panel shows it |
| `setup` | Run `rimokon setup` in a terminal |
| `install` | Install Rimokon in a terminal (for the widget added first) |
| `status` / `refresh` | Print the summary / ask the TV again |

The **TV** submenu in the Omarchy menu (Super+Space) has the remote, casting, power, the wireless screen, setup and, when they apply, LG Developer Mode and the firewall. It works without the widget too. `rimokon menu install` / `rimokon menu remove` add or take it away (it lives in `~/.config/omarchy/extensions/omarchy-menu.jsonc`, between marker comments). If you added it with v0.13 or older, run `rimokon menu install` again after updating: the old rows run the command by a name it no longer has.

The widget also puts the TV in your [media keys](using-beam.md#media-keys).

### Languages

The bar widget, remote and caster follow the language picked under *Setup > Region > Language* on Omarchy, and the desktop's language (`LANGUAGE`, `LANG`) elsewhere. They are translated into **English** and **Arabic** (right-to-left, with the touchpad, arrows and seek bars kept the way the TV sees them). Adding a language is a file in each: copy the remote app's [`i18n/en.json`](../apps/linux/i18n/en.json) and the widget's [`i18n/en.json`](../.config/omarchy/plugins/eyad.rimokon/i18n/en.json) to `i18n/<code>.json` beside them (codes as in Omarchy, e.g. `de`, `pt-BR`), translate the values, keep every `%1`, and run the tests; anything missing falls back to English.

## On a Mac: the menu-bar app

Hold an arrow in the Remote with the mouse or keyboard to move through a list. On a TV without native holds, pressing an arrow sends one step immediately and starts repeating after 400 ms. On Android TV and Samsung the TV repeats the key by itself, and you can also hold OK, Home and Back for its long-press action. Release the key or drag off the button to stop. Leaving the window, switching outputs or typing in the text box cancels a hold. The TV volume buttons repeat in individual steps so each change respects your volume limits.

A key that the TV doesn't take within about a second is dropped, and never comes later. The line under the TV's name then says *Not sent, the TV is taking too long*, or for a speaker that it didn't answer. The same goes for mute and for volume steps. If you move the volume slider while the TV is slow, it goes to the last level you chose.

**Rimokon for macOS** is a native menu-bar app over the same commands, for a Mac with an M1 or newer and macOS 13 or newer. The menu bar has the TV's power, volume, scenes, a TV picker and **Move to…** to [go on watching on another TV](using-beam.md#move-playback-to-another-tv), and while a [sleep timer](using-beam.md#a-sleep-timer) runs, *Off in 32 min — Cancel*. It also says what a [schedule](using-beam.md#recurring-schedules) does next to the TV or speaker it shows. From it open the same **Remote** (round D-pad, touchpad, typing, YouTube search, the same keys, the same [app buttons](using-beam.md#app-buttons-your-favourites)) and **Cast** (your videos with thumbnails, or a Jellyfin or Plex library's, now playing, the queue) windows. The Remote's bottom row follows what's on the TV, and a cast shows under the touchpad, as on Linux. If a cast fails, the Cast window says why, and in a broadcast on which TV. With Sonos speakers set up, **Play on** in the Cast window lists them as well. Pick one or several to hear only the sound there, [together](using-beam.md#one-song-on-several-speakers). Before that changes the speakers' groups or stops something that plays there, the window asks. In a home without a TV, the menu bar has the Cast window too.

While the Remote is connected to an LG TV, changes made with the TV's own remote update its volume and mute at once in the Remote and in the menu panel if it shows the same TV. Each panel keeps the linked or independently selected speaker's level when that speaker plays the sound. For the TV's own audio, a volume, mute or unmute command still in progress keeps the value you chose until it finishes. If a status check finds a different LG receiver, the Remote replaces the old connection and only sends live remote commands when the connection matches. When you were typing, the draft remains in the text field: check and clear the new TV's field, then choose **Start fresh**. The Mac app needs a current `rimokon` executable to verify an LG remote connection. If the Remote asks you to update Rimokon, its status, power and volume controls can still use the installed CLI.

A Remote that loses its TV connects again by itself, and tries every 3 seconds for as long as its window is open. Until then it says [why the TV can't be controlled](using-beam.md#when-a-tv-cant-be-controlled), and so does the panel. Those tries don't turn the TV on, and don't have a TV that isn't paired ask about this Mac. Opening the Remote does. If you had typed something, or the TV showed its keyboard, check the field on the TV and choose **Start fresh**.

The device picker lists all speakers, including those linked to a TV. Selecting a speaker controls that room independently without changing the CLI's default TV or its speaker link. Choose the current TV in the device picker to return to TV controls; the panel's existing TV selector changes the default. In a speaker-only home the first configured speaker is selected automatically. The panel and Remote show the speaker's name, volume, mute and Play/Pause when its native driver supports those actions, and **Group** when another speaker could [play along with it](using-beam.md#speakers-that-play-together). A new Remote opens on the panel's selected speaker. An open Remote keeps its own speaker choice and asks before changing output. If the speaker disappears, its controls become unavailable until you choose another output. Returning from a speaker to the confirmed TV keeps that TV as the Remote's target. TV-only controls are hidden on a speaker selection.

<p align="center">
  <img src="../assets/mac-panel.png" width="300" alt="Rimokon's menu-bar panel on a Mac: power, two TVs, volume, scenes, what's casting">
  <img src="../assets/mac-remote.png" width="300" alt="The Remote window in the Mac app: scenes, a YouTube search box, the touchpad, app buttons and a round D-pad">
  <br>
  <img src="../assets/mac-cast.png" width="640" alt="The Cast window in the Mac app: a video library with thumbnails, now playing and the queue">
</p>

`brew install --cask eyadsibai/tap/rimokon` installs it (with the `rimokon` command). From a source checkout, `macos/build-app.sh --install` builds `~/Applications/Rimokon.app` instead (needs Xcode's command-line tools); it isn't notarized, so the first time, right-click it and choose Open. `open rimokon://remote` and `open rimokon://cast` open its windows from scripts and Shortcuts. The bundle identifier stays `tv.beam.Beam`, preserving the app’s settings and permissions.

From macOS 15 on, the Mac asks whether Rimokon may find devices on your local network. Allow it, or the app reaches no TV. You can change that later in **System Settings**, **Privacy & Security**, **Local Network**.

The app is also what lets [`rimokon cast --audio desktop`](using-beam.md#cast-only-the-sound) play this Mac's sound on a TV, and on [Sonos speakers](using-beam.md#one-song-on-several-speakers), from macOS 14.2 on. The first time, macOS asks whether **Rimokon Sound**, a small app inside it, may record the Mac's sound. It runs only while you cast that, and records nothing to a file.

With an [Android TV that listens](using-beam.md#talking-to-an-android-tv), the Remote has a microphone key under Home. Hold it, or `v`, while you talk. Rimokon Sound records then, and also for `rimokon voice` in a terminal. macOS asks whether it may use the microphone, the first time and again after an update. Allow it, then talk again. If you have refused it before, turn on **Rimokon Sound** in **System Settings**, **Privacy & Security**, **Microphone**. This was tried with a stand-in for the microphone and a simulated TV only.

### From Raycast

The [Raycast extension](../raycast/README.md) turns a TV on or off, sets its volume, plays video files on it, runs a scene, and opens the app's Remote window. It needs Rimokon 0.14 or later.

It isn't in the Raycast Store yet. Its tests use simulated TVs and a stand-in for Raycast. It hasn't been tried in Raycast on a Mac. To load it, install [Node.js](https://nodejs.org) 22.22.2 or newer and get the source, then run:

```sh
cd raycast
npm ci
npm run dev
```

The commands appear in Raycast, and stay there when you stop `npm run dev` with Ctrl+C.

## Try the controls in a browser

The [design of the panel, Remote and Cast](design/remote-controls.md) has examples that run in a browser, for Omarchy, macOS and standalone Linux. Try [Previous, Play/Pause and Next](design/remote-controls.md#playback-in-the-panel) from the panel while a TV app is playing. In the [two-room example](https://rimokon.dev/remote-study.html?setup=switch), switch Remote to Bedroom while a film keeps playing in Living room. The [Windows tray preview](design/remote-controls.md#windows-tray-preview) explores the same actions for a future port. All examples use simulated devices. The instructions above describe the apps as they are now.
