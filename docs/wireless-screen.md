# The TV as a wireless screen

Use an LG or Android TV as a wireless 4K monitor, or mirror your screen on it (Linux).

`rimokon screen` streams your desktop to the TV over Wi-Fi with [Sunshine](https://github.com/LizardByte/Sunshine) on the laptop and Moonlight on the TV ([moonlight-tv](https://github.com/mariotaku/moonlight-tv) on LG, [Moonlight Game Streaming](https://play.google.com/store/apps/details?id=com.limelight) on Android TV). It needs Linux with [Hyprland](https://hypr.land), and an LG or Android TV. A Mac can't do it. There are two layouts:

| Layout | `rimokon screen extend` (default) | `rimokon screen mirror` |
|---|---|---|
| What the TV shows | A **separate, extra monitor** beside yours (4K, scale 2), with its own workspaces | **The same thing as your screen** |
| Good for | Movies or a browser on the TV while you keep working | Showing people what's on your laptop |
| Windows | Move a window or workspace to the `TV` monitor to put it on the TV | Everything on your screen appears on the TV |

`rimokon screen status` (and the bar) always says which one is on: `extra screen TV, streaming` or `mirroring eDP-1, streaming`. Switch at any time with `rimokon screen mirror` / `rimokon screen extend`, or the bar's screen row (`x` key); `rimokon screen off` stops streaming and puts the TV back on what it was showing. If the TV stops answering while it streams, it says so, and the next `rimokon screen off` tries again; if the TV won't open that app any more, it's left on its Home screen.

`rimokon headless on` adds a virtual monitor without starting Sunshine. `rimokon headless off` also ends a wireless stream and restores the desktop, just like `rimokon screen off`.

`rimokon screen audio tv` and `rimokon screen audio local` say where the sound goes while it streams: to the TV, or to this computer. If that can't be changed, or you stop it in the middle, the sound goes where it went before, and Rimokon says so.

If it can't start, or you stop it (Ctrl-C) while it's starting, your desktop goes back to how it was: the monitor, the sound, your own Sunshine, and the stream from before if you were switching. It says what it's putting back. If something doesn't answer in time, it says so and gives your terminal back; `rimokon screen off` tries again.

### One-time setup: `rimokon screen setup`

Run it, and run it again after each step: it checks every piece in order, marks each one ✓ (done) or ✗ (to do), and says exactly what to do next.

```sh
rimokon screen setup
```

1. Linux and Hyprland.
2. Sunshine installed on the laptop (it gives the install command for your distribution), and Sunshine's own login set.
3. The TV: an LG or Android TV (`rimokon -t <tv> screen setup` for another one).
4. On LG: Developer Mode on, Moonlight installed on the TV, and the [renewal timer](#keeping-lg-developer-mode-alive) on. When the timer is installed but off, it offers to turn it on (`systemctl --user disable --now rimokon-devmode-renew.timer` turns it off again).
5. On Android TV: Moonlight installed (Rimokon checks with the TV's [network debugging](using-beam.md#android-tv-network-debugging-adb) on; without it, install *Moonlight Game Streaming* from Google Play).
6. Paired: if Sunshine doesn't know the TV yet, it offers to pair it (below).
7. Then it offers a test: the screen on, then off.

It only does a step after you say yes, and only the steps that can be undone: turning the timer on, pairing, saving the YouTube account, the test. Installing Sunshine, Developer Mode and Moonlight on the TV is up to you; the steps are below.

On an LG it also says what happens when YouTube asks “Who's watching?”. If a video had to wait for that, it offers to have Rimokon [choose the account](using-beam.md#youtube-asks-whos-watching) from then on.

### When the TV doesn't connect

Moonlight connects to this computer, so a firewall or a VPN here can keep the TV out while the remote still works. When no TV has connected, `rimokon screen on`, `extend` and `mirror` say what's in the way, or what to check when they can't tell; `rimokon screen status` does so once Sunshine has run for a minute. `rimokon doctor` has the details.

- **Firewall:** with ufw on, `rimokon firewall` offers to let the TV's address, and no other, reach the ports Moonlight needs: TCP 47984, 47989 and 48010, and UDP 47998 to 48000 (they move with `port` in Sunshine's settings). It asks first, once the wireless screen has been on. Port 47990, Sunshine's own page, stays closed. `rimokon firewall remove` takes the rules away again, those for casting too, also when the ports have changed since.
- **VPN:** a VPN that takes your home network too, such as Tailscale accepting another computer's subnet routes, carries off this computer's answers to the TV. See [Troubleshooting](troubleshooting.md).

### Pairing from the terminal: `rimokon screen pair`

`rimokon screen pair` (which `rimokon screen setup` runs when the TV isn't paired) opens Moonlight on the TV, the way `rimokon screen on` does. Pick this computer in Moonlight, and it shows a PIN; type it where Rimokon asks, *type the PIN shown on the TV*, and Rimokon gives it to Sunshine. No browser and no certificate warning.

Sunshine wants its login for that: the username and password you made for its web page, <https://localhost:47990>. Rimokon asks for them each time it pairs and doesn't keep them: Sunshine stores only a salted hash, and Rimokon never changes a login you have. When Sunshine has no login yet, Rimokon offers to make one (Sunshine's own, for that page too). Rimokon talks only to Sunshine on this computer (127.0.0.1), checks that it's Sunshine answering by its own certificate before it sends anything, and never puts the PIN or the password on a command line or in a log.

Forgot the login? Stop the screen (`rimokon screen off`), set a new one with `sunshine --creds <username> <password>`, and pair again. `rimokon screen pair --web` opens Sunshine's own page instead, to pair there. If `xdg-open` is missing or cannot start, Rimokon says so; open <https://localhost:47990> in your browser manually.

### By hand (LG)

What `rimokon screen setup` walks you through, step by step:

1. **Sunshine on the laptop.** On Omarchy: `sudo pacman -S sunshine`. Elsewhere, see [Sunshine's install guide](https://docs.lizardbyte.dev/projects/sunshine/). If you already run Sunshine as a user service, `rimokon screen` stops it while it streams and `rimokon screen off` starts it again.
2. **Developer Mode on the TV.** Install *Developer Mode* from the LG Content Store, sign in with a free [LG developer account](https://webostv.developer.lge.com/), turn it on, and let the TV restart.
3. **Moonlight on the TV.** With the TV on and its Developer Mode SSH key already authorized, run `rimokon devmode install moonlight`. Rimokon downloads the pinned Moonlight 1.6.36 release from the [Homebrew Channel's upstream repository](https://repo.webosbrew.org/apps/com.limelight.webos/), checks the manifest and package SHA-256 before uploading, and prints each step. The installer uses OpenSSH and the same saved connection as `rimokon devmode fetch`.

   If you already have an authorized SSH key without webOS Dev Manager, save an entry like this in `~/.webos/ose/novacom-devices.json`. Keep other entries in the array. Replace `<ip>` with the exact address of the selected TV in Rimokon's settings, and point `privateKey` at your authorized key in `~/.ssh/`.

   ```json
   [
     {"host": "<ip>", "port": 9922, "username": "prisoner", "privateKey": "lg-key"}
   ]
   ```

   Keep the entry and the key private. The first connection saves the TV's own SSH key in `keys/lg-devmode-known-hosts`. If the TV has another one later, Rimokon stops and names the line in that file. Was the TV reset, or has another device taken its address? Take the line out only when you know, as Rimokon never does it for you. If Moonlight is on the TV already, it's left alone. If the TV drops the connection while it's being installed, look at the TV's apps before you try again.
4. **Pair once.** Run `rimokon screen pair`, pick this computer in Moonlight on the TV, and type the PIN it shows. (Or by hand: run `rimokon screen on`; Moonlight shows a PIN on the TV; open <https://localhost:47990> on the laptop, accept its self-signed certificate, and enter the PIN under *PIN*.) From then on, `rimokon screen on` opens Moonlight straight into the stream, with nothing to click on the TV.
5. **Keep Developer Mode alive** with the timer below; otherwise Moonlight disappears after 1000 hours.

### By hand (Android TV)

No developer mode is needed: Moonlight is in Google Play.

1. **Sunshine on the laptop**, as for LG above.
2. **Moonlight on the TV**: install *Moonlight Game Streaming* from Google Play on the TV.
3. **Pair once.** Run `rimokon screen pair`. Rimokon opens Moonlight on the TV; pick this computer there, and type the PIN Moonlight shows. (Or by hand: open <https://localhost:47990> on the laptop, accept its self-signed certificate, and enter the PIN under *PIN*.)

After that, `rimokon screen on` opens Moonlight and you pick this computer and *Desktop* on the TV. With the TV's [network debugging](using-beam.md#android-tv-network-debugging-adb) on, it goes straight into the stream, with nothing to pick: Rimokon opens Moonlight's shortcut to this computer's Desktop over ADB. `rimokon screen off` closes Moonlight (with network debugging) and puts back the app the TV showed before, or the home screen. If Moonlight couldn't be closed, the next `rimokon screen off` tries that again, and leaves the app that you have opened since.

### Keeping LG Developer Mode alive

LG ends Developer Mode after 1000 hours, and the apps that you installed with it stop working. A timer can renew it every week. For that Rimokon needs the TV's Developer Mode token. `rimokon devmode fetch` reads it over the SSH connection from above, whose entry has to have the address that the TV has in your settings. Or give it with `rimokon devmode set <token>`.

`rimokon devmode status` shows how long the TV still has. Once that works, `rimokon setup` offers to turn the timer on, and `rimokon setup --yes` does it without asking. One timer renews all your LG TVs.

**From the AUR, `.deb` or `.rpm` package**, which installs the timer, just enable it:

```sh
systemctl --user enable --now rimokon-devmode-renew.timer
```

If you installed from source before, [take the old copy out first](install.md#ubuntu-debian-fedora), or it runs in place of the package's.

**From a source checkout**, copy the units in first:

```sh
mkdir -p ~/.config/systemd/user
cp ~/dev/rimokon/examples/systemd/rimokon-devmode-renew.* ~/.config/systemd/user/
systemctl --user daemon-reload && systemctl --user enable --now rimokon-devmode-renew.timer
```

**On a Mac**, the same with launchd. Copy the agent in, from Homebrew:

```sh
mkdir -p ~/Library/LaunchAgents
cp "$(brew --prefix)/share/rimokon/examples/launchd/io.github.eyadsibai.rimokon.devmode-renew.plist" ~/Library/LaunchAgents/
```

or from a source checkout:

```sh
mkdir -p ~/Library/LaunchAgents
cp ~/dev/rimokon/examples/launchd/io.github.eyadsibai.rimokon.devmode-renew.plist ~/Library/LaunchAgents/
```

then load it:

```sh
launchctl load ~/Library/LaunchAgents/io.github.eyadsibai.rimokon.devmode-renew.plist
```
