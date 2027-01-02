# Installing Rimokon

The quick way is in the [README](../README.md#install). This page has the details: what Rimokon needs, tab completion, and [coming from version 0.13 or older](#coming-from-013-or-older).

After installing, try [`rimokon demo`](using-beam.md#try-it-without-a-tv) before setup. It starts a simulated TV and speaker on your computer. The bundled clip plays offline with no extra tools. The optional tools below are for your own devices and media.

## Roku TV or streaming player

The [Roku remote](using-beam.md#roku-tvs-and-players) uses the built-in local control protocol. No extra package or pairing code is needed. Enable **Control by mobile apps** on the Roku if it refuses commands. Tested on the simulator only.

## Amazon Fire TV

[Fire TV support](using-beam.md#amazon-fire-tv) uses the TV's own ADB debugging. Rimokon speaks to it itself, so you don't need the `adb` program. `rimokon setup` says what to turn on. Sticks with Vega OS can't be controlled. Tested on the simulator only.

## What you need

Only the bar widget needs Omarchy. Pick the parts that match your setup:

| You have | What works |
|---|---|
| Any Linux and an LG, Samsung, Android/Google or Fire TV on your network | The remote, volume, apps, YouTube, scenes |
| A Chromecast or Nest display | Casting, volume, YouTube (Google Cast) |
| …plus `ffmpeg`, and optional `yt-dlp` for web links | Casting files and links (most smart TVs, and Google Cast devices) |
| …plus Hyprland, Sunshine, and Moonlight on an LG TV (needs LG Developer Mode) or an Android TV | `rimokon screen extend` and `rimokon screen mirror` ([setup](wireless-screen.md#the-tv-as-a-wireless-screen)) |
| …plus `adb`, and network debugging on an Android TV | Screenshots, every app on the TV's home screen, what's playing and seeking ([network debugging](using-beam.md#android-tv-network-debugging-adb)) |
| …plus any desktop with MPRIS (GNOME, KDE, Hyprland with playerctl) | Media keys and the desktop's player widget control the TV (`rimokon mpris`) |
| Linux, and a TV plugged into this computer by HDMI, with a CEC adapter (below) and `libcec` | The TV's power, volume and keys, and switching it to this computer, with no network (HDMI-CEC). No apps, YouTube, typing or casting |
| …plus [Quickshell](https://quickshell.org), or Qt 6 from [your system's own packages](#ubuntu-debian-fedora) | The remote and caster windows (`rimokon remote --window`, `rimokon cast --window`) and the palette (`rimokon palette`) |
| …plus Omarchy (4.6 or newer) | The `eyad.rimokon` bar widget, which opens those windows, and the TV submenu |
| Instead of Linux: a Mac with an M1 or newer, and macOS 13 or newer | The remote, casting (with hardware encoding), scenes, and the [menu-bar app](omarchy-and-mac.md#on-a-mac-the-menu-bar-app). Not the wireless screen or media keys |

Packages:

- **Required:** the standalone Go executable and FFmpeg for casting. Rimokon itself requires neither a Python interpreter nor jq.
- **Optional web extraction:** `yt-dlp` for casting web links and listing YouTube search results. `rimokon youtube search --on-tv` searches directly in the LG TV’s YouTube app.
- **Building from source:** [Go](https://go.dev/dl/) 1.24 or newer. `install.sh` uses it to build the Go executable `rimokon`; without Go, `install.sh` stops and installs nothing. The packages (Homebrew, the AUR, Nix) build or bring it for you
- **Optional:** `avahi` (looks up an LG TV that has no address in your settings; macOS does this with Bonjour), `sunshine` and Moonlight (for `rimokon screen`), `ufw` (only if you run a firewall; see `rimokon firewall`), `libcec` (`cec-client`, for [a TV over HDMI-CEC](#a-tv-over-hdmi-cec), Linux only), `adb` (an Android TV's [network debugging](using-beam.md#android-tv-network-debugging-adb), from Android's platform-tools: `sudo pacman -S android-tools` on Arch, `brew install android-platform-tools` on a Mac, `nix profile install nixpkgs#android-tools`, `sudo apt install adb` on Debian and Ubuntu), `pw-record` or `arecord` ([talking to an Android TV](using-beam.md#talking-to-an-android-tv) from Linux: PipeWire has the first and `alsa-utils` the second. On a Mac that needs the Rimokon app instead). A Sonos, a Denon/Marantz (HEOS) or a Yamaha MusicCast speaker needs nothing extra: Rimokon speaks to it itself

Rimokon and `rimokon doctor` suggest how to install a missing tool on your system. If Rimokon can't identify your distribution, it shows the commands it knows for that tool.

The Homebrew formula, the AUR package and the Nix flake bring Rimokon and FFmpeg. The `.deb` and `.rpm` recommend FFmpeg, yt-dlp and [what the windows run on](#ubuntu-debian-fedora).

### What each program is for

| Program | Needed for | Arch (`pacman`) | Homebrew | Nix flake |
|---|---|---|---|---|
| `go` ≥ 1.24 | building the standalone `rimokon` executable from source; the packages build it | `go` (build only) | `go` (build only) | (build only) |
| `bash` ≥ 4 | checkout installer only (macOS ships 3.2) | `bash` | `bash` | — |
| `ffmpeg`, `ffprobe` | casting (probing, transcoding, subtitles, thumbnails) | `ffmpeg` | `ffmpeg` | `ffmpeg-headless` |
| FFmpeg with libass | optional: [a full-screen message](using-beam.md#show-a-full-screen-message) on the TV | `ffmpeg` | `ffmpeg-full`, beside `ffmpeg` | `ffmpeg-headless` |
| FFmpeg with `zscale`, `tonemap`, `setparams`, `format` and `sidedata` | optional: [HDR to SDR when converting video](using-beam.md#hdr-when-casting) | Check `ffmpeg -filters` | Check `ffmpeg -filters` | Check `ffmpeg -filters` |
| `yt-dlp` | optional: casting web links and listing YouTube search results | `yt-dlp` | `yt-dlp` | `yt-dlp` (optional) |
| `pdfinfo`, `pdftoppm` | optional: [presenting](using-beam.md#present-photos-a-pdf-or-slides) a PDF or slides | `poppler` | `poppler` | `poppler-utils` (optional) |
| `soffice` | optional: presenting slides (`.pptx`, `.odp`) | `libreoffice-fresh` | `libreoffice` (a cask) | `libreoffice` (optional) |
| `ip` | optional: Linux neighbour lookup fallback for Wake-on-LAN, and the doctor's check of the route to the TV | `iproute2` | built in | `iproute2` (optional) |
| `avahi-resolve` | optional: finding an LG TV as `LGwebOSTV.local` | `avahi` | Bonjour, built in | — |
| `cec-client` | optional: [a TV over HDMI-CEC](#a-tv-over-hdmi-cec) (Linux) | `libcec` | — | — |
| BlueZ | optional: [this computer's sound over Bluetooth](using-beam.md#this-computers-sound-over-bluetooth) (Linux), with `pactl` | `bluez` | — | — |
| `adb` | optional: an Android TV's [network debugging](using-beam.md#android-tv-network-debugging-adb) (installed apps, what's playing) | `android-tools` | `android-platform-tools` | — |
| `pw-record` or `arecord` | optional: [talking to an Android TV](using-beam.md#talking-to-an-android-tv) that listens (Linux. A Mac needs the Rimokon app instead) | `pipewire-audio` or `alsa-utils` | — | `alsa-utils` (optional) |
| `sunshine`, `hyprctl` | optional: the TV as a wireless screen (Linux), with `pactl` for its sound | `sunshine`, `hyprland` | — | — |
| `pactl` | optional: [pausing the TV during a call](using-beam.md#pause-the-tv-during-a-call), and moving this computer's sound to a Bluetooth device or the wireless screen (Linux). It's in `pulseaudio-utils` on Debian, Ubuntu and Fedora | `libpulse` | — | — |
| `ufw` | optional: `rimokon firewall` | `ufw` | — | — |
| `mpv` | optional: `rimokon peek`, watching the TV's screen | `mpv` | `mpv` | — |
| `notify-send`, `wl-copy` | optional: the screenshot button of the Linux remote says where the picture is, and copies it | `libnotify`, `wl-clipboard` | — | — |
| `ssh` | optional: `rimokon devmode fetch` reads LG Developer Mode's token, `rimokon devmode install moonlight` installs Moonlight | `openssh` | built in | — |
| `qrencode` | optional: the QR code `rimokon web` shows | `qrencode` | `qrencode` | — |
| `sonos` (soco-cli) | optional: `rimokon sonos` commands beyond volume, relative volume, mute, playback, state, play, pause, stop and track (with [volume limits](configuration.md#volume-limits) for a Sonos, only those that read) | `soco-cli` | — | — |

The AUR package lists the optional ones as optional dependencies; with Homebrew or Nix, install the ones you want alongside. FFmpeg remains a default dependency in Homebrew, AUR and Nix. Some distributions, including Arch, may bring Python through FFmpeg’s other dependencies.

On Arch / Omarchy:

```sh
sudo pacman -S --needed ffmpeg avahi go
```

On macOS, [Homebrew](https://brew.sh) installs the required and casting packages for you (see [Install](../README.md#install)). Installing from source instead, `install.sh` needs a newer Bash than the 3.2 macOS ships:

```sh
brew install bash ffmpeg go
```

On a Mac, allow incoming connections for `rimokon` when macOS asks so the TV can fetch the file.

## Verify a download

Starting with **v0.14.0**, you can check which GitHub workflow produced a download before installing it. Each binary, package and Mac ZIP has a GitHub attestation. The checksum file has its own attestation too. For earlier releases, use the checksums published with that release.

Download the file and `SHA256SUMS` from the same [release](https://github.com/eyadsibai/rimokon/releases). In that folder, use a recent, signed-in GitHub CLI (`gh`). Set `tag` to the exact release and `file` to the original filename. For example, on Ubuntu or Debian:

```sh
tag=v0.14.0
file=rimokon-linux-amd64.deb
repo=eyadsibai/rimokon
verify() {
  gh attestation verify "$1" --repo "$repo" \
    --cert-identity "https://github.com/$repo/.github/workflows/release.yml@refs/tags/$tag" \
    --cert-oidc-issuer https://token.actions.githubusercontent.com \
    --source-ref "refs/tags/$tag" --predicate-type https://slsa.dev/provenance/v1 \
    --deny-self-hosted-runners
}
verify SHA256SUMS && verify "$file" &&
  entry=$(awk -v file="$file" '$2 == file {print; n++} END {if (n != 1) exit 1}' SHA256SUMS) &&
  if command -v shasum >/dev/null; then printf '%s\n' "$entry" | shasum -a 256 -c -
  else printf '%s\n' "$entry" | sha256sum -c -; fi
```

Install only if both attestations verify and the last line says `OK`. If you have the full commit SHA from an independent trusted source, add `--source-digest "$sha" --signer-digest "$sha"` to the `gh` command with `sha` set to that commit.

## Ubuntu, Debian, Fedora

Since v0.13.0, Rimokon has a `.deb` and an `.rpm`. Download the one for your computer and the file `SHA256SUMS` from the [release page](https://github.com/eyadsibai/rimokon/releases/latest): `rimokon-linux-amd64` is for 64-bit Intel and AMD, `rimokon-linux-arm64` for 64-bit ARM. Then, in the download folder (for ARM, write `arm64` instead of `amd64`, both times):

**Ubuntu or Debian:**

```sh
grep ' rimokon-linux-amd64\.deb$' SHA256SUMS | sha256sum --check && sudo apt install ./rimokon-linux-amd64.deb
rimokon setup
```

**Fedora:**

```sh
grep ' rimokon-linux-amd64\.rpm$' SHA256SUMS | sha256sum --check && sudo dnf install ./rimokon-linux-amd64.rpm
rimokon setup
```

The `.rpm` isn't signed. If Fedora refuses it for that ([its signature policy](https://fedoraproject.org/wiki/Changes/Enforcing_signature_checking_by_default)), check the sum again and install it with `grep ' rimokon-linux-amd64\.rpm$' SHA256SUMS | sha256sum --check && sudo rpm -U --nosignature ./rimokon-linux-amd64.rpm`. Install the media tools separately then.

**Did you install from source before?** Take that out first:

1. If a sleep timer is set, let it end, or cancel it with `rimokon tv off --cancel` and set it again afterwards. It runs the old program, so without it the TV wouldn't turn off.
2. Run `./install.sh --uninstall` in your old checkout. It removes the links and menu entries, and keeps your settings, keys and state.
3. If you copied our services into `~/.config/systemd/user/` yourself, turn off the ones you used: `systemctl --user disable --now rimokon-mpris.service` for the media keys, `systemctl --user disable --now rimokon-devmode-renew.timer` for LG's Developer Mode.
4. Save any changes you made to those copies, then remove them, or they'd be used instead of the package's: `rm -f ~/.config/systemd/user/rimokon-mpris.service ~/.config/systemd/user/rimokon-devmode-renew.{service,timer} && systemctl --user daemon-reload`.
5. Install the package. `command -v rimokon` should answer with `/usr/bin/rimokon`. If it says `~/.local/bin/rimokon`, an old link is still there.
6. Turn on the services you used again: `systemctl --user enable --now rimokon-mpris.service`, and for LG's Developer Mode `systemctl --user enable --now rimokon-devmode-renew.timer`.

Was it v0.13.0 or older? Its commands and services may have the old names: [Coming from 0.13 or older](#coming-from-013-or-older).

**What's in them:** the program, tab completion, the agent skill and two user services, which are off until you turn them on: the media keys (`systemctl --user enable --now rimokon-mpris.service`) and the renewal of LG's Developer Mode (`systemctl --user enable --now rimokon-devmode-renew.timer`).

**The remote and caster windows** (`rimokon remote --window` and `rimokon cast --window`) and the palette (`rimokon palette`) are in the packages since v0.14.0. What they run on comes along as recommended packages: [Quickshell](https://quickshell.org) on Fedora, and Qt 6's own `qml` command with the modules that the windows use on Ubuntu and Debian, which have no package for Quickshell. The windows are the same on both. Your desktop then also shows Rimokon among its apps.

If you installed without the recommended packages, or from source, this brings what the windows need:

| System | Command |
|---|---|
| Ubuntu 24.04 or newer, Debian 12 or newer | `sudo apt install qml-qt6 qml6-module-qtquick qml6-module-qtquick-window qml6-module-qtquick-controls qml6-module-qtquick-layouts qml6-module-qtquick-templates qml6-module-qtqml-workerscript qml6-module-qtwebsockets qt6-wayland` |
| Ubuntu 22.04 | The same, and `qt6-qpa-plugins` |
| Fedora | `sudo dnf install quickshell` |
| Arch | `sudo pacman -S quickshell` |

Beside a GNOME or KDE desktop on Ubuntu or Debian, Qt adds between 2 and 52 packages, 23 MB to download at most. If both Quickshell and Qt are there, the windows run on Quickshell. Without either you still have the remote in the terminal (`rimokon remote`), casting (`rimokon cast`) and `rimokon web`, a remote in the browser of your computer or phone.

**If a window doesn't open,** run `rimokon remote --window` in a terminal. It names the part that's missing and the command that brings it. `rimokon logs` has the rest.

**FFmpeg and yt-dlp** come along as recommended packages too. FFmpeg is needed for casting, and yt-dlp for web links and for listing YouTube search results. On a Fedora that hasn't been updated for a while, FFmpeg can stay out without a word: run `sudo dnf upgrade` before you install Rimokon, or `sudo dnf install ffmpeg-free` afterwards. To install without any recommended package: `sudo apt install --no-install-recommends ./rimokon-linux-amd64.deb`, or `sudo dnf install --setopt=install_weak_deps=False ./rimokon-linux-amd64.rpm`. Ubuntu's and Debian's yt-dlp is often too old. If web links fail, put a [current one](https://github.com/yt-dlp/yt-dlp/releases/latest) (`yt-dlp_linux`, or `yt-dlp_linux_aarch64`) at `~/.local/bin/yt-dlp`, make it executable, and update it with `yt-dlp -U`.

**To update,** install the file of the new release the same way. CI tries both packages in fresh Ubuntu 24.04, Debian stable and Fedora containers, on both kinds of computer.

There are three other ways:

- **[Nix](../README.md#with-nix)**: `nix profile install github:eyadsibai/rimokon` brings Rimokon and FFmpeg. Install Nix first with [its installer](https://nixos.org/download/), and turn on flakes ([Determinate's installer](https://determinate.systems/nix-installer/) does that for you).
- **[Homebrew on Linux](https://docs.brew.sh/Homebrew-on-Linux)**: `brew install eyadsibai/tap/rimokon` brings Rimokon and FFmpeg too, as on a Mac.
- **From source, with `install.sh`**: use your distribution’s packages, as below.

CI also runs the two source-install blocks below, as they are, in fresh `ubuntu:24.04`, `debian:stable` and `fedora:latest` containers on every change (`scripts/distro-check`).

**Ubuntu 24.04 or newer, Debian 13 or newer** (Debian 12: see below the block):

<!-- distro-check: apt -->
```sh
sudo apt update
sudo apt install git curl ca-certificates ffmpeg golang-go
git clone https://github.com/eyadsibai/rimokon.git ~/dev/rimokon
~/dev/rimokon/install.sh
export PATH="$HOME/.local/bin:$PATH"
rimokon setup
```

Ubuntu 24.04's `golang-go` is Go 1.22; the first build fetches the Go 1.24 toolchain Rimokon needs by itself (Go's own `GOTOOLCHAIN`), which takes a minute once. Debian 12's `golang-go` is Go 1.19, too old to do that: leave `golang-go` out of the `apt install` line and install Go from [go.dev/dl](https://go.dev/dl/) instead: download the current `linux-amd64` archive (`linux-arm64` on a 64-bit Raspberry Pi OS, `linux-armv6l` on a 32-bit one), then, as go.dev says, `sudo rm -rf /usr/local/go && sudo tar -C /usr/local -xzf go*.linux-*.tar.gz`, and put `export PATH="/usr/local/go/bin:$PATH"` in your shell's profile, or from `bookworm-backports` (`sudo apt install -t bookworm-backports golang-go`, once backports is in your apt sources).

**Fedora:**

<!-- distro-check: dnf -->
```sh
sudo dnf install git ffmpeg-free golang
git clone https://github.com/eyadsibai/rimokon.git ~/dev/rimokon
~/dev/rimokon/install.sh
export PATH="$HOME/.local/bin:$PATH"
rimokon setup
```

Fedora's own `ffmpeg-free` leaves out some patent-encumbered codecs, HEVC (H.265) among them, so some files won't cast. For the full ffmpeg, turn on [RPM Fusion](https://rpmfusion.org/Configuration) and swap it in:

```sh
sudo dnf install https://mirrors.rpmfusion.org/free/fedora/rpmfusion-free-release-$(rpm -E %fedora).noarch.rpm
sudo dnf swap ffmpeg-free ffmpeg --allowerasing
```

Either way:

- **From source, `~/.local/bin` on your `PATH`.** `install.sh` links the command there. Fedora's, Ubuntu's and Debian's default shell setup add it once the folder exists, so open a new terminal after the first install.
- **Optional web extraction and listed YouTube search.** Install a current [yt-dlp](https://github.com/yt-dlp/yt-dlp#installation) if you want these features. Arch and Homebrew offer `yt-dlp` separately. For a YouTube link processed by yt-dlp, it also needs a JavaScript runtime: [Deno](https://docs.deno.com/runtime/getting_started/installation/) (`curl -fsSL https://deno.land/install.sh | sh`). Without it, a YouTube link may cast in a lower quality or not at all; other sites and your own files don't need it.
- **Without Omarchy, `install.sh`** links the command and its tab completion for bash, zsh and fish. It also copies the Omarchy bar plugin into `~/.config/omarchy/plugins`, which nothing reads unless you run Omarchy, and leaves out the Omarchy menu and the bar restart when Omarchy isn't there. Nothing it installs needs Hyprland; only `rimokon screen` does, with Sunshine.
- **Optional extras** from the [table above](#what-each-program-is-for): on Ubuntu and Debian, `sudo apt install avahi-utils adb cec-utils mpv qrencode`; on Fedora, `sudo dnf install avahi-tools android-tools libcec mpv qrencode`.

## A TV over HDMI-CEC

HDMI-CEC is the channel in the HDMI cable that a TV's own remote uses to control a soundbar or a games console. Rimokon can use it to control the TV this computer is plugged into, with no network: on Linux only, through libcec's `cec-client`.

1. **A CEC adapter.** Most PC graphics cards don't wire CEC to their HDMI port. What works:
   - [Pulse-Eight's USB-CEC adapter](https://www.pulse-eight.com/p/104/usb-hdmi-cec-adapter), between the computer and the TV (it shows up as `/dev/ttyACM0`).
   - A Raspberry Pi, and other boards whose HDMI port has CEC (`/dev/cec0`).
   - A USB-C or DisplayPort to HDMI adapter that passes CEC through, which Linux shows as `/dev/cec0` too.
2. **libcec**, for `cec-client`: `sudo pacman -S libcec` on Arch, `sudo apt install cec-utils` on Debian and Ubuntu, `pkgs.libcec` on NixOS.
3. **Permission to use the adapter.** `ls -l /dev/cec* /dev/ttyACM*` shows the group that owns it (`video` for `/dev/cec*` on most distributions; `uucp` on Arch or `dialout` on Debian and Ubuntu for the USB adapter). Add yourself to that group, then log out and in again: `sudo usermod -aG <group> $USER` (`rimokon doctor` prints the command with the right group).
4. **CEC on, in the TV's settings.** Each brand names it its own way: Anynet+ (Samsung), SimpLink (LG), Bravia Sync (Sony), EasyLink (Philips), CEC (Hisense, TCL).

Then `rimokon setup` offers it, as "HDMI-CEC", next to the TVs on your network, and saves it as a `[tv.<name>]` table with `kind = "cec"` and `host = "auto"` ([Configuration](configuration.md#configuration)). `rimokon adapters` lists the adapters, and `rimokon doctor` checks the adapter's permissions.

What works depends on the TV: power, volume and switching the TV to this computer (`rimokon input`) work on most, the arrows, OK and Back on many. `rimokon vol 20` sets a level only through a linked Sonos, or an audio system (a soundbar or receiver on the HDMI chain) that reports one, with libcec 7.1.1 or newer; `rimokon vol up` and `rimokon vol down` work either way. One program at a time can use the adapter, so Kodi, say, has to let it go.

This is new and hasn't been tried on real hardware yet. [Tell us how it went](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) with your TV and adapter.

## install.sh

To update: `git pull && ./install.sh`. This rebuilds the Go executable, refreshes the plugin and updates the checkout links. The caster's background service restarts on its own after an update once it is no longer playing.

- First it builds the program into the checkout's `.local/bin`, as `rimokon`. Without Go 1.24 or newer, or if the build fails, the installer stops before installing anything. A checkout managed by home-manager can use `./install.sh --build-only` after pulling, before using the new binary.
- It **never overwrites** a file that isn't already its own: it skips it and tells you. `./install.sh --force` replaces such files, keeping the old one as `<file>.bak`.
- Running it again removes files that were deleted from the repo. Use `rimokon` in your own scripts and links.
- `./install.sh --dev` links the plugin's files instead of copying them, so your edits show up on the bar as you save (for working on the plugin).
- `./install.sh --build-only` only builds the Go program into the checkout's `.local/bin`, and touches nothing in your home folder: for a setup (such as home-manager) that links the checkout's files itself, to run after a `git pull`.
- `./install.sh --uninstall` disarms saved schedules and stops the timer owned by this installation. It removes the files and menu entries it installed and keeps your settings in `~/.config/rimokon`.

## Removing Rimokon

Before removing a **Linux package**, run `rimokon schedule list` as the user who enabled the schedules. Run `rimokon schedule disable ID` or `rimokon schedule remove ID` for each one. Disabling the last active schedule stops the timer.

If the **checkout uninstaller** warns that it could not disarm the timer, check that the timer belongs to this installation. If another settings profile owns it, stop it from that profile. For your own timer, stop it before disabling it so systemd still has its unit file when it stops.

```sh
systemctl --user stop rimokon-schedule.timer && systemctl --user disable rimokon-schedule.timer
```

Review the saved schedules before reinstalling.

| Installed with | Remove it with |
|---|---|
| Homebrew | `brew uninstall --formula rimokon`, and the menu-bar app with `brew uninstall --cask rimokon` |
| The AUR | `yay -R rimokon-bin` (or `rimokon`) |
| The `.deb` | `sudo apt remove rimokon` |
| The `.rpm` | `sudo dnf remove rimokon` |
| Nix | `nix profile remove rimokon` |
| `install.sh` | `./install.sh --uninstall` in your checkout |

Your settings and pairings stay, so a later install finds them again.

## Tab completion

Every command completes its subcommands, remote keys, and your TV, speaker and scene names on Tab (`rimokon -t <Tab>`, `rimokon tv key <Tab>`), in bash, zsh and fish. `rimokon tv <Tab>` offers the commands of the TV it would talk to. `rimokon help <Tab>` offers every command topic, plus `all` and `config`.

- **fish** finds the files by itself (Homebrew, the AUR package, or `install.sh`).
- **bash** needs the `bash-completion` package, which most Linux distributions have on. On a Mac, `brew install bash-completion@2` and add the line Homebrew prints to `~/.bash_profile`. Without it, load the file from `~/.bashrc`: `source ~/.local/share/bash-completion/completions/rimokon` (or `$(brew --prefix)/etc/bash_completion.d/rimokon` for a Homebrew install).
- **zsh** loads completions through `compinit`. Homebrew's and the AUR package's files are found once it runs. After `install.sh`, add their folder first; in `~/.zshrc`:

  ```sh
  fpath=(~/.local/share/zsh/site-functions $fpath)
  autoload -Uz compinit && compinit
  ```

  (If your `~/.zshrc` already runs `compinit`, as Oh My Zsh does, put the `fpath` line before it.)

## Coming from 0.13 or older

Rimokon was called Beam until v0.13.0, and v0.13.0 still knew the old names. From v0.14.0 on there's one command, `rimokon`, and only the new names work. Your pairing keys come with you. For a [Samsung on a cable](using-beam.md#when-a-tv-changes-address), run `rimokon setup` once with the TV on and confirm that you recognise it.

1. **Before you update, stop what still runs.** Close the remote and Cast windows, and stop `rimokon web`. Let any sleep timer finish or cancel it on the same TV with `rimokon tv off --cancel`. Finish casting and run `rimokon cast quit`. (Before v0.13.0 these two are `beam tv off --cancel` and `cast quit`.) A timer that's still waiting during the update won't turn the TV off any more: set it again afterwards. If your Linux service for media keys still has the old name, stop it now with `systemctl --user disable --now beam-mpris.service`.
   - If you still have `config` and no `config.toml`, convert it while the old command still works. On v0.13 run `rimokon settings migrate`. On v0.11 or v0.12 use `settings migrate` with the old command. With managed dotfiles, add `--print` and save the result in your dotfiles. Check `config.toml` before you put the original away.
   - On Omarchy, if you still have the v0.12 widget and are on v0.13.0, run `rimokon --widget-migrate` now. It keeps the widget in its place with the same settings.
2. **Install the new version in place of the old one,** the way you installed it:
   - **The AUR:** `yay -S rimokon-bin` (or `rimokon`, to build it from source). Type `y` when it asks to remove `beam-tv-bin` or `beam-tv`: just pressing Enter means no. Those two packages get no more updates, so updating your system doesn't bring you here. If you have `rimokon-bin` or `rimokon` already, update as you always do.
   - **Homebrew, on a Mac with an Intel processor:** the menu-bar app needs an M1 or newer now, and v0.13.0's doesn't work with the new command. If you have it, take it out before the steps below: `brew uninstall --cask beam` (or `rimokon`, if it's called that).
   - **Homebrew:** this also turns `beam-tv`, and the menu-bar app `beam`, into `rimokon`.

     <!-- brew -->
     ```sh
     brew trust eyadsibai/tap
     brew update
     brew migrate --cask eyadsibai/tap/beam
     brew upgrade
     ```

     The first line lets Homebrew use the package files from Rimokon's tap. You need it only once. Without it, newer versions of Homebrew skip Rimokon and don't tell you. The third line is for the menu-bar app, and does nothing if you don't have it as `beam`.

   - **The `.deb` or `.rpm`:** [install the new one](#ubuntu-debian-fedora) over it.
   - **Nix:** `nix profile remove beam-tv`, then `nix profile install github:eyadsibai/rimokon`. If you have `rimokon` there already: `nix profile upgrade rimokon`. In your own flake, change the input's address to that one, and the package `beam-tv` to `rimokon`.
   - **`install.sh`:** in your checkout, run `./install.sh --uninstall` before anything else, so that no old link stays. Then `git remote set-url origin https://github.com/eyadsibai/rimokon.git`, `git pull` and `./install.sh`.
3. **Move your settings.** If Home Manager or Stow manages your settings, give the folder its new name there first. If you keep the `keys` folder separately, move it too. If both folders already have `keys`, keep both copies until you've checked which keys you need.

   Run `rimokon settings move`. The folders with your settings and pairing keys, the state and the cache get their new name: `~/.config/beam`, `~/.local/state/beam` and `~/.cache/beam` become `rimokon` in the same places. When a whole folder moves, the old name becomes a link. Rimokon keeps both copies if it finds the same file in both places. Follow the instructions for anything left and run the move again. You can also repeat it after an interruption.

   While your settings are only in the old folders, most commands stop and tell you what to do. Help, `rimokon version` and `rimokon doctor` work before the move. Afterwards, `rimokon tvs` should list your saved TVs.
4. **Run `rimokon doctor`.** It checks the setup, Omarchy's TV menu and your user services. Check your own scripts, shortcuts and timers too.

**In what you wrote yourself,** such as scripts, key bindings, shortcuts and the `[environment]` table of `config.toml`, change the names. While a variable is set by its old name, commands stop and say the new one.

| Before | Now |
|---|---|
| `beam ...` | `rimokon ...` |
| `cast ...` | `rimokon cast ...` |
| `tv-screen ...` | `rimokon screen ...` |
| `dlna cast HOST FILE` | `rimokon cast --to NAME FILE`, with the TV's name from `rimokon tvs` |
| `dlna seek HOST ...`, `dlna volume HOST N` | `rimokon cast seek ...`, `rimokon -t NAME vol N` |
| `BEAM_TV` and every other `BEAM_...` variable | `RIMOKON_TV`, `RIMOKON_...` |
| `BEAM_SONOS`, `RIMOKON_SONOS`, `--sonos NAME` | `RIMOKON_SPEAKER`, `--speaker NAME` or `-s NAME` |
| `sonos` in what `rimokon status --json` and `rimokon tvs --json` say | `speaker` |
| `LGTV_HOST` and every other `LGTV_...` variable | `RIMOKON_LG_HOST`, `RIMOKON_LG_...` |
| `SAMSUNGTV_HOST`, `ROKUTV_HOST`, `CECTV_ADAPTER` | `RIMOKON_SAMSUNG_HOST`, `RIMOKON_ROKU_HOST`, `RIMOKON_CEC_ADAPTER` |
| `TV_SCREEN_MODE` and every other `TV_SCREEN_...` variable | `RIMOKON_SCREEN_MODE`, `RIMOKON_SCREEN_...` |
| `ANDROIDTV_HOST`, `CAST_HOST`, `CAST_HWENC`, `CAST_DEBUG`, `CAST_PROXY_DNS`, `DLNA_PORT` | the same with `RIMOKON_` in front, as in `RIMOKON_CAST_HOST` |
| `beam://remote` and the Mac app's other links | `rimokon://remote` |
| `playerctl -p beam_tv` | `playerctl -p rimokon` |

**If you use them:**

- **The media keys on Linux:** if you have your own copy at `~/.config/systemd/user/beam-mpris.service`, save any changes you made and move the old file out of that folder. Run `systemctl --user daemon-reload`. On Omarchy the widget runs `rimokon mpris` for you unless you turn that off. If you use [the separate service](using-beam.md#media-keys) instead, run `systemctl --user enable --now rimokon-mpris.service`.
- **The weekly renewal of LG's Developer Mode:** its files have new names, so the old one no longer runs and the TV would lose Developer Mode. Take it out with `rm -f ~/.config/systemd/user/{,timers.target.wants/}lgtv-devmode-renew.{service,timer} && systemctl --user daemon-reload`, or on a Mac with `launchctl unload ~/Library/LaunchAgents/tv.beam.devmode-renew.plist; rm ~/Library/LaunchAgents/tv.beam.devmode-renew.plist`. Then [turn on the new one](wireless-screen.md#keeping-lg-developer-mode-alive).
- **On Omarchy:** update the bar widget and the TV menu too. Until then, the old ones run `beam`, which is gone. If the widget is still `eyad.beam`, remove it first with `omarchy plugin remove eyad.beam`. Run [`rimokon omarchy install`](omarchy-and-mac.md#rimokon-omarchy). Check `rimokon doctor` again. If it still names the menu, run `rimokon menu install`.
- **The phone remote:** start `rimokon web` again. Your own link still works. Guest links end when the server stops. [Make fresh ones](using-beam.md#a-link-for-a-guest).
- **The Mac app at login:** remove Beam in System Settings > General > Login Items, and add Rimokon. The Mac keeps the old entry, which no longer opens anything.
- **The Claude Code plugin:** run `/plugin uninstall beam@beam-tv`, then [add it again](using-beam.md#from-an-ai-agent).
- **Another AI agent:** a skill that you copied with v0.12 or older teaches it commands that are gone. Remove the folder `beam` from the agent's skills folder, then run `rimokon agents install`.
- **An AI app that you connected through MCP:** if its settings start `beam`, [put `rimokon` there](using-beam.md#any-mcp-app-rimokon-mcp).
- **The browser extension:** an extension that you loaded from a checkout of v0.12 or older has to be [loaded again](../extension/README.md#install-firefox-chrome-edge-brave) from the new one. It stays paired.

A few old names stay so your TVs recognise this computer and your Mac keeps its settings. This computer is still called "Beam" in a Samsung TV's list of allowed devices, and on an Android TV's screen while you pair it. The Mac app keeps its identifier, `tv.beam.Beam`.

**To go back to v0.13.0,** first delete the file `~/.local/state/rimokon/learned`, if there is one. v0.13.0 can't read the new names in it, and stops with an error. Rimokon saves your devices there only while it can't change `config.toml`: if one is missing afterwards, run `rimokon setup` again. If v0.13.0 then names a line of `config.toml`, take that line out: it's a setting that came with v0.14.0.

**From v0.10 or older,** your settings are in a file called `config`, which isn't read any more. [What to do](configuration.md#coming-from-v010-or-older).
