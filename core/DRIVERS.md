# Adding a driver to Rimokon

A driver is one kind of TV or speaker (`lg`, `samsung`, `androidtv`, `cec`, `cast`, ...) inside the one Go `rimokon`. This page says how to add one. Read [docs/go-redesign.md](../docs/go-redesign.md) first for why the code is shaped this way. Read `internal/drivers/lg` for a complete example.

Every command says and does the same on every kind: the same words, the same exit codes (section 3). Keep to that when you add or change a driver.

The [v0.12 remote design](../docs/design/remote-controls.md#a-small-shared-contract-before-a-daemon) explains how clients should distinguish unsupported controls from temporarily unavailable ones. Document what the driver can report, especially when it can step the volume but cannot read the level.

## 1. The package

`internal/drivers/<kind>/`, registered from `init`:

```go
func init() {
	device.Register("samsung", device.Kind{New: New, PairWords: pairWords, WakeOnLAN: true, Ports: []int{8002, 8001}, InfoPort: 8001,
		Name: "Samsung", SetupWords: "Samsung: full control", Key: tokenKey,
		Remote: true, MediaKeys: true, OpensApps: true, ListsApps: true, YouTube: true})
}

func New(c device.Config) device.Driver { ... } // c: kind, host and fields from [tv.<name>]
```

`device.Kind` is what Rimokon has to know of the kind without opening a TV: facts that are the same for each TV of the kind. `device.About(kind)` reads them. What takes the open TV, or its settings, is an interface (section 2). A yes or no there (`Alerts`, `YouTube`, `QuickPipe`, ...) says that the driver or its session has the interface, for the commands that have to know before there is one: set it with the interface. One that's left out means "no", so a kind that doesn't say `Remote` is something to cast to, and no more. `Key` or `SharedKeys` names what pairing leaves on this computer (`device.Paired`). `internal/drivers/kinds_test.go` holds the facts against what the driver does.

`cli` imports each driver for its side effect (`_ ".../drivers/lg"` in `cli.go`). Add yours beside it, and the kind to `OwnKinds` and `TVKinds` in `shared/config`. A test that asks about a kind has to import its driver: `About` stops it otherwise.

No other code asks which kind a TV is: it asks `device.About(kind)` what it can do. The few places that still name one are listed with their reasons in `internal/ci/kind_names_test.go`, which fails for a new one.

Build only on what's shared, and add to `shared/` whatever a second driver would also need:

| Package | What it gives a driver |
|---|---|
| `device` | the interfaces below, the typed errors, the registry |
| `dlna` | `Volume`, `SetVolume`, `GetMute`, `SetMute`, `State`, `Seek` on any DLNA renderer. They return errors and never exit |
| `shared/apps` | the apps Rimokon knows by name and their IDs per kind (`Find`, `Known`, `App.IDs`); the favourites (`apps` in config.toml) and which of them a TV can open (`Check`); what to call the app on a TV's screen (`ScreenName`) |
| `shared/term` | the raw terminal for a remote: `Get`, `Set` (at once: it never waits for output nobody reads), `MakeRaw`, `Readable`, `Interruptible` |
| `shared/ws`, `ws/wstest` | WebSocket client (TLS with self-signed certificates and the RSA suites old TVs need), and a fake server for tests |
| `shared/netdial` | every connection and name lookup: `Dialer` for `net.Dialer`, `DialTLS` for `tls.Dialer`, `LookupIPAddr`, `ResolveUDP4`. A release has no cgo, and Go alone doesn't find a `.local` name on Linux; a test fails if `net` or `tls` dials anywhere else |
| `shared/wol`, `shared/discover` | Wake-on-LAN, and the switch that turns discovery off: `discover.Off()` stops mDNS (`discover.MDNS`) and any search for a device that Rimokon wasn't given the address of, and `discover.Allowed(addr)` a search's broadcasts. It's on with RIMOKON_NO_DISCOVERY, the person's own choice, and while nobody is there (`discover.NobodyThere`: a timer, Home Assistant's bridge). `wol.Send` goes by the person's choice alone. While nobody is there it sends only for `on` (`wol.Asked`), so hand it the context that the driver was given. None of this gates a unicast connection to an address that's set up: the driver's own WebSocket and REST, `dlna`'s SSDP and SOAP. A driver that adds a search or a broadcast must check them itself |
| `shared/follow` | finds a device whose address changed. `Way.Use` for one that proves who it is while connecting (LG, Samsung, Android TV); `Known` for one that only gives an id: it's followed when the id and the MAC address both match, and `Known.Where` is asked before anything is sent. `Port` is one the device always listens on; without one (DLNA) it has to say its id to count as there. Status passes `look` false: it never searches |
| `shared/pair`, `config.WritePrivate` | `pair.Path(kind, tv, what)` for keys and tokens, written 0600 |
| `config.AddressVariable`, `config.OtherAddress` | the variable that gives a kind of TV another address for one command (`RIMOKON_LG_HOST`, ...), and what it says: a new kind's goes in that table |
| `shared/connect`, `shared/previous`, `shared/image` | staggered connect, the "what was on before" store, screenshots |
| `shared/youtube` | pasted YouTube links (`ParseID`, `Start`), the `yt-dlp` search, and YouTube's lounge: `PlayOn(link, ...)` tells the app what to play, until it says it plays, and `Link.Plays` asks it whether it has a video on (LG); `PlayOnce(screen, vid)` tells it once (Google Cast). Finding the screen id is the driver's (LG: DIAL; Google Cast: MDX) |
| `shared/urlopen` | HTTP with the error words that scripts read (`HTTP Error 404: Not Found`, `<urlopen error ...>`), a timeout for each operation, and never the link in an error (`Scrub`). It follows redirects, but doesn't send a POST again on a 307 or 308, and a request with a query, a body or a header of its own never goes to another scheme, host or port |
| `shared/castv2`, `castv2/casttest` | a Google Cast sender: TLS to port 8009, `CastMessage` by hand, heartbeat, virtual connections, request ids, the receiver, media and YouTube MDX namespaces, and eureka_info's name and model; and a fake device for tests |
| `shared/runtime` | `Dir(name)`: a private folder for sockets and locks (`$XDG_RUNTIME_DIR/<name>`, else in the user's own temporary folder on a Mac and `/tmp/<name>-<uid>` elsewhere, with its owner and permissions checked); `Lock(path, wait)` (`LockContext` to give up with a ctx): an `flock` on a file, so that one process at a time has what it stands for, `ErrBusy` once `wait` has passed |
| `shared/adb` | an ADB client, so that no `adb` program is needed: `Dial` connects with a key of ours and can have the device ask at its screen, `Shell` runs a line that a press or typed text is for, `Ask` any other, `Exec` gives a program's bytes. Each way that it can go wrong is an error of its own (`ErrOff`, `ErrNotAllowed`, `ErrUnanswered`, ...) |
| `shared/androidshell`, `shared/androidkeys` | what a TV made of Android is asked in its shell, and how the answers are read, for Android TV's network debugging and Fire TV: apps, what plays and seeking (`Player`, `Watch`), typing, pictures, links, the touchpad as arrows (`Pad`); and the numbers of Android's keys by name |
| `shared/pbwire` | the protobuf wire format, by hand: `Append*` for fields (the `3` forms leave a proto3 zero value out), `Parse` into fields, and `AppendFrame`/`ReadFrame` for varint-framed messages on a stream. Write fields in the order the `.proto` numbers them and the bytes match protobuf's own; hold them to golden bytes from the reference library |
| `shared/rimokonlog` | `LogSafe(component, level, safe, message)`: our own words in `safe`, anything from the TV or the network in `message` (redacted) |

## 2. The interfaces

`Driver` (`Info`, `Connect`) and `Session` (status, power, volume, keys, apps, inputs, `Close`) are required.

Report failures with the typed errors. `cli` turns them into words and exit codes in one place (`report` in `internal/cli/commands.go`), so a driver never prints:

- **`ErrUnsupported`**: the kind of TV can't do this at all (Samsung can't list its inputs). Return `device.Unsupported("list its inputs")`, from any method, `Connect` included. `rimokon` says `rimokon: the <tv> (<kind>) can't list its inputs`, exit 2, the same line for every kind. A kind with no apps, inputs or keys at all can embed `device.NoApps`, `device.NoInputs` or `device.NoKeys` in its session instead of writing those methods (CEC, Chromecast and DLNA do); a method the driver defines itself wins.
- **`ErrCantDo`**: the TV can't do it now, for a reason the user can fix (no MAC address saved yet, no media control by that name). Said as you word it, exit 1.
- **`ErrSaid`**: the driver has said it all on its output (`rimokon tv adb status` when it isn't set up): exit 1, nothing more printed.
- **`ErrOff`, `ErrUnreachable`, `ErrNoAnswer`, `ErrRefused`, `ErrBadReply`, `ErrNotPaired`, `ErrBusy`**: said as you word it, exit 1. `ErrBusy` is another command using what only one can use at a time (HDMI-CEC's adapter); the pipe asks again later. A refused or unanswered request reads `rimokon: <command> failed: <why>` for some kinds (`failedAs`, section 3).
- **`ErrUnconfirmed`, `ErrSuperseded`**: `Mute` sent the change but the TV hasn't confirmed it (said, exit 0), or a later mute or unmute replaced it (said, exit 1).
- **Nobody typed it** (`pair.ByItself` on the context: the phone's page, an AI app, `rimokon mpris`, a timer, and `status --json` and `apps --json`): before a driver has the TV ask whether to pair, it looks at `pair.MayAsk(ctx)`, and returns `ErrNotPaired` when it mayn't. A key that the TV has refused (`pair.Refused`, noted beside the key for that key and address) isn't shown again then: `pair.NotPaired` says so. A TV that's silent or hangs up hasn't refused anything. What an app or a page runs again and again (`pair.IsOverAgain`: `status --json` and `apps --json`) waits a while before it shows the key to a silent TV once more (`pair.WaitForSilent`), and nothing else does. A TV that answers its status without pairing sets `Status.NotPaired` when it's known not to take keys.
- **`ErrAdapterTimeout`**: an HDMI-CEC adapter that stalled, under an `ErrNoAnswer`. **`ErrPairPromptTimeout`**: nobody answered the TV's pairing prompt; it is an `ErrNotPaired` too.

`status --json` gives the remotes the reason why a TV can't be controlled, from the error that `Connect` or `Status` returned (`internal/cli/status_reason.go`). So `ErrOff` is for a TV that says itself that it's off, `ErrUnreachable` and `ErrNoAnswer` for one that doesn't answer, `ErrNoTV` for one without an address that wasn't found, and an error that is `follow.ErrAnother` for another device at its address. Any other error is the reason `other`, and the remote then sends the user to `rimokon status`.

`cli` imports a driver only to register it (`internal/ci` checks this), so an error that a command has to know apart belongs in `device`.

Use `device.Errorf(kind, msg)` or `device.Wrap(kind, msg, err)`; `msg` is what the user reads, after `rimokon: ` and, when several TVs are set up, the TV's name. So leave the name out of it, and the TV's address too. A sentence that can't do without the name sets `Named` in its `device.Error`, and then `cli` doesn't add it. A `msg` that starts with `usage: ` is a mistake in the command, and ends with 2.

A `Status` from a TV that answers but isn't on (Samsung's standby) comes with `ErrOff`: `rimokon` prints its lines and nothing on stderr, as the power line says it.

The optional features are separate interfaces. Implement one only when the TV can do it (all are in `internal/device/device.go`):

- **On the Driver** (they work without a session):
  - `Waker`: turn on a TV that's off.
  - `PowerOff`: turn off without a session (`TurnOff(ctx) (msg, err)`). For a TV whose power key toggles: check it's on first, and say `already off` if it isn't. `rimokon off` uses it instead of `Session.Power(false)`, after `Prompter`, as for a connect.
  - `Prompter`: where pairing prompts go while connecting.
  - `AccountChooser`: a `YouTubePlayer` that answers YouTube's “Who's watching?” with the TV's `youtube_account` (LG).
  - `YouTubeFollower`: a `YouTubePlayer` whose app says which video it plays, and where (LG, Google Cast). `rimokon move` and a YouTube link cast to several TVs go by it. If the app takes a jump, the link to it is a `YouTubeSeeker`. Android TV and Fire TV say it over `Seeker` instead. For a TV with neither, the caster only asks whether it's on and which app is in front (`InventoryReader`). Set `YouTubeStarts` in its `device.Kind` when the app begins at the link's time.
  - `Talker`: a TV that can listen to what's said to this computer (Android TV), for `rimokon voice`. Its kind has `Listens` in `internal/device/registry.go`. `internal/shared/microphone` records, and nothing of the sound may get into an error, the log or a file. The remotes have a key for it where the pipe's `hold_keys` has `VOICE`.
  - `Knocker`, `DevModer`, `YouTubePlayer`, `AwaitOner`, `MessageWaker`.
  - `OwnCommander`: commands that only this kind has (HDMI-CEC's `find` and `host`, Android TV's `adb`), run by `rimokon tv <verb>` without a session. Name them in `device.Kind`'s `Commands`.
  - `Supporter`: whether the kind works on this computer at all (HDMI-CEC needs Linux). `rimokon` asks before anything else about the command, so every command but `--help` says the same.
  - `ActiveSourcer`: a TV that can only be switched to this computer (HDMI-CEC); `rimokon input` does that, without a session.
  - `AppOpener`, `AppCloser`, `AppLister`, `TextTyper`, `Seeker`: `rimokon app <words>`, `close`, `apps --all`, `type`, and `rimokon tv playing` and `seek`, for a TV that does them without a session of Rimokon's, because it finds the app before connecting, or goes over something else (Android TV's network debugging). `rimokon` checks the arguments and prints; the driver does the rest. `AppLister` returns a note when the list is only the apps Rimokon knows.
  - `Screenshotter` and `Remoter` may be on the Driver too, for the same reason: `Shot` then gives a PNG file with no pixels (`Data` alone), and `Remote` checks the terminal before it connects. `PeekChecker` says, before `rimokon peek` opens its window, that there'd be nothing to show.
  - `KeyChecker`: check every key's name before any is sent (`rimokon key up nope` sends nothing).
- **On the Session:**
  - `FallbackApps`: the apps Rimokon knows IDs for on a TV that won't list its own (`Apps` is `ErrUnsupported`): `rimokon app` with no name lists those (Samsung). `rimokon apps --all` still says the TV can't list its apps.
  - `KeyPacer`: a driver that spaces key presses itself: `rimokon key` adds no 150 ms wait of its own after each key (Samsung's keyGap).
  - `Pairer` (on the Driver): a pairing of the driver's own: `rimokon pair` runs `Pair`, which may tell the user something first, and prints the line it returns (Samsung: the TV checked over REST, the token replaced only once it lets Rimokon in). Without it, `rimokon pair` connects with `PairAgain` and says `paired.`.
  - `CodePairer` (on the Driver): pairing with a code the TV shows (Android TV): `rimokon tv pair [address]` runs `PairWithCode`, which asks for the code on `out`, reads it from `in`, and returns the line to print. Ctrl-C ends its context, and `rimokon` then ends by the signal.
  - `NoLaunchParams`: a TV that can't open an app with parameters: `rimokon app <name> --params` says so before the app is looked up, so nothing reaches the TV (Samsung).
  - `InputMenu`: a TV that can't list its inputs but has its own menu of them (Samsung's source menu): `rimokon input` with no argument opens it. On a TV that can't list its inputs, `rimokon input <n>` asks `SetInput` for an `Input` whose ID is `HDMI_<n>`.
  - `AppResolver`: find the app the user named your own way (`Resolve(ctx, words)`). For example: the TV's list, then the IDs in `shared/apps` the TV says it has, then the words as an ID. `rimokon` says "no app named" for blank words before asking it. An app it can't find is an `ErrRefused` whose message is the sentence to say. Without it, `rimokon app` matches on `Apps()`.
  - `Leveler`: a volume set a step at a time, which may stop short; `rimokon vol N` prints the level reached. A key may go further than 1: press it once and see how far, before the rest go together (`setLevel` in `androidtv`).
  - `PowerPoller`: whether the TV is on, asked quickly and often. With it, a session that isn't a `Piper` gets Rimokon's own `rimokon pipe` (`internal/cli/pipe.go`): `key NAME`, `enter` and `wake` in; `{"power": "Active"|"Standby"}` when it changes, and `{"ready": true, "keyboard": false}`, out. The ready line adds `"info": false` for an `InfoKeyer` whose TV doesn't act on INFO. It adds `"hold_keys": ["UP", ...]` for a `LongPresser`, and then takes `hold NAME` and `release NAME`. LG keeps its own `Piper` until its pointer and keyboard move onto `Events`, `Pointer` and `Typer`.
  - `InfoKeyer`: whether the TV acts on Rimokon's INFO key, the remotes' ⓘ. `InfoKey() == false` (HDMI-CEC: no TV is documented to act on DISPLAY_INFORMATION) has Rimokon's pipe say `"info": false`, and the remotes grey their ⓘ. INFO is still sent when asked for.
  - `LongPresser`: a session that keeps a key down on its TV until the remote lets it go (`KeyDown`), so that the TV repeats it by itself. Its `LongPressKeys` are the arrows and the keys with a long press, and never the volume's, whose steps the volume limits look at one by one. What `KeyDown` returns has an `Up`, which must let the key go however the remote ended, also once its context is done, and a `Lost`, which closes when the connection ends. Samsung lets go on a new connection then, and if that fails too, before anything else that's sent to the TV.
  - `Idler`: a session that holds what other commands need (HDMI-CEC's adapter): Rimokon's pipe calls `Release` once it hasn't used it for `IdleAfter`, and the session's next call takes it again.
  - A remote's key must never reach the TV late (`Remoter`, `Piper`, and `Key` under Rimokon's own pipe). The press comes in the context: call `keypress.Go(ctx)` just before the key goes to the TV, after every wait (for a connection, an answer, a lock), and send nothing when it returns an error. Don't ask it before a key's release or for text: those always go. Connecting is wrapped in `keypress.Opening(ctx)`, also where a driver connects only when a key needs it: a key pressed before it's done gets 3 s, not 1. A single command's key has no press, so `Go` lets it through. `rimokon web` sends a press through the pipe with a number and its age (`@7:850 key UP`), and the pipe answers `{"id": 7, "sent": true}` only once the TV's system has it (`keypress.Line`): a `Piper` calls `line.Answer(ctx, err, links...)` after each line. For a kind without a pipe, and for volume, mute and play/pause, it runs a command, which has the press in its context too: it's cancelled after 3 s unless `Go` let the key through, so `Key`, `Media` and `SetVolume` must heed the context and return an error when a press didn't arrive (`keypress.Arrived`, or the `Link`'s). The remotes of a new kind go into `internal/contract/latekeys`, whose tests hold the simulated TV behind a `simkit.Gate`.
  - Over the network, ask the connection's `keypress.Link` instead (`link.Send(ctx, write)`, around the write itself), for text too. The system keeps what it couldn't deliver and sends it once the network is back, so a Link has it end the connection when a key goes unacknowledged for a second, or text for 10. Make it with the connection (`keypress.NewLink`), and call `End` when reading fails, before the connection is closed. If the remote ends with its connection, wrap the error in `keypress.Ended`, which says when text was lost. Add the kind to `internal/drivers/lostnet`. On a Mac its tests need `RIMOKON_TEST_PF=1` and `sudo` without a password, as they have the packet filter drop what goes between their own connections; only CI does that, on a hosted runner. A TV's system acknowledges a key also while its programs hang. So ask a TV that has said nothing for a quarter of a second whether it's there, and have the press wait for its answer, before `Go` (`ready` in `lg`, `answers` in `samsung`, `Answers` in `shared/adb`). An Android TV can't be asked: Google's remote service ends the connection then (measured with Google's emulator on 2 January 2027).
  - A key that has a connection of its own (each of a Roku's requests) asks `keypress.Once(ctx, conn)` once that's open. A program of Rimokon's that holds the connection (HDMI-CEC's `cec-client`) gets a key inside `keypress.Give(ctx, give, stop)`: one that hangs would press the key whenever it goes on, so `stop` has to end it. What must follow a key that went, like its release, goes with `keypress.Follows(ctx)`, however late it is. A press that's several keys (volume up within a limit goes a step down and back up first) calls `keypress.Underway(ctx)` when the TV has done the first one: that it took its time doesn't make the press late. An `Idler` also says whether another command's press waits for what it holds (`Wanted`): the pipe lets go of it at once then.
  - `BluetoothPlayer`: a TV that plays this computer's sound over Bluetooth while it shows a screen of its own for that (LG's Sound Share). Name that screen in its kind's `BluetoothScreen`. `rimokon cast --audio desktop --bluetooth` opens it, asks the TV what it's called over Bluetooth, and goes back at the end to what was on. The rest is the same for every device (`internal/bluetooth`).
  - `AppLabeler`, `Recaller`, `Remoter`, `Piper`, `Notifier`, `Opener`, `Typer`, `Keyboarder`, `GridTyper`, `MediaKeys`, `Screenshotter`, `Pointer`, `Events`, `YouTubeSearcher`.

`Status.Name` is the TV's own name and model, printed as the `tv:` line. Leave it `""` for a TV that doesn't say (LG).

Keep a session **lazy** when connecting can show a prompt on the TV. `Status`, volume and power should never make a pairing prompt appear.

## 3. The words

What went wrong is said as `rimokon: <sentence>`, whatever the kind, or as `rimokon: bedroom: <sentence>` when several TVs are set up. `cli` adds what stands before the sentence. A driver with a pipe of its own writes that itself, with `naming.Front(called, "pipe", command)`: `called` is `Called` in its `device.Config`, the name or nothing. `TestMessagesBeginInOneForm` in `internal/ci` checks the form. The exit code is the same for every kind too (`internal/shared/exitcode`): 0 done, 1 tried and failed, 2 a mistake in the command, or something that kind of TV can't do at all.

What a kind can't do is refused before anything is asked of the TV: `rimokon: the desk (cec) can't open apps`. `abilities` in `internal/cli/can.go` reads that from `device.Kind`, so leave out there what your TVs can't do, and write no check of your own.

The few words that do differ are in `wordings` in `internal/cli/wording.go`:

```go
"samsung": {help: commandlist.Text(samsungHelp), usages: map[string]string{
    "key":   "key UP|DOWN|ENTER|RETURN|HOME|... (several allowed)",
    "input": "input [N]   (N = HDMI number)",
}},
```

- `help` is what `rimokon tv --help` prints, and `rimokon tv` alone. Without it, that's the LG's. Its lines that start with `= ` aren't printed: they name the commands for the shells' completions (`internal/commandlist`).
- `usages` holds only the usage lines that differ from the shared ones (`usages` in `wording.go`).
- `failedAs: true` is for a driver that passes on the TV's own words: a request that was refused or not answered reads `rimokon: <command> failed: <why>` (LG, Roku). With `false`, the driver's error is the whole sentence (Samsung). Word your errors to match.

A kind with no entry gets `failedAs: true` and the shared usage lines.

A kind whose session holds a process or a device (HDMI-CEC's `cec-client`) says `NoNetwork` in `device.Kind`: its commands then run until SIGINT, SIGTERM, SIGHUP or SIGPIPE, the session's calls must give up when ctx is done, and `Close` must stop what it holds.

## 3a. Speakers

A speaker (Sonos, HEOS, MusicCast) isn't a TV: `rimokon` asks it its volume, sets it, mutes it, and asks what it plays. So it has its own small interface and registry in `device` (`speaker.go`), not a `Driver` and a `Session`:

```go
func init() {
	device.RegisterSpeaker("sonos", device.SpeakerKind{New: New, Port: defaultPort, ID: ID, Search: Search, Transport: true})
}

func New(c device.SpeakerConfig) (device.Speaker, error) { ... } // c: kind, host and fields from [speaker.<name>]
```

- `ID` asks the speaker at an address for the id it keeps for good, and `Search` is the UPnP device type it answers to: with both, `shared/follow` finds it again after its address changed. A speaker that gives no such id has `Knock` in place of `ID`: whether it takes a connection, made as its commands make theirs. It's then known by its MAC address alone. Leave all three out for a speaker that shouldn't be followed.
- `Speaker`: `Info`, `Volume`, `SetVolume` (a level, or `Step` in **points** of volume: `cli` passes ±5 for `vol up|down`, where a TV's step is one key press), `Mute` and `Status` (volume, mute and playback, any part of which may be missing). Each call is a request of its own; there's no session.
- A Denon/Marantz `denon-avr` reports `ReceiverStatus` with native dB, minimum, power, input and sound mode. Its optional `ReceiverSpeaker` exposes explicit dB control. The `Speaker` percentage methods refuse percentage writes for this kind. `ReceiverLinkPower` may run only for an exact configured TV link with explicit power opt-in. Linked wake may select its configured input. One-shot IP Control cannot establish receiver continuity, so TV off leaves the receiver alone and no durable power claim is recorded.
- Optional: `SpeakerReader` (the mute, and what plays, each asked alone), which every kind has for direct speaker commands, and `SonosCommander` (that and `rimokon sonos`'s own `relative_volume`).
- Errors are `*device.Error` whose `Msg` is the whole sentence, said after `rimokon: ` and, when several speakers are set up, the speaker's name. The speaker's address isn't in it. That sentence may quote the speaker, so it goes to stderr only. The log gets Rimokon's own words from the error's kind: `ErrNoAnswer` (no reply), `ErrRefused` (the speaker said no), `ErrBadReply` (it answered without what was asked), `ErrCantDo` (it can't be used as it's set up).
- A setup the driver can't use at all (a bad `port=` or `pid=`) is `New`'s error, a plain sentence: `cli` says it after checking the volume asked for, and exits 2. What's found out only when it's used (a bad address or `zone=`) is an `ErrCantDo` from the methods, exit 1.
- What the drivers share is in `drivers/speaker`: an HTTP transport that goes to the speaker and nowhere else, the address and `port=` checks, `Printable` (a speaker's text on its way to the terminal), and the system's reason for a failed connection (`Why`). Their tests start from `speaker/speakertest` (a scratch home, and a dial held to loopback).
- HEOS (`drivers/heos`) is a line of text a command over TCP 1255; MusicCast (`drivers/musiccast`) is JSON over HTTP. Both hold a whole command to 4 s, connecting and every request included, and a reply to 256 KiB. An error never holds Go's own text for a reply it couldn't read, which quotes the speaker.
- The Sonos driver uses no HTTP proxy from the environment and follows no redirect: a 3xx is a refusal like any other status that isn't 2xx. A number in a reply may have the digits of any script; one past Go's `int`, or with a character like `²`, is a clean error. Its error words are kept for scripts that read them, but for the speaker's address, which no message says: a failure while connecting or sending stands in `<urlopen error ...>`, one while waiting for the reply doesn't, and `soap.go` tells them apart with an `httptrace` hook.
- A speaker needs no TV: `rimokon vol`, `mute` and `unmute` with a speaker go to it whatever the TV (`internal/cli/dispatch.go`), and so does `rimokon sonos`. `rimokon status` asks the speaker while it asks the TV; a speaker that fails is a `?` in its line (`reachable: false` in the JSON) and a DEBUG line in the log, never an error. Everything else is the TV's, whatever speaker is linked.

A new kind comes with its Go simulator under `internal/sim` and contract coverage in `internal/contract/speakers`.

## 4. The contract tests

A contract test runs the real `rimokon`, in a scratch home whose TV is a simulator, and checks stdout, stderr, the exit code and what the TV got, byte for byte. It takes two pieces:

- **The simulator**, `internal/sim/<kind>`: a pretend TV for the driver to talk to, with `Start(Options)`. It satisfies `contract.Simulator`, so every kind's is asked and changed the same way: `GET /_sim/state` is what it shows and what it was sent, and `POST /_sim/set` changes it, the ways a TV goes wrong included. `internal/sim/atvremote` is one. (HDMI-CEC has no TV to talk to: `internal/sim/cecclient` stands in for the program the driver runs.)
- **The suite**, `internal/contract/<kind>`. It starts as one file:

```go
//go:build linux || darwin

package roku

import (
	"testing"

	"github.com/eyadsibai/rimokon/core/internal/contract"
	rokusim "github.com/eyadsibai/rimokon/core/internal/sim/roku"
)

func TestMain(m *testing.M) { contract.Main(m, nil) }

// newTV is a home whose only TV is a simulator of its own.
func newTV(t *testing.T) (*contract.Home, *contract.Sim) {
	t.Helper()
	t.Parallel() // nothing is shared, so the tests run side by side
	sim := contract.NewSim(t, func() (contract.Simulator, error) {
		return rokusim.Start(rokusim.Options{Host: contract.Loopback(t, rokusim.Ports...)})
	})
	h := contract.New(t)
	h.ConfigTOML("default = 'den'\n[tv.den]\nkind = 'roku'\nhost = '" + sim.Host() + "'\n")
	return h, sim
}

func TestMute_TellsTheTV(t *testing.T) {
	h, sim := newTV(t)
	h.Rimokon("mute").Want(0, "", "")
	var tv struct{ Muted bool } // only the fields this test looks at
	if sim.State(&tv); !tv.Muted {
		t.Error("the TV isn't muted")
	}
}

func TestStatus_ATVThatRefuses(t *testing.T) {
	h, sim := newTV(t)
	sim.Set(map[string]any{"refuse": true})
	h.Rimokon("status").Want(1, "", "rimokon: the TV said no\n")
}
```

The rest of what a test needs:

| For | Use |
|---|---|
| another environment, or something to read on stdin | `h.With("NAME=value").Rimokon(...)`, `h.Input("text\n").Rimokon(...)` |
| text that isn't the same everywhere | `WantMatch(code, outPattern, errPattern)`; a pattern is for the whole text |
| long output | `Golden(t, "help.txt")`, from the suite's `testdata` |
| a second simulator in one test, at an address of its own or on a TV's own ports | skip first with `if contract.OneLoopback() { t.Skip(contract.TwoSimulators) }`: macOS has only 127.0.0.1, and the second would wait for the first's turn forever (the harness fails it at once). `RIMOKON_TEST_ONE_LOOPBACK=1 go test ...` checks this on Linux |
| `rimokon pipe`, or a command to interrupt | `p := h.Start("pipe")`, then `p.Write`, `p.Out`, `p.Signal`, `p.CtrlC`, `p.Wait` |
| output nobody reads, as after `\| head -1` | `h.Unread("status")`, a `Process` as `Start`'s |
| `rimokon remote` | `tm := h.Terminal("remote")`, then `tm.WaitFor`, `tm.WaitRaw`, `tm.Type`, `tm.WantEnd` (the exit code, and the terminal's settings put back) |
| something that takes a moment | `h.Until("the TV to be off", func() bool { ... })`, never a sleep; `h.Within(10*time.Second, ...)` where how soon matters |
| another program `rimokon` runs | `h.Stub(name, script)`; or one in Go, which `Main` is given and `h.Install(name)` puts on the `PATH` (the CEC suite's `cec-client`) |

When a suite's tests say the same few things about the TV, give them a `home` type of their own with those checks (`wantSent`, `wantUntouched`), as [internal/contract/cec](internal/contract/cec/cec_test.go) does. Name a test for what it shows: `TestVolume_StopsOncePastIt`. One that holds `rimokon` to something it shouldn't do, until that's fixed, has Today in its name and says what should happen.

Run them as CI does, where what a test lacks fails it rather than skips it:

```sh
RIMOKON_CONTRACT_STRICT=1 go test -race ./internal/contract/...
```

To see that a suite would catch a mistake, make one: change a line of the driver and run it. A change that nothing catches is a test to write.

### A new device contract

Add a sealed Go contract suite under `core/internal/contract/<kind>` using a simulator or local stand-in. Test the real `rimokon` CLI, including output, exit status, device requests, pairing and refusal cases. Set `RIMOKON_BIN` to the absolute path of a packaged executable when checking an artifact; use `-count=1`. Give your kind a row in `internal/contract/refusals/which_device_test.go` too: what it says when it doesn't answer, when a word is wrong, and when it can't do something. Keep historical fixture expectations stable and use Go tests for new Go behavior.

## 5. Hermetic tests (strict)

A Go test once woke a real TV through the real config, so these rules are not optional:

- **Every Go test package that can read settings has a `TestMain`** that points `HOME` and every `XDG_*` at a temporary folder. It also sets `RIMOKON_TV=""`, your kind's own variable (`config.AddressVariable`) to `""`, and `RIMOKON_NO_DISCOVERY=1`. Copy `internal/drivers/lg/main_test.go`.
- **Nothing leaves loopback.**
  - Fakes are `httptest` servers or `ws/wstest` on `127.0.0.1`, or a `127.x.y.z` address of the test's own (Linux only; skip elsewhere).
  - `discover.Off()` is on in test binaries, but it only stops searches and broadcasts (section 1): a unicast connection in a test must go to a fake on loopback.
  - `wol.Send` only reaches loopback there; set `RIMOKON_TEST_NO_WOL=1` to build the packet and send nothing.
  - In a test of something else, a slow computer mustn't make a key too old to send: set `RIMOKON_TEST_KEY_WAIT=3600` (the contract homes do). With `0`, every key is too old.
  - A real broadcast runs only inside `scripts/tv-emulator run` or the sealed network ([native lab checks](internal/contract/labcheck_test.go)).
- **No secrets in output.** Never put a token, key, MAC, link or a TV's raw reply in an error or a log message, nor the device's address in an error. Build errors from your own words plus the net/TLS error. Give TV replies to `rimokonlog` only as its redacted `message`. Add a Go contract case to the relevant suite under `internal/contract` that fails if any of them shows up.
- **Never against a real TV.** The simulators are the target. Checks on a real TV are deliberate and done by hand, never by a test.
- `go test -race ./...`, `gofmt -l .` (empty) and `go vet ./...` must pass.

## 6. One PR per part

Add a kind in parts that can each be merged:

1. the simulator and the contract tests;
2. shared groundwork;
3. the core commands;
4. the rest.

Each PR updates the docs it affects (README, `skills/rimokon`, `docs/`, the site).
