# Contributing to Rimokon

Issues and pull requests are welcome, especially [reports of which TV models work](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml), [letter-grid layouts for more apps](https://github.com/eyadsibai/rimokon/issues/new?template=grid_layout.yml), and more TV brands.

A change people will notice also updates the README or [the guides](docs/), [the agent skill](skills/rimokon/SKILL.md) and, if it shows there, [the website](site/index.html), in the same PR. They describe what Rimokon does; how it does it belongs here.

A command's entry in the help has a line above it that isn't printed, with the few words tab completion shows: `= shot: a screenshot of the TV`. After changing one, write the shells' files again, in `core`: `RIMOKON_GOLDEN=write go test ./internal/cli -run TestCompletionsHaveTheCommands`.

Rimokon was called Beam until v0.13.0. New text says Rimokon. `TestDocumentsSayRimokon` in `core/internal/ci` fails when a document says Beam, unless the words are on its list with a reason.

A change to how the website, the logo or the README looks follows [the design system](docs/design.md): the colours, the type and the rules for using them.

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md). Found a security problem? Report it privately, as [SECURITY.md](SECURITY.md) explains, never in a public issue.

For changes to the panel, Remote or Cast, start with the [approved v0.12 design](docs/design/remote-controls.md). Link the relevant [action](docs/design/remote-controls.md#what-goes-where) in your PR and show which device received the command. For layout changes, include English and Arabic views. Keep the [interactive example](site/remote-study.html) and the brief in sync when a design decision changes.

## Contributor jobs

Good places to start. Please comment on the issue before you start, so two people don't do the same work.

| Area | Difficulty | What to do |
| --- | --- | --- |
| Your own TV | Easy | [Report what works on your model](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) |
| A TV that Rimokon can't control yet | Easy, help wanted | [#761: ask your Vizio, Panasonic, older LG, Philips or Sony TV about itself](https://github.com/eyadsibai/rimokon/issues/761), with [one command that only reads](#a-tv-that-rimokon-cant-control-yet) |
| On-screen keyboards | Easy | [Send the letter grid of an app](https://github.com/eyadsibai/rimokon/issues/new?template=grid_layout.yml). You need an LG TV with that app |
| Android TV | Easy, help wanted | [#82: check on a real TV what the emulator showed](https://github.com/eyadsibai/rimokon/issues/82), in [about ten minutes](docs/testing-on-a-real-tv.md#android-tv-and-google-tv). You need an Android TV or Google TV |
| Android TV emulator | Small, good first issue | [#83: try it on a Mac](https://github.com/eyadsibai/rimokon/issues/83). You need one with an M1 or newer; [how it works](#the-android-tv-emulator) |

More may be open under [good first issue](https://github.com/eyadsibai/rimokon/issues?q=is%3Aissue%20is%3Aopen%20label%3A%22good%20first%20issue%22) and [help wanted](https://github.com/eyadsibai/rimokon/issues?q=is%3Aissue%20is%3Aopen%20label%3A%22help%20wanted%22). Leave the ones labelled `status: in progress`: someone is already on them.

### A TV that Rimokon can't control yet

Do you have a Vizio, a Panasonic, an LG of 2012 or 2013, or a Philips or Sony without Android TV? An answer from it can decide which driver comes next. [More TV brands](docs/design/more-tv-brands.md) says what is known about each.

1. Turn the TV on and find its address. The TV's network settings show it, and often `rimokon discover` does too. If Rimokon calls it `androidtv`, `firetv`, `roku` or `samsung`, Rimokon can control it already, and [a report of what works](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) helps more.
2. Run the command for your brand, with the address in place of `ADDRESS`. It asks the TV about itself and changes nothing. It prints only the model and the versions. The TV's whole answer can also hold its name, its IDs and its serial number, so please don't post that.
3. Read what it printed, and **take out every address, serial number, ID and name.** An error from `curl` can name the address too.
4. Post the rest [in a report](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) or [in #761](https://github.com/eyadsibai/rimokon/issues/761), with the model and the year. An error, or no answer at all, is worth posting too. Say whether you would try a driver later.

**Vizio**, 2016 or newer. If there's no answer, try `9000` in place of `7345`. `-k` is there because the TV's certificate carries another name.

```sh
curl -k -fsS -m 5 https://ADDRESS:7345/state/device/deviceinfo | tr -d '\n' | grep -oE '"(MODEL_NAME|API_VERSION|RESULT)" *: *"[^"]*"'
```

**LG** of 2012 or 2013, without webOS. `rimokon discover` should call it `dlna`. If it says `lg`, please tell us that too.

```sh
curl -fsS -m 5 -A UDAP/2.0 'http://ADDRESS:8080/udap/api/data?target=rootservice.xml' | grep -oE '<(modelName|tvEvent)>[^<]*'
```

**Panasonic** with Panasonic's own system. The second command shows `X_GetEncryptSessionId` if the TV wants a PIN.

```sh
curl -fsS -m 5 http://ADDRESS:55000/nrc/ddd.xml | grep -oE '<([a-z]+:)?(modelNumber|X_VERSION|X_NRCCAP)>[^<]*'
curl -fsS -m 5 http://ADDRESS:55000/nrc/sdd_0.xml | grep -oE 'X_SendKey|X_GetEncryptSessionId' | sort -u
```

**Philips** without Android TV. If there's no answer, try `https://ADDRESS:1926/system` with `-k`, and for a set of 2011 `http://ADDRESS:1925/1/system`. Wait a few seconds between two tries.

```sh
curl -fsS -m 5 http://ADDRESS:1925/system | tr -d '\n' | grep -oE '"(model|api_version|pairing_type|os_type)" *: *("[^"]*"|\{[^}]*\})'
```

**Sony** without Android TV:

```sh
curl -fsS -m 5 -d '{"method":"getInterfaceInformation","id":1,"params":[],"version":"1.0"}' http://ADDRESS/sony/system | tr -d '\n' | grep -oE '"(modelName|interfaceVersion|error)" *: *("[^"]*"|\[[^]]*\])'
```

## How Rimokon is put together

The single Go executable `rimokon` handles every TV, speaker, caster and screen command. `rimokon --help` and `rimokon <command> --help` list them:

| Part | What it does |
|---|---|
| `rimokon` | One command for all of it: `rimokon setup`, `status`, `tv`, `cast`, `vol`, `screen`, `firewall`, and scenes you write (`rimokon movie`). `rimokon mpris` puts the TV in your desktop's media keys and player widget |
| `rimokon cast` | A background caster, over DLNA and Google Cast: a queue that survives restarts, resume where you stopped, subtitles from `.srt` files or the video itself, web links through `yt-dlp`, and hardware 4K 10-bit HEVC transcoding (VA-API or NVENC, VideoToolbox on a Mac, with a CPU fallback) |
| `rimokon screen` | The TV as a wireless screen, with Sunshine and Moonlight: **extend** (a 4K@60 extra Hyprland monitor with its own workspaces) or **mirror** (the TV shows your screen). Opens Moonlight on the TV straight into the stream, switches layouts live, routes the audio, and puts the TV back on what it was showing when you stop. [Setup](docs/wireless-screen.md) |
| `apps/linux` | The [remote app for Linux](docs/omarchy-and-mac.md#the-remote-and-the-caster-on-linux): the floating remote and the caster, QML that [Quickshell](https://quickshell.org) runs, or Qt 6 alone with the types in its `plain/` folder and the bridge in `core/internal/qthost`. `rimokon remote --window` and `rimokon cast --window` open it. Its own `Rimokon/` style and widgets follow the Omarchy theme inside Omarchy. In English and Arabic; `core/internal/contract/linuxapp` loads it offscreen |
| `eyad.rimokon` | The [Omarchy bar widget](docs/omarchy-and-mac.md#on-the-omarchy-bar): its panel opens the remote app. Plus a **TV** submenu in the Omarchy menu, window rules and keys (`rimokon omarchy`). In English and Arabic. [Its own repository](https://github.com/eyadsibai/omarchy-rimokon-plugin), from which people install it, is filled from here with each release: the widget, and the page in `packaging/omarchy-plugin` |
| `Rimokon.app` | The [macOS menu-bar app](docs/omarchy-and-mac.md#on-a-mac-the-menu-bar-app): power, volume, scenes and the TV picker in the menu bar, and the same remote and caster windows |
| `raycast` | The [Raycast extension](raycast/README.md) for a Mac: power, volume, video files, scenes, and the app's Remote window. It isn't in the Raycast Store yet. [Working on it](#the-raycast-extension) |

Each TV kind is a Go driver in `core/internal/drivers` and its public commands are in `rimokon tv`. The shared config package resolves device names, kinds and settings. `dlna` provides UPnP for casting-only TVs; the speaker drivers are `sonos`, `heos` and `musiccast`. The command entry point is `core/cmd/rimokon`.

## Logging

All of Rimokon writes one log, `~/.local/state/rimokon/rimokon.log`, in one line format: time, component, level, pid, message ([what users see](docs/using-beam.md#the-log)). New code logs through the helper for its language, never its own file:

| Where | How |
|---|---|
| Go | `rimokonlog.LogSafe("rimokon", "INFO", "safe words", err.Error())` (`core/internal/shared/rimokonlog`) |
| QML, the Mac app | `svc.log(level, message)` and `logFailure` (through `rimokon log plugin LEVEL --stdin`, which redacts it all); `RimokonLog.write("mac", "WARN", safe: ..., message)` in `RimokonLog.swift` |

Levels: `ERROR` something failed, `WARN` something odd that Rimokon got past, `INFO` what happened (a command, a connection, a cast starting), `DEBUG` detail for a bug hunt, written only with `RIMOKON_DEBUG=1` or `RIMOKON_LOG_DEBUG=1` in the environment, or `debug = true` under `[log]` in the config. Something that runs every few seconds logs at `DEBUG`.

Never log a link, a search, typed text, a file name or path, a library title, anything from stdin, a key, a token or a MAC address. Every helper takes two parts:

- **safe**: words your code chose, kept as they are. Only Rimokon's own words go here: a command's verb, a state, a count, an IP address, a TV's name, a path from a fixed set. Never an argument, a file name, an error's message or anything a person typed.
- **message**: anything else (an error's text, a tool's stderr), which always goes through the redactor (`rimokonlog.Redact`, `RimokonLog.redact`). It takes out links, quoted text, paths and file names, MACs, keys and any `token=` value (and the TV pairing keys and tokens in `~/.config/rimokon/keys/`, wherever they are; library tokens are the library code's to scrub), but it can't know a title or a search that's neither quoted nor a path: when free text may hold one, log your own words instead (as `ForLog` of a library's error and `LogMessage` of a caster's do).

The Go and Swift redactors have the same rules. Change them together, with a case in `tests/redact_corpus.json`, which both run (the Swift one in CI's macOS job). The [Go logging contracts](core/internal/contract/logs) and the log replay tests in `core/internal/cli` run flows with secrets in their input (links, searches, typed text, file names, library titles, the bundle) and fail if one reaches the log; add a flow there when you add one that takes private input. The Go contracts for [MCP](core/internal/contract/mcp) and the [web remote](core/internal/contract/web) check their logs and command lines for private input.

## The Go core

Rimokon is implemented as one Go `rimokon` program with a driver per TV kind ([the design](docs/go-redesign.md), [#81](https://github.com/eyadsibai/rimokon/issues/81)), for fast starts and standalone packaging. `core/` is one Go module. The standard library is the default; the maintainer approved the pinned and vendored go-toml/v2 dependency for TOML settings in #326. Builds and tests use the committed vendor tree without downloading modules. For Home Assistant (#49) the MQTT 3.1.1 client is Eclipse Paho Go v1.5.1 under the Eclipse Distribution License 1.0 (BSD-3-Clause). Its LICENSE, NOTICE.md and edl-v10 and the licences of its dependencies ship in `core/vendor`. The broker in the contract tests uses the packet codec from that same client. The TOML vendor tree contains the pinned Go source, grammar and license. To regenerate it, run the following from the checkout root. The removed upstream files are development scripts, repository metadata and project documentation.

```sh
go -C core mod vendor
(
    cd core/vendor/github.com || exit
    rm -- eclipse/paho.mqtt.golang/.gitignore eclipse/paho.mqtt.golang/CODE_OF_CONDUCT.md \
        eclipse/paho.mqtt.golang/CONTRIBUTING.md eclipse/paho.mqtt.golang/README.md \
        eclipse/paho.mqtt.golang/SECURITY.md gorilla/websocket/.gitignore gorilla/websocket/README.md
)
(
    cd core/vendor/github.com/pelletier/go-toml/v2 || exit
    rm -- .dockerignore .gitattributes .gitignore .golangci.toml .goreleaser.yaml \
        AGENTS.md CONTRIBUTING.md Dockerfile README.md SECURITY.md \
        capability_baseline.txt caps.sh ci.sh test-go-versions.sh
)
```

Keep the upstream license, grammar and Go source unchanged.

| Path | What it is |
|---|---|
| `core/cmd/rimokon` | The program's entry point |
| `core/internal/cli` | Rimokon's commands: their options, which device each goes to, and what's printed. `wording.go` has the words that differ between the kinds of TV |
| `core/internal/device` | What every driver offers: `Driver` and `Session`, the optional interfaces (`Waker`, `PowerOff`, `AppResolver`, `Pointer`, ...), the errors every driver returns (`ErrOff`, `ErrUnreachable`, `ErrNoAnswer`, `ErrRefused`, `ErrNotPaired`, `ErrCantDo`), and the registry of drivers by kind |
| `core/internal/drivers/lg` | LG webOS: the `Driver` and `Session`, with grid typing, `pipe`, `remote`, Developer Mode, YouTube and the screen, every LG command (`rimokon tv <command>`) |
| `core/internal/drivers/samsung` | Samsung Tizen: REST for what the TV is and its apps, the remote WebSocket (pairing, keys, the app list), and DLNA for the volume |
| `core/internal/shared/...` | What drivers share: `ws` (a WebSocket client), `connect` (the staggered connect), `wol`, `discover` (mDNS, the MAC from the neighbour table), `pair` (pairing keys), `previous` (what was on before an app), `image` (screenshots), `youtube`, `apps` (the apps Rimokon knows, your favourites among them and which a TV can open, and what to call the app on a TV's screen), `term` (the raw terminal for remotes), `microphone` (records what's said to a TV), `library` (the Jellyfin and Plex servers Rimokon plays from), and `config`, which reads `~/.config/rimokon/config.toml` and the learned file for settings-dependent commands |
| `core/internal/screensetup` | `rimokon screen setup` (each check and what to do next, and what it does after a yes) and `rimokon screen pair` (the PIN and the login go to Sunshine on this computer only, once its certificate is checked, and into no log or command line) |
| `core/internal/doctor` | `rimokon doctor`'s checks, which only look: no check writes a file, asks a TV anything past a connection on its port, or waits without a limit. It reports the runtime tools and optional tools used by each feature |
| `core/internal/sleeptimer` | The sleep timer: a systemd user timer, or a process that waits, and the record that says which TV it's for. Only `rimokon`'s `main` gives it the program to start (`Self`), so a test can't start itself over and over; a package whose tests could be started as `rimokon` has a `TestMain` that exits at once when they are |
| `core/internal/mcp` | `rimokon mcp`, the MCP server for AI apps. `mcp.json` is what it says of its tools, and what it checks their arguments against. It runs `rimokon` for each, with `shared/command` |
| `core/internal/web` | `rimokon web`, the remote for phones, and what the browser extension talks to. `web.html` and `send.html` are its pages, built into the program. `actions.go` is all that the page may have Rimokon do: each action checks its whole request and runs one `rimokon` command |
| `core/internal/shared/dlna` | The DLNA library that the drivers and the caster call (volume, mute, state, seek, the player), which returns errors instead of exiting |
| `core/internal/shared/textfmt`, `jsonv`, `weburl` | The fixed rules Rimokon's output follows, so it keeps the same bytes: `textfmt` for whitespace, lower case, quoting, decoding, digits, stdin lines and how an OS error prints; `jsonv` for JSON read and printed with its keys in order; `weburl` for splitting, joining and quoting links. They follow CPython's rules, held to a frozen transcript (`textfmt/testdata`). |

To add a TV or speaker driver, start from [core/DRIVERS.md](core/DRIVERS.md): the interfaces, the wording table, the contract tests and the rules that keep tests off real devices.

A few rules keep the code easy to find your way in:

- A package is named for what it does. What only one package uses stays in that package, and there's no `util` package. What a second one needs goes into `core/internal/shared`.
- Whatever goes wrong is said on the standard error in one form: `rimokon: [what it's about: ]reason`. What it's about is the name of the TV or speaker, when several are set up. A part that goes on running, such as the pipe or the page's server, says its own name after that. `naming.Front` (`core/internal/shared/naming`) makes this beginning. Leave a device's address out, unless the person typed it or needs it, as in `rimokon setup`: people copy messages into reports and pictures. [A test](core/internal/contract/refusals/which_device_test.go) asks a device of each kind.
- The commands import a driver only to register it. An error that a command has to recognise is one of `core/internal/device`, for every kind of TV.
- A comment says what the code does, and why. Rimokon took over from older programs in Python and bash, which are gone, so "as the old one did" explains nothing. When something odd is there only for compatibility, say for whom: "kept for scripts that read it". `TestCommentsNameNoOldProgram` in `core/internal/ci` fails when a comment in the Go code names one of them, unless the words are on its list with a reason.

`install.sh` builds `.local/bin/rimokon` from `core/cmd/rimokon`. Rebuild a source checkout after pulling. The Go contract and package smoke tests exercise the actual binary.

## Tests

From the repository root, run the native suite on Linux with working unprivileged user and network namespaces. The documented Linux `-race` commands require cgo enabled (`CGO_ENABLED=1`, or its enabled default) and a C compiler such as gcc or clang on `PATH`:

```sh
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 go -C core test -race -count=1 ./...
gofmt -l core/cmd core/internal        # must print nothing
go -C core vet ./...
GOOS=darwin go -C core vet ./...
```

**No test may find a device on your network.** Every test runs with `RIMOKON_NO_DISCOVERY=1`, which turns off each way Rimokon looks for a device it wasn't given the address of: an LG TV's mDNS lookup of `LGwebOSTV.local`, `rimokon discover` and `rimokon setup`'s search (SSDP, Cast mDNS and the port sweep, which also find Sonos, HEOS and MusicCast speakers), an Android TV's adb mDNS lookup (and `ADB_MDNS=0` for an adb server it starts), and Wake-on-LAN broadcasts past loopback (a TV on 127.x still gets its packet on loopback). With it set, those searches find nothing and fail with their usual error. Explicit addresses can still be used by commands, so a test must also use a scratch profile containing only its synthetic devices. Any value but empty or `0` turns it on. It exists because blanking a TV's address, as every test does, is exactly what sends Rimokon looking for a TV on the LAN: once, a test played a video on a real TV that way.

Each Go test package sets `RIMOKON_NO_DISCOVERY=1` in `TestMain`, directly or through a shared harness. The CI inventory checks the Linux and macOS test packages, including newly added packages. For a package without other setup, use `testguard.Main(m)` from `core/internal/testguard`. New Go tests use [the contract harness](core/internal/contract/contract.go) for scratch homes, children and simulators. Its `Home` sets discovery off, and `discover.Off` disables discovery by default in Go test binaries even when the environment variable is absent or empty. Every scratch environment must keep the switch on. The suites that test discovery or Wake-on-LAN turn it off only after the native [lab checks](core/internal/contract/labcheck.go), [external emulator checks](core/internal/contract/emulator_network.go) or native E2E network guards verify the isolated network. Linux uses a private user/network namespace and hides the host name-service and desktop Unix sockets in a private mount namespace. A network namespace alone isn't enough: the host's Unix sockets could still send a name lookup through avahi, D-Bus, resolved, nscd or mDNSResponder. The guards verify the interfaces, routes and sockets before allowing discovery. See [Adding a driver](core/DRIVERS.md) and the [native discovery contracts](core/internal/contract/discover). `RIMOKON_TEST_OWN_NETWORK=1` makes a missing private network fail, and `RIMOKON_CONTRACT_STRICT=1` makes missing fixture prerequisites fail instead of skip. macOS runs the applicable loopback suites with discovery off; the dedicated Darwin Nix DLNA check verifies its restricted local-only sandbox. Linux's `RIMOKON_TEST_ONE_LOOPBACK=1` also exercises the single-address path used on macOS. Never work around a failed seal by running the test on the host network.

CI also runs ShellCheck, a QML syntax check, the plugin and translation checks, native installer round trips, and the [Ubuntu, Debian and Fedora install](docs/install.md#ubuntu-debian-fedora) in fresh containers (`scripts/distro-check` runs that section's commands as written, so a change to them is tested; try it with `podman run --rm -v "$PWD:/src:ro" fedora:latest /src/scripts/distro-check`, never outside a container). The [completion contracts](core/internal/contract/completions) check every subcommand in each command's `--help` against the bash, fish and zsh completions, so a new subcommand needs adding to all three. `tests/zsh_complete.zsh` drives zsh's completion on a pty. The skill test checks that every command [the agent skill](skills/rimokon/SKILL.md) mentions is in its tool's `--help`. The [browser extension](extension/README.md) is plain JavaScript with no build step and no dependencies: the [frontend contracts](core/internal/contract/frontend) check its manifest, its permissions and, with Node installed, pairing and bookmarklet code. The web contract suites drive `rimokon web`'s `/cast` and `/tvs` over HTTP with a stand-in caster.

Run the same ShellCheck 0.11.0 that [CI pins](.github/workflows/ci.yml):

```sh
shellcheck scripts/tv-emulator tests/e2e/run scripts/distro-check install.sh packaging/install-shared.sh packaging/aur/install-files.sh packaging/aur/check-files.sh packaging/aur/check-upgrade.sh packaging/aur/check-arm64.sh .local/share/bash-completion/completions/rimokon tests/own-network.sh .github/ci-plan.sh .github/release-files.sh .github/apt-install.sh .github/apt-media-cache-key.sh .github/linux-check.sh scripts/linux-signs apps/linux/recentre.sh apps/linux/shot.sh packaging/linux/check-windows.sh
```

CI verifies the pinned ShellCheck archive before running it. It also runs the native source inventory and independently frozen protocol checks:

```sh
go -C core test -count=1 ./internal/ci -run '^(TestRepositoryHasNoPython|TestNoPythonGuardFixtures)$'
go -C core test -count=1 -v ./internal/ci -run '^(TestFrozenProtocolFixtureCorpus|TestFrozenOracleCorpusRejectsMissingChangedExtraAndLinkedFiles|TestFrozenProtocolOracleScheduled)$'
```

The full native suite uses Bash with `complete` and `compgen`, fish, zsh, Node, jq, FFmpeg and ffprobe, OpenSSL and Git; Linux also uses util-linux, iproute2 and dbus-daemon for its private fixtures; where util-linux isn't on the PATH, as in the Nix check, `RIMOKON_TEST_UNSHARE` and `RIMOKON_TEST_MOUNT` name its `unshare` and `mount` for the settings' full-disk test. The native package builders declare their actual test tools in `flake.nix` and the AUR source recipe. The QML syntax check uses Qt's `qmlformat`. A deliberately scoped local run can omit tools it does not use; the required CI runs exercise their specified prerequisites. The Go test result cache can miss edits to QML, Swift, examples and workflow files outside `core/`. Use `-count=1` for those source checks, as CI does.

The tests in [page_simple_browser_test.go](core/internal/web/page_simple_browser_test.go) lay out the phone page's large buttons in Chrome or Chromium, on Linux, and tap them. They are skipped where neither is installed, but a run with `RIMOKON_CONTRACT_STRICT=1`, as in CI, fails without one. The Nix build has no browser, and says so with `RIMOKON_TEST_BROWSER=0`.

A failed manually run workflow must be fixed and rerun successfully for the PR's current head before merging, even when a later check with the same name passes.

### Contract tests

The Go suites in [core/internal/contract](core/internal/contract/contract.go) run the real installed CLI in scratch homes. Each test checks the user-visible output, exit status and observable simulator or stand-in effects. They seal network access and reject non-loopback fixture addresses. A new Go command or device uses Go tests. Historical expected strings and settings files are preserved in fixtures even though the old implementations have been removed.

```sh
cd core
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 go test -race -count=1 ./internal/contract/...
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 RIMOKON_BIN=/absolute/path/to/rimokon go test -count=1 ./internal/contract/...
```

`RIMOKON_BIN` selects a packaged binary for the contract tests. Without it, the harness builds `core/cmd/rimokon` with the release's Go settings. `RIMOKON_TEST_ONE_LOOPBACK=1` exercises the single-address path used on macOS. These Linux commands require the namespace-backed harness for simulator commands. On macOS, use the applicable discovery-off loopback suites; never grant real network access to a routine test. See [Adding a driver](core/DRIVERS.md) for the network and process helpers.

- Devices: [LG](core/internal/contract/lg), [Samsung](core/internal/contract/samsung), [Android TV](core/internal/contract/androidtv), [Fire TV](core/internal/contract/firetv), [Cast](core/internal/contract/chromecast), [DLNA](core/internal/contract/dlna), [CEC](core/internal/contract/cec) and [speakers](core/internal/contract/speakers). Android TV uses the remote-v2 simulator and a stand-in for `adb`; its protocol golden vectors are in `tests/fixtures/atvremote`.
- Sound over Bluetooth: [this computer's sound on an LG or a speaker](core/internal/contract/bluetooth), with stand-ins for BlueZ, the sound server and logind.
- Settings, lifecycle, discovery and CLI: [settings](core/internal/contract/settings), [TOML configuration](core/internal/contract/config), [discovery](core/internal/contract/discover), [setup](core/internal/contract/setup), [scenes](core/internal/contract/scenes), [status](core/internal/contract/status), [logs](core/internal/contract/logs), [doctor and menu](core/internal/contract/rimokon), [refusals](core/internal/contract/refusals) and [last act](core/internal/contract/lastact).
- Apps and private input: [apps](core/internal/contract/apps), [app buttons](core/internal/contract/appbuttons), [Info key](core/internal/contract/infokey), [MCP](core/internal/contract/mcp), [web](core/internal/contract/web), [media libraries](core/internal/contract/library) and [the Plex account with the Plex apps on TVs](core/internal/contract/plex). Plex's own service, a server and an app are [simulated](core/internal/sim/plex) from what Plex publishes, and the simulator says what is an assumption.
- Casting and screen: [caster launcher](core/internal/contract/castlauncher), [desktop screen](core/internal/contract/screen), [screen on the TV](core/internal/contract/screentv), [screen setup](core/internal/contract/screensetup) and [MPRIS](core/internal/contract/mpris).
- Windows: [the Linux app](core/internal/contract/linuxapp) and [the Omarchy widget](core/internal/contract/plugin) run in Quickshell, with nothing on your screen. The tests press, type and read as a person does. They are skipped without Quickshell, and the widget's also without Omarchy. `RIMOKON_LINUX_APP_QS_REQUIRED=1` and `RIMOKON_PLUGIN_QML=1` make them fail instead. `RIMOKON_LINUX_APP_ON=qt` runs the app's tests without Quickshell, on Qt 6 alone. They press keys with one QML module more than the app needs: `qml6-module-qttest` on Ubuntu and Debian. The CI jobs `linux-app` and `checks` run all of them. Those have no font but DejaVu, and a text may be wider there than on your computer. To try that, name a fontconfig file with DejaVu alone in `FONTCONFIG_FILE`.
- The Mac app: the tests in [macos/Tests/AppTests](macos/Tests/AppTests) open its panel and its windows, with a stand-in for `rimokon` that writes down each command. They press the buttons and the keys, and look at what it was asked to do. They need a Mac: `macos/test-shell.sh` runs them there, and so does the CI job `macos-contract-go`, at night and for a pull request that changes something in `macos`.

Test what happens, not how the code or the guide words it. A test that looks for a phrase in a source file fails when somebody writes the same thing another way, and passes when the phrase is there and the thing is broken. Run the window, the page or the program instead. Reading the source is right only for a rule that no run can show, such as no pasted text in any command's arguments. Say so beside that test. Before you remove a test, break the code on purpose and see that another test fails ([#792](https://github.com/eyadsibai/rimokon/issues/792)).

The Go contracts and native unit packages contain the former standalone test cases. The required Linux `test` gate includes the full native Go race job, the build and vet on go.mod's minimum Go (`go-minimum`), the release-artifact contract job, the one-loopback job, simulator E2E, the distro matrix and the release's arm64 contract run (`release-arm64`) whenever the plan schedules them. `release-arm64` runs the release workflow's own arm64 steps on an arm64 runner: nightly and by hand, and on a pull request that changes `release.yml` or `ci.yml`. Like the macOS jobs, it stays off ordinary pull requests and pushes. A release already needs a nightly or manual CI run on the tagged commit for the macOS jobs; that run includes `release-arm64`, so check that it passed before tagging, or the tag is still the first arm64 test of what was merged since the last nightly. Packaging checks exercise the same checked native artifact. There is no separate development-language test planner. The Linux `contract-go` and `contract-one-loopback` jobs each run two independent matrix jobs: `other`, the other contract packages, and `caster`, three measured groups of the caster's top-level tests side by side. The release, and `release-arm64` with it, runs both on one runner at once: `linux run normal contracts`, every contract package against the program that it attaches. The `go` job is two as well: `contracts`, all contract packages with the caster's in two groups, and `rest`, every other package. The planner discovers the actual Go tests, examples and fuzz seed cases, checks that every one is assigned exactly once, and counts an unmeasured test as ten seconds. All subtests run with their enclosing test. The required gate covers the whole matrix, and the tag-release gate requires each individual job. The package and release checks still run their full suites.

From `core`, in the same sealed strict environment as above, use `go run ./cmd/contract-shards linux list normal caster-1` to see a caster assignment and `go run ./cmd/contract-shards linux run normal caster-1` to execute it (with the absolute packaged `RIMOKON_BIN`). Select `loopback` and set `RIMOKON_TEST_ONE_LOOPBACK=1` to use the single-address assignment. `caster` runs its three parts at once, `other` runs every non-caster package without a test-name filter, and `normal contracts` is both at once, as the release and the Nix package have it. `source all` tests every package of the module with the caster's parts beside the others, which is Nix's check of the program it builds; it hands on the `go test` flags that come after it. `linux list race contracts` and `linux list race rest` show the two parts of the `go` job, which between them have every package of the module. The macOS contract planner continues to assign whole packages.

CI job times vary with runner load, caches and mirrors. The table has the jobs' own times, without the wait for a runner, in seven runs of main from 25 December 2026 to 1 January 2027 ([51750823534](https://github.com/eyadsibai/rimokon/actions/runs/51750823534), [51812576710](https://github.com/eyadsibai/rimokon/actions/runs/51812576710), [51824536350](https://github.com/eyadsibai/rimokon/actions/runs/51824536350), [51832426990](https://github.com/eyadsibai/rimokon/actions/runs/51832426990), [51840956468](https://github.com/eyadsibai/rimokon/actions/runs/51840956468), [51852884708](https://github.com/eyadsibai/rimokon/actions/runs/51852884708) and [53205963302](https://github.com/eyadsibai/rimokon/actions/runs/53205963302)). Those of the Mac, Homebrew and arm64 jobs are from the nightly runs of 28 December to 1 January ([52211433585](https://github.com/eyadsibai/rimokon/actions/runs/52211433585), [52436624973](https://github.com/eyadsibai/rimokon/actions/runs/52436624973), [52664893328](https://github.com/eyadsibai/rimokon/actions/runs/52664893328), [52888189442](https://github.com/eyadsibai/rimokon/actions/runs/52888189442) and [53077400188](https://github.com/eyadsibai/rimokon/actions/runs/53077400188)).

| Job | Time |
|---|---|
| `plan`, `test`, `nix`, `macos` gates, `raycast-tests` | Seconds |
| `go-minimum` | 1 min |
| `distros` | 1–2 min per image |
| `checks`, `linux-app` | 3–4 min |
| `contract-go` | `caster` 8–11 min, `other` 9–13 min |
| `contract-one-loopback` | `caster` 8–9 min, `other` 12–14 min |
| `go` | `contracts` and `rest` 12–17 min each |
| `e2e` | 10–15 min |
| `nix-checks` | `rimokon-core` 31 min, `rimokon` 25 min ([on 2 January 2027](https://github.com/eyadsibai/rimokon/actions/runs/53342636162), since each has a machine of its own). Both together 33–44 min in the seven runs, and 1 min when the cache had that commit's results |
| `release-arm64` | 18–19 min, before its contracts ran side by side |
| `macos-unit` | 1–2 min for two shards, 29–36 min for the third |
| `macos-contract-go` | 21–27 min per shard |
| `macos-app` | 2–3 min |
| `homebrew` | 4–8 min |

A push to main took 34 to 44 min in these runs, and Nix's checks were the slowest job in each. Five runs of 23 December, before the jobs were divided and Nix tested its packages side by side, took 57 to 59 min.

The caster's tests take the longest of any package. Their three parts are divided by the times in [caster_timings.go](core/cmd/contract-shards/caster_timings.go). That list also says why a slow test is slow, and how to measure again. Add a new test's time to it: until then the test counts as ten seconds, and when more than one in twenty have no time, a check fails. In run [53277040898](https://github.com/eyadsibai/rimokon/actions/runs/53277040898) of 2 January 2027 the parts took 458, 474 and 479 s with the packaged program, where the job stops one after 15 minutes, and 325, 409 and 412 s with one loopback address.

Most of that time is waiting, for a TV or for the caster's own clock. So give a new test that waits `atOnce(t)`, which has it run beside the others, and load the videos that it isn't about with `quickLoad` (both are in [fixture_test.go](core/internal/contract/caster/fixture_test.go)). On a developer's computer, that took the package's tests from 1087 s in a row to 869 s ([#742](https://github.com/eyadsibai/rimokon/issues/742)).

Tests that need the same port on the same address take turns. On Linux that's only tests of the same package, as each package's tests have a network of their own. On a Mac, all of a user's runs take turns.

On slow mirror days the E2E apt step alone has taken 8–12 min ([#686](https://github.com/eyadsibai/rimokon/issues/686)). Its job allows 30 min, with a separate 15 min limit on the simulator tests so package preparation does not consume their time. The tests run sealed against simulators. Ubuntu package acquisition has a shared six-minute budget for list updates, downloads and retries; offline configuration has a separate three-minute limit on the disposable runner. Failed acquisition never falls through to a networked install. The media-tool steps restore complete `.deb` files from an Actions cache keyed by the Ubuntu release, architecture, sources, UTC day, job and package-version inventory. A daily key refresh allows changed repository package versions to populate the immutable cache. The restore first looks for the same source inventory, then the same distribution, release and architecture. This lets different Ubuntu mirrors share packages across jobs while each installer checks restored bytes against SHA256 values from its own fresh authenticated apt plan. Restored candidates are separated from the save path. Only verified archives from that plan are published. A job that skips installation because its media tools are already present publishes no restored archives. Partial downloads survive retries within the same step. A package that cannot be installed still fails the step by name. The Go, contract, E2E, ARM64 pre-release and emulated-TV media-tool steps allow at most 12 minutes, including subsequent offline configuration. The tag-release job uses the bounded helper as well.

The CI and release workflows pin the same Go patch version. `go-minimum` builds and vets the code, tests and macOS files included, with exactly the release in `core/go.mod`'s `go` line (through `GOTOOLCHAIN`), so a call into a newer standard library fails the pull request. Raising that line on purpose means raising the job's `GOTOOLCHAIN` with it; `internal/ci` keeps the two equal. The release workflow checks Linux CI on the tag, runs the sealed contracts and package smoke checks on both native Linux binaries, and attaches those artifacts and the macOS archive with SHA256SUMS before publishing. The AUR check runs on every change because the source tests and installer read across the tree.

The README and the home page say near the top which release they describe: the newest one that has notes in `docs/release-notes`. So a release begins with its notes, in `docs/release-notes/vX.Y.Z.md`, and then this command, which writes its number on both pages. Until that's done, `TestThePagesSayTheirRelease` fails:

```sh
RIMOKON_GOLDEN=write go -C core test -count=1 ./internal/ci -run TestThePagesSayTheirRelease
```

A manual new release run for an already-published tag is expected to fail by design: the macOS archive is not byte-reproducible, and older tags lack tag CI. Recover by rerunning the original release workflow's failed jobs, retaining its verified artifacts. Published assets may never be replaced with differing bytes; changes that require different artifacts need a new tag.

The website tells of the newest release, so it goes out with each release: [pages.yml](.github/workflows/pages.yml) runs once the release workflow has succeeded, as the bar plugin's mirror does. A change to `site/` or `assets/` that's merged in between waits for the next release. To correct the website sooner, make a branch from the release's tag with only the correction, and bring the same correction to `main` with a pull request. Then run the [Website workflow](https://github.com/eyadsibai/rimokon/actions/workflows/pages.yml) by hand, from `main`, with that branch as its `ref`. It checks the pages in the release's own source first: if one names a command that the release doesn't have, nothing is published.

On pushes to main and nightly CI, selected LG and DLNA Go simulator contracts run in two independent processes on the same runner against the packaged executable. Their required private networks keep the fixed ports isolated when runs overlap (#143).

Beside the contracts, `macos-unit` runs the tests whose names are in [named-tests](core/cmd/named-tests/main.go), and so does the Nix package. The job fails when one of them didn't run, because it has another name now or because it skipped itself. So when you give one of them another name, change it there too. `TestTheNamedTestsAreThere` reminds you on Linux ([#792](https://github.com/eyadsibai/rimokon/issues/792)).

The three native macOS contract jobs split the Go packages by their measured durations and each tests the packaged executable. The planner discovers every package, including newly added ones, and accounts for the measured extra install/harness and caster race work in the jobs that run those checks. Run `go run ./cmd/contract-shards list job:0/3` from `core/` to inspect the first shard. Refresh the package durations and extra job costs from native CI logs. The verbose Chromecast contract logs include `cast-phase` timings for scratch-home setup, single-loopback lease wait, simulator startup, configuration, commands, control calls and cleanup. The separate lease timer distinguishes time waiting for another test from actual simulator startup. A separate focused test covers the harness's source-build and installation path. The [package CI](.github/workflows/ci.yml) also runs the native Nix flake checks and builds the exact checked Linux artifact (`nix build .#checks.x86_64-linux.rimokon`). Its wrapper test commands require a private network on Linux. The separate Darwin check builds the ordinary package and exercises its exact core executable under the verified restricted sandbox with the dedicated `rimokon-darwin-dlna` check. The [installer workflow](.github/workflows/installer.yml) retains native hosted round trips and process-group regression receipts; ordinary local contract runs use scratch stand-ins.

### End-to-end tests

`tests/e2e/run` runs whole journeys through `rimokon` as you would at the terminal, and checks what you'd see: Rimokon's output and the simulators' state. Power off, `status` and the bar's `pipe` saying off, Wake-on-LAN back on; volume, mute and unmute; the sleep timer, set, cancelled and fired; inputs and apps, opened and closed; keys, `remote` on a pty, typing, a toast, a screenshot; casting a file and a link, and stopping; `rimokon web`'s `/tvs` and `/cast` with the token; which TV a command goes to (`rimokon <tv> ...` by name or prefix, `-t`, `RIMOKON_TV`, `rimokon use`); and `rimokon devmode status`. The native coverage is in [core/internal/contract/e2e](core/internal/contract/e2e), [core/internal/e2e](core/internal/e2e) and [core/internal/e2e/real](core/internal/e2e/real). `rimokon screen` isn't covered, as it changes your desktop.

The speaker journeys link the TV to a Sonos (`speaker = "den"` in its TV settings table): `rimokon vol up`, `down` and `N`, `mute` and `unmute` change the speaker and leave the TV alone (both simulators are checked); `-s`, `--speaker` and `RIMOKON_SPEAKER` pick another speaker, by name or prefix, with or without a link. Native coverage includes volume, mute, playback, status, and `state`, `play`, `pause`, `stop` and `track` on a grouped member, which go to its group's coordinator. The commands that still hand off to [soco-cli](https://github.com/avantrec/soco-cli) use a stand-in for its optional executable. The actual SoCo CLI 0.4.82 witness is an explicit local opt-in with a staged absolute executable path: it compares those five commands, and `track` for radio, line-in, podcast and audiobook items, byte for byte with soco-cli's own output.

Against native in-process LG and Sonos simulators, with the selected Rimokon artifact and a scratch configuration:

```sh
tests/e2e/run -v
RIMOKON_E2E_BIN=/absolute/path/to/rimokon tests/e2e/run -run Volume
RIMOKON_E2E_SOCO_CLI=/absolute/path/to/sonos tests/e2e/run -run TestOptionalActualSocoCLI
```

Use Linux (or a Linux VM/container) with working unprivileged user, network and PID namespaces. The launcher builds Rimokon into scratch if `RIMOKON_E2E_BIN` is unset, requires a private PID supervisor with parent-death cleanup, and each native suite verifies its own private loopback network before any device journey. The full run requires FFmpeg and yt-dlp for the local file, link and web cast journeys. yt-dlp is optional for Rimokon itself and for filtered tests without those journeys; the fixture resolves an explicitly selected interpreter privately if the installed optional tool uses one. No simulator resolver or staged external simulator binary is needed. An unfiltered run requires the actual LG and Sonos simulator journeys, restoration drill, and directed LG, Sonos and generic fake-device PASS markers. The simulator network never reaches the internet, real TVs or host name-service sockets.

Real hardware acceptance is a separate, test-only Go command. Read [Native directed acceptance tests](core/cmd/rimokon-e2e-real/README.md) before running anything against a real device; [Testing on a real TV](docs/testing-on-a-real-tv.md) is the short version, with the checks only a person can make. It is never part of CI or `tests/e2e/run`. For a configuration-only preview:

```sh
go -C core build -tags rimokon_e2e_real -o /absolute/path/to/rimokon-e2e-real ./cmd/rimokon-e2e-real
/absolute/path/to/rimokon-e2e-real --dry-run-real-config
```

Actual hardware journeys require explicit authorization of the exact device and operations. The runner requires `RIMOKON_E2E_REAL=1` and `RIMOKON_E2E_BIN` with the staged native executable; `RIMOKON_E2E_HOST` picks the LG by its literal unicast address, and without it the run tests the first LG in the config. After a failed journey it restores the TV and goes on, prints a summary, and exits 1 if any failed; `RIMOKON_E2E_RUN` chooses journeys by name. The directed LG journeys require a saved pairing key and `RIMOKON_E2E_WOL=1` with a saved unicast MAC and IPv4 address. The generic mode uses `RIMOKON_E2E_GENERIC=1`; without wake authorization the TV must already be on. Screenshot, public YouTube and read-only Developer Mode checks are separately authorized with the flags in the native guide. Discovery remains disabled and the runner copies only the selected configuration and key into scratch. It saves device state, restores it after each journey and after signals, and fails on an unsuccessful restoration.

The separately authorized Sonos mode uses `RIMOKON_E2E_SPEAKER` with the saved speaker name and an already-on LG. It refuses power cycles, limits volume movements to two points and restores volume and mute, leaving playback-changing journeys skipped. The native fake-device restoration tests drill in-flight signals and failed journeys. The runner reports each failed restoration step; the native guide describes the process-cleanup guarantees on Linux and Darwin. No purchases, settings, system menus or Developer Mode installs.

## Dependencies

Each kind of dependency is declared in one place:

| What | Where | Who gets it |
|---|---|---|
| Programs (FFmpeg, optional yt-dlp, soco-cli and device-specific tools) | `packaging/aur/*/PKGBUILD`, `packaging/homebrew/Formula/rimokon.rb` and `flake.nix`; [docs/install.md](docs/install.md#what-each-program-is-for) says what each is for | users |
| Native test tools (shells, Node, jq, OpenSSL, Git, namespace tools and the required media tools) | the source-package check dependencies in `packaging/aur/rimokon/PKGBUILD`, `flake.nix` and the provisioning steps in [.github/workflows/ci.yml](.github/workflows/ci.yml); ShellCheck is pinned there | contributors and CI only |
| The Go toolchain (`rimokon`; pinned TOML and MQTT dependencies in `core/vendor`) | `core/go.mod` | whoever builds it: `install.sh` with Go installed, and the packages |

Rimokon and its default native development suite have no Python or uv dependency. Optional user tools such as yt-dlp and soco-cli may have their own dependencies. The historical independent oracle sources are available from pinned Git revisions for deliberate fixture refreshes, outside the normal build and test workflow.

### Testing against emulators and simulators

The ordinary tests use stand-ins and in-process simulators. `scripts/tv-emulator` runs the external protocol simulators and a real DLNA renderer, so Rimokon can be tested end to end, on your machine (Linux) and in CI ([emulators.yml](.github/workflows/emulators.yml)). Build the release-style executable to an absolute scratch path first:

```sh
(
    set -e
    CGO_ENABLED=0 go -C core build -trimpath -o /absolute/path/to/rimokon ./cmd/rimokon
    RIMOKON_EMULATOR_DIR="$(mktemp -d "${TMPDIR:-/tmp}/beam-tv-emulator.XXXXXXXX")"
    export RIMOKON_EMULATOR_DIR
    trap 'scripts/tv-emulator stop' EXIT
    scripts/tv-emulator all start
    RIMOKON_BIN=/absolute/path/to/rimokon RIMOKON_EMU_REQUIRE=1 RIMOKON_CONTRACT_STRICT=1 \
        scripts/tv-emulator run bash -c 'cd core && go test -race -count=1 -v ./internal/contract/emulator'
)
```

This creates a separate session directory so cleanup stops only this run's emulators, even if startup fails. The unfiltered required run needs all four devices. For LG alone, replace `all start` with `lg start` and add `-run "^TestLG"` to the Go test command inside the quoted `bash -c` argument. This keeps the selected LG required while omitting the other devices' tests.

| Device | What it is | What it checks | Address |
|---|---|---|---|
| `dlna` | [gmrender-resurrect](https://github.com/hzeller/gmrender-resurrect), a real UPnP MediaRenderer, playing into GStreamer at real speed with no picture or sound | Discovery, setup, and the queue of `rimokon cast`: play, pause, seek, next, the end of a video, stop, volume and mute | 192.0.2.10 |
| `lg` | [native LG simulator](core/internal/sim/lg), a simulator of webOS's SSAP API | Pairing and the client key, volume, power, apps, inputs, keys on the pointer socket, typing, toasts, screenshots (`rimokon tv shot`, grid typing), a dropped connect handshake, `rimokon tv pipe`'s subscriptions, turning off and Wake-on-LAN, and the read-only calls a real TV answers | 192.0.2.20 |
| `samsung` | [native Samsung simulator](core/internal/sim/samsung), a simulator of Tizen's remote WebSocket and REST API, with the DLNA volume Samsung TVs answer | Pairing and the token, keys, apps (listed or not), deep links, `rimokon discover`, standby and Wake-on-LAN | 192.0.2.30 |
| `roku` | [native Roku simulator](core/internal/sim/roku), a simulator of Roku's [External Control Protocol](https://developer.roku.com/docs/developer-program/dev-tools/external-control-api.md) (HTTP on port 8060), a Roku TV or a streaming stick | SSDP discovery (`roku:ecp`) and `rimokon tv` commands; the protocol endpoints are also checked on loopback in the ordinary native suite | 192.0.2.40 |

The simulators test Rimokon's side of each protocol, not the TVs' firmware: they answer in the shapes the client libraries expect ([aiowebostv](https://github.com/home-assistant-libs/aiowebostv), [PyWebOSTV](https://github.com/supersaiyanmode/PyWebOSTV), [samsungtvws](https://github.com/xchwarze/samsung-tv-ws-api)), so a change in a real TV's behaviour still needs a real TV. LG's own emulator (a 1.3 GB VirtualBox image behind a licence click, discontinued after webOS 6) and Samsung's Tizen Studio emulator aren't documented to run the control API Rimokon uses, and webOS OSE doesn't include it.

Everything runs in a network namespace of its own (`unshare`, no root) that holds loopback and dummy interfaces on the documentation subnet 192.0.2.0/24; this computer is 192.0.2.1 there. The devices share its network stack, so a routing rule has the DLNA renderer answer searches from its own address (192.0.2.10), as a TV does. A mount namespace hides the host's avahi, D-Bus, resolved, nscd and mDNSResponder sockets, which an mDNS lookup would otherwise go out through. Nothing in it can reach your network or the internet, so a test can't touch a real TV, while discovery, SSDP and Wake-on-LAN behave as at home. The native external contracts independently verify this layout and its host socket exclusions. They run only inside it (`scripts/tv-emulator run` enters it); outside it they skip or refuse according to their dedicated guard. `RIMOKON_EMU_REQUIRE=1` requires the selected emulated devices. You need Go, util-linux, iproute2 and OpenSSL, and ffmpeg and ffprobe with H.264 and AAC support (libx264) for the test videos. Missing media tools fail the required run; an optional run may skip the corresponding `dlna` cases; for `dlna`, `gmediarender` on your PATH or Nix (which builds it from the flake's nixpkgs, about 880 MB with GStreamer the first time). Ubuntu 24.04 confines unprivileged namespaces: allow them with `sudo sysctl -w kernel.apparmor_restrict_unprivileged_userns=0`. `GET http://<address>:<port>/_sim/state` shows a simulator's state (port 1817 for LG, 9197 for Samsung, 8060 for Roku). `POST` a JSON object to `/_sim/set` on the same port to change it, as the tests do: for the LG simulator, for example, `{"screenshot": [r, g, b]}` (or a base64 JPEG or PNG) sets what `executeOneShot` captures, `{"stall_handshakes": N}` leaves the next N WebSocket handshakes unanswered, as a real TV now and then does, `{"sound_output": "external_arc"}` sends the sound to a soundbar, `{"power": "Active Standby"}` sets the state an "off" TV with Quick Start+ answers with, and `{"errors": {"<uri>": "401 insufficient permissions"}}` refuses a request as current firmware refuses some. The native LG simulator's [Options and Set implementation](core/internal/sim/lg/sim.go) define these controls.

The protocol simulators are native Go packages ([#197](https://github.com/eyadsibai/rimokon/issues/197)). A Go test starts one with its `Start(Options{})`, steers it with `Set` and looks at it with `State`. On Linux each can have a loopback address of its own, so many run at once; single-address fixtures are run serially where required. The commands in `core/cmd` are development helpers for the external emulator launcher. What simulators share is in [core/internal/sim/simkit](core/internal/sim/simkit). The recorded `TestParity_*` suites compare native traffic and complete replies with the independently captured transcripts in `testdata`. The current suites refuse to regenerate their own expected answers.

- [Samsung](core/internal/sim/samsung): `samsung.Start`, `core/cmd/samsung-sim`, remote WebSocket, REST and DLNA behavior, including edge cases and refused or delayed replies.
- [LG](core/internal/sim/lg): `lg.Start`, `core/cmd/lg-sim`, the previous full SSAP, pointer, power, screenshot, YouTube, DIAL, Developer Mode, SSDP and DLNA cases. To see what a command does without a TV, or to film it, run `go -C core run ./cmd/lg-sim --dlna --screen 127.0.0.1:8811` and open that address in a browser: it draws what's on the simulated TV's screen, with the apps, the volume, messages and the video that's cast.
- [Roku](core/internal/sim/roku): `roku.Start`, `core/cmd/roku-sim --port 0 --ssdp-port 0` picks free loopback ports and reports them. The native fixtures cover queries, methods, key/type/app requests, SSDP, power, `/_sim/set` and refused *Control by mobile apps* requests. See [the Roku contract](docs/design/roku.md#the-contract) for the expected driver behavior.
- [Sonos](core/internal/sim/sonos): `sonos.Start`, `core/cmd/sonos-sim --port 0`, SOAP headers, descriptions, paths, arguments and simulator error modes.
- [HEOS](core/internal/sim/heos): `heos.Start`, `core/cmd/heos-sim`, newline-delimited TCP commands and controllable HTTP state.
- [MusicCast](core/internal/sim/musiccast): `musiccast.Start`, `core/cmd/musiccast-sim`, recorded HTTP actions, argument and error modes.
- [Denon and Marantz receivers](core/internal/sim/denonavr): `denonavr.Start`, `core/cmd/denonavr-sim --port 0`, IP Control's commands over TCP, with one connection at a time and commands dropped when they come too fast.
- [Google Cast](core/internal/sim/cast): `cast.Start`, `core/cmd/cast-sim --host 127.0.0.1`. CASTV2 TLS on 8009, Eureka HTTPS on 8443 and HTTP/control on 8008. `TestParity_Cast` compares the frozen former simulator's literal wire replies, Eureka JSON, media sessions, broadcasts, malformed/refused connections and playback clock. See [its archived provenance](core/internal/sim/cast/testdata/provenance.md).
- [Fire TV](core/internal/sim/firetv): `firetv.Start`, a Fire TV with ADB debugging on, on a loopback address: the prompt for a new key and what can come of it, the commands that Rimokon sends as each Fire OS version answers them, and how it shows itself on a network. It never runs anything on your computer. `RIMOKON_TEST_FIRETV_ADB_REAL=1` also tries it with the real `adb` program (Linux). Its [guide](core/internal/sim/firetv/README.md) says what is still to be checked on a real Fire TV ([#15](https://github.com/eyadsibai/rimokon/issues/15)).
- [Android TV](core/internal/sim/atvremote): `atvremote.Start`, pairing and the remote over TLS. `voice_mode` has it take what's said to it, refuse or say nothing. That part was made from androidtvremote2's source and hasn't been compared with a real TV. The sound comes from [stand-ins](core/internal/sim/recorder) for `pw-record`, `arecord` and a Mac's Rimokon Sound, so no test touches a microphone.

Run recorded parity through the native suite in a private network:

```sh
RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1 RIMOKON_TEST_OWN_NETWORK=1 go -C core test -count=1 -run '^TestParity_' ./internal/sim/...
```

The independent Android protocol golden bytes (`tests/fixtures/atvremote`) and CastMessage codec frames (`tests/sim/cast_frames.json`) were produced by androidtvremote2 and pychromecast. [The frozen corpus test](core/internal/ci/frozen_protocol_fixtures_test.go) contains their complete SHA-256 manifest and the historical generator paths pinned to commit `500eb9411101552a5ff96ec49e563e39b7792b39`, including their own dependencies and independent scratch-only regeneration instructions. The [Cast transcript provenance](core/internal/sim/cast/testdata/provenance.md) likewise pins its independent historical source. Refresh an oracle deliberately from those sources, never from Rimokon's own codec or simulator. The routine suite only reads and checks the captured bytes.

CI also tests HDMI-CEC on a virtual bus: the kernel's `vivid` driver and `cec-follower`, through [the native vivid contract](core/internal/contract/cecvivid). Loading `vivid` needs root; the workflow verifies the virtual devices and connected bus before opening them. This runs only in CI, never through `tv-emulator` or against a real CEC adapter. Sonos, HEOS, MusicCast and Google Cast have native protocol simulators but no firmware emulator here.

## The Android TV emulator

Rimokon can be tested against a real Google TV: Google's own TV system image in the Android emulator, which ships the Android TV Remote Service that Rimokon talks to. `scripts/android-tv-emulator` sets it up in `~/.cache/rimokon-atv-emulator` (nothing is installed system-wide, and your own `~/.android` isn't touched): with Nix, the emulator and adb come from nixpkgs' `androidenv`; without it, from Google's packages on dl.google.com. The image is `system-images;android-36;google-tv;x86`: the remote service carries 32-bit ARM code, which the x86 image runs through its ARM translation and the x86_64 image refuses (the service isn't installed there). The first setup downloads 1.3 to 1.5 GB (the system image is about 1 GB of it) and unpacks to about 9 GB. On Linux it needs KVM (`/dev/kvm`); the emulator takes about 3.5 GB of memory.

Where it runs:

- **Linux with an Intel or AMD processor**: this is what CI uses.
- **Linux on Arm**: it can't. Google's Android SDK has no emulator for it, and the script says so before it downloads anything.
- **A Mac with Apple Silicon**: nobody has tried it yet ([#83](https://github.com/eyadsibai/rimokon/issues/83)). It can only run Arm images, and those refuse 32-bit code, as the x86_64 one does. So the script takes an older image there, `system-images;android-33;google-tv;arm64-v8a`: up to Android 13 the remote service has no native code.

```sh
# Excerpts from the verified private SDK payload in the workflow:
cd core
export RIMOKON_NO_DISCOVERY=1 RIMOKON_CONTRACT_STRICT=1
export RIMOKON_BIN=/absolute/path/to/rimokon
export RIMOKON_ATV_CACHE=/absolute/path/to/owned-sdk-cache
RIMOKON_ANDROID_EMULATOR_GUARD_CHECK=1 go test -count=1 -v ./internal/contract/androidemulator -run '^TestSealedLoopbackGuard$'
# The workflow starts the owned emulator and ADB server here.
# Once ready in the same namespace, select a private test-owned home:
export RIMOKON_EMULATOR_HOME=/absolute/path/to/new-private-test-home
RIMOKON_ANDROID_EMULATOR_TEST=1 go test -race -count=1 -v ./internal/contract/androidemulator -run '^TestAndroidSDKEmulator$'
RIMOKON_ANDROID_EMULATOR_TEST=1 RIMOKON_ANDROID_EMULATOR_REUSE_ONLY=1 go test -race -count=1 -v ./internal/contract/androidemulator -run '^TestAndroidSDKEmulator$'
```

The [Android emulator workflow](.github/workflows/android-tv-emulator.yml) is the complete sealed entry point. It fetches the SDK with `scripts/android-tv-emulator setup` before isolation, then verifies a private loopback-only network, dropped capabilities, PID supervision and a private console token home, starts its local ADB server and owned emulator, and runs both native suites with cleanup and exact completion markers. The commands above are excerpts for that verified payload, not a standalone host runner.

`start` returns once the TV is really ready, not only booted: the package manager answers, the remote service is installed and listening, the home screen is in front, and the Play Store has updated itself. A first boot with a network updates the Play Store about half a minute in, which kills whatever it was showing; tests that ran into that failed now and then. An image whose Play Store doesn't update (no network, or already current) waits `RIMOKON_ATV_SETTLE_TIMEOUT` (150 s) for it, then goes on.

The native suite drives the emulator with real top-level `rimokon` commands (`rimokon status`, `rimokon key`, `rimokon app`, `rimokon type`, `rimokon vol`, `rimokon mute`, `rimokon pipe`, `rimokon off` and `rimokon on`; pairing is `rimokon tv pair`). It checks keys through the focused view and activity, `app`, typing into a text field (as the remote, and over adb), volume and mute through the audio service, `off`/`on` through the power manager, `rimokon status --json` and the bar's `pipe` through ADB. It also asks whether the remote service takes what's said to it, with a stand-in for the recorder, and writes the answer into the log, as nobody knows it yet ([#188](https://github.com/eyadsibai/rimokon/issues/188)). In the same way it asks whether that service answers when a remote asks if it hears, with the TV on and in standby ([#760](https://github.com/eyadsibai/rimokon/issues/760)). The fixture refuses a non-emulator transport, unverified namespace, unsafe console token or arbitrary existing kept home. It uses a scratch configuration whose only TV is the owned emulator on 127.0.0.1. `RIMOKON_EMULATOR_HOME` is a private test-owned path kept for the second run, which strictly requires its saved pairing. Without `RIMOKON_ANDROID_EMULATOR_TEST=1`, the live suite skips.

The emulator's remote ports appear on 127.0.0.1:6466 and 6467 through the emulator's own port redirection (`adb forward` cannot be used here: the remote service hangs up on connections from the TV's own loopback). If those ports are taken inside the private namespace, set different `RIMOKON_ATV_API_PORT` and `RIMOKON_ATV_PAIR_PORT` for both the owned emulator and test. The launcher prints its scratch TOML table, and `scripts/android-tv-emulator --help` lists the settings. Keep all Rimokon/ADB device commands in the verified private payload.

CI runs the suite in its own workflow (`.github/workflows/android-tv-emulator.yml`) on pull requests that touch `core/`, the launcher or workflow, once they're ready for review, and on demand. It requires both native runs on one owned emulator: pair, then strict saved-key reuse, with full completion and cleanup evidence. Both runs check that the TV shows the same key in its certificate at both of its ports. The second one then restarts the TV, which has to keep that key and the pairing: the key is what Rimokon knows an Android TV by.

## The Raycast extension

`raycast/` is the extension for [Raycast](https://www.raycast.com) on a Mac, in TypeScript. [Its README](raycast/README.md) is for the people who use it. It isn't in the Raycast Store yet, and it hasn't been tried in Raycast on a Mac.

The checks run on Linux too. They need Node.js 22.22.2 or newer. In `raycast/`:

```sh
npm ci
npm test
npm run typecheck
npm run lint
npm run build
```

`npm test` opens each command and uses it as a person does, with stand-ins for Raycast, React and `rimokon` (`raycast/tests`). They follow Raycast's documentation. How Raycast itself looks and behaves, only a Mac can show: there, `npm run dev` adds the commands to Raycast.

`raycast/tests/run-simulator.sh` builds `rimokon` and runs the extension's client against two simulated LG TVs, a simulated Android TV and a simulated receiver. CI's `e2e` job runs it. It needs FFmpeg, and a network of its own. This gives it one, and a new home folder:

```sh
RIMOKON_NO_DISCOVERY=1 RIMOKON_TEST_OWN_NETWORK=1 HOME="$(mktemp -d)" sh tests/own-network.sh raycast/tests/run-simulator.sh
```

If the path of the temporary folder is too long for a Unix socket, set `RIMOKON_RAYCAST_TEST_RUNTIME_BASE` to a short private folder.

What to keep in a change:

- Every action names its TV exactly (`-t =name`). The variables that pick another TV or another address are left out of the program's environment. `TestRaycastTakesOutEveryAddressVariable` compares the list with the program's.
- Files go to `rimokon` on stdin.
- A person reads the extension's own sentences, never the program's output, which can have names, paths and links in it.
- A failed action isn't sent again by itself.
- Nobody reads what an action prints. Raycast unloads a command after its window closes, and a program whose reader is gone stops in the middle. Only the level that `rimokon vol N` prints is read, because it comes last.

Before the extension can go into the store ([Raycast's guide](https://developers.raycast.com/basics/prepare-an-extension-for-store)):

1. Try each command in Raycast on a Mac, with and without Rimokon and its app. Answer macOS's questions about the local network and your files both ways. Close the window while a scene runs: the scene should go on.
2. Take three to six pictures with Raycast's **Capture Window** into `raycast/metadata/`. Each is a PNG of 2000 by 1250 pixels.
3. Check that `author` in `raycast/package.json` is the Raycast user name of the person who submits it.
4. Run `npx ray lint`. It asks raycast.com whether that user exists.
5. Take out the sentences that say it isn't in the store: in `raycast/README.md`, `README.md`, `docs/omarchy-and-mac.md`, `site/index.html` and this file.
6. Run `npx @raycast/api@latest publish`. It opens a pull request in [raycast/extensions](https://github.com/raycast/extensions) from your GitHub account.
