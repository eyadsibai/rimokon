# Native directed acceptance tests

The test-only `rimokon-e2e-real` executable is built explicitly with
`-tags rimokon_e2e_real`. From the `core` directory, build it with
`go build -tags rimokon_e2e_real -o /path/to/rimokon-e2e-real ./cmd/rimokon-e2e-real`.
It is separate from the shipped Rimokon program.

Run hardware journeys only after authorizing the specific device and
operations. Set `RIMOKON_E2E_REAL=1` and `RIMOKON_E2E_BIN` to the absolute path of
the staged native Rimokon artifact. `RIMOKON_E2E_HOST` selects the LG by the literal
unicast address saved for it; unset, the run tests the first LG in the config,
as Rimokon lists it, and says so before the first journey. The first LG must then
have a literal unicast address (and an IPv4 one with `RIMOKON_E2E_WOL=1`). The runner refuses hardware journeys in CI or a
simulator namespace. It copies only the selected profile and pairing key
into a private scratch, saves and reads back the device state, and attempts
restoration after each journey and after signals. After a journey that fails it
prints what `daemon.log` and `rimokon.log` have had since that journey began, with what
the TV answered (the casters run with `RIMOKON_CAST_DEBUG=1`). Keep it with
`2>real.log`. None of it gives an IPv4 address, a MAC or the TV's address.

| Mode | Additional environment flags |
| --- | --- |
| Directed LG, 22 journeys | `RIMOKON_E2E_WOL=1` (IPv4 and saved unicast MAC required) |
| Directed Sonos, 8 journeys | `RIMOKON_E2E_SPEAKER=<saved Sonos name>` with an already-on LG |
| Generic LG, 49 journeys | `RIMOKON_E2E_GENERIC=1`; LG must already be on if WOL is not authorized |

The generic mode retains the simulator-only skips and additionally supports
separately authorized journeys. Each requires its own flag:

- `RIMOKON_E2E_SCREENSHOT=1` saves PNG screenshots exclusively inside the scratch:
  the `screenshot` journey, a screenshot of the Arabic notice, one before and
  one after `tv key RIGHT RIGHT` (the runner says whether the screen changed;
  it isn't a pass condition; `tv key LEFT LEFT` follows however that goes), and `peek_then_ctrl_c`. That journey runs
  `rimokon peek 1` with a stand-in `mpv` from the scratch tools, which shows
  nothing and counts the frames Rimokon gives it, then sends Ctrl-C (SIGINT) to
  Rimokon's process group and requires Rimokon to end by that signal.
- `RIMOKON_E2E_SHOTS=<absolute folder>`, with `RIMOKON_E2E_SCREENSHOT=1`, keeps a
  copy of the screenshots that a person has to look at: of each message and each page
  below, 7 s after it's shown, as an LG's player has its own bar over it for the first
  5 s or so. The names begin with the time of the run, and nothing is overwritten.
- `RIMOKON_E2E_PUBLIC_YOUTUBE=1` authorizes the public video via DIAL and
  YouTube's servers: `rimokon youtube <id>`, then `tv pause` and `tv play` with
  YouTube still on screen (LG status has no playback state to check), then
  `tv close youtube`, back to the app before; then `tv youtube <id>` and
  `tv close youtube` again, without pause or play this time. It also
  authorizes `cast_a_public_link_to_the_end`, which casts the same short
  video through yt-dlp and waits for it to finish by itself (cast status
  `idle`, "Finished"; stopped on the TV before its end fails) and for the
  earlier app to come back.
- `RIMOKON_E2E_4K=1`, with `RIMOKON_E2E_PUBLIC_YOUTUBE=1`, authorizes
  `cast_a_converted_4k60_link`: a public 4K60 YouTube video that Rimokon
  converts. It must reach playing within 3 minutes as a conversion (cast
  status mode `stream`), and its position must follow the clock (#606). This loads this computer heavily.
- `RIMOKON_E2E_DEVMODE=1` authorizes a read-only Developer Mode session check.
  It copies the saved token into scratch if present. The old opt-out
  `RIMOKON_E2E_SKIP_DEVMODE=1` suppresses this case.

Six more run only when `RIMOKON_E2E_RUN` names them, as `RIMOKON_E2E_RUN=timing`
does: `timing_of_starts`, `timing_of_pauses`, `timing_of_quick_pauses`,
`timing_of_seeks`, `timing_of_seeks_then_pauses` and
`timing_of_jumps_while_paused`, about 12 minutes in all (1 to 4 each). They check `cast status` against the TV's own
clock (#666). Each casts a silent 200-second clip, and asks Rimokon and the TV's
DLNA player where it is four times a second as it:

- starts five times in a row, each with a new caster, and once more over each as
  it plays: ten loads. Each line gives the seconds until status says playing and
  until the TV's clock moves, the TV's answer to Play and when it came, and what the
  TV said it was doing, in turn (#770). A load is watched until the TV has answered
  Play, for up to 75 s. For one that never plays, the line also says how long the TV
  had stood at `STOPPED` or `NO_MEDIA_PRESENT` when Rimokon gave up, at 60 s: that tells
  whether sending Play once more could help.
- pauses ten times in normal play. Status may move on once in a pause, by a
  second and within 2 s; it never goes back, and ends on the TV's second or the
  one after.
- pauses, resumes and pauses again within 4 s, three times. The same, but the
  step may take 6 s.
- seeks ten times, five forward and five back, then runs `cast prev`. Status
  never goes back, and shows no second for over 1.9 s (or the TV's own longest).
  Once the TV plays past the target, status is within a second of it. One sample
  may be two off, or more of them for half a second in all. The clip has a keyframe
  every 10 s, and two targets, 35 and 117, are between them: a TV may land on the
  one before. Status then has to go there, once, within 2.5 s of the TV saying so.
- seeks four times, each with a pause 1 to 2 s later and a resume 3 s after that.
  Status never goes back, and follows the resumed TV as it does after a seek. An
  LG that starts 0.8 s late both times takes it back by two seconds, once: a
  known limit of #730, not a new fault.
- jumps four times while paused: 6 s and 1 s after `cast pause`, and the same after
  the PAUSE key of the TV's own remote. Each line says whether the TV took the jump,
  where it then was and where it played on from (#782). When it refuses one, it's
  asked once more, not through Rimokon, and the line has its own answer, such as
  `HTTP 500, UPnP error 701`. A refusal isn't `WRONG`; Rimokon saying otherwise than what
  the TV did is, and so is a TV the key didn't pause.

Every sample goes to standard error as
`e2e: sample <seconds> <rimokon or tv> <state> <second> <seconds to answer>`, then a
line for each action, `ok` or `WRONG`. A pause nobody asked Rimokon for, from the TV's
own remote say, gets a line too. The TV has two answers, `0.12+0.03`: its
state, then its position. The samples begin with the load, once a second until it
plays; until then `app` lines have the app on screen and the TV's power.

Another runs only when `RIMOKON_E2E_RUN` names it: `key_answers`, half a minute. A
remote asks an LG whether it's there before a key, and drops the key without an answer
within a second (#760). It presses RIGHT and LEFT 20 times each, one every half second, and
gives how soon the TV answered. It fails if an answer took over a second.

`speed` runs only when `RIMOKON_E2E_RUN` names it too, and takes less than a minute on a simulator. It times
`rimokon vol down` and `vol up` in turn, `rimokon status` and `rimokon status --json`, 40
runs of each after two that don't count, and prints the median and the 90th percentile of
each. The clock starts just before the command does. For the volume it stops when the TV
tells an open `rimokon tv pipe` its new level, and for the others when the command has
ended. The volume goes one step down and then back up, so it's never louder than it was.
It skips if the TV is off, muted or at volume 0. No time is too long for it: it fails only
if a command fails, or if the TV hasn't said its new volume after 10 s.
[The times on simulated TVs](../../../docs/performance.md) are taken the same way, but there
the clock for the volume stops as soon as the TV has the new level.

Seven more run only when `RIMOKON_E2E_RUN` names them, and are what v0.14.0 still
needs from a real LG. None plays a sound, raises the volume or wakes the TV. The run prints
how long it expects them to take, and how long each took:

- `message_full_screen` shows an English and an Arabic message for 9 s each, and ends
  each with `message --clear`. The app from before has to be back after each.
- `message_over_a_film` plays a silent film with a keyframe every second. A message
  without `--over` has to be refused with the film going on. One with it has to end, and
  the film to play on within 2 s of where it was, by the TV's own clock.
- `present_pages` draws an upright photo that lies on its side with an EXIF note, a wide
  one, a PNG and a PDF of two pages. It presents them, goes `next`, `next` and `prev`, and
  ends with `stop`. It needs `pdfinfo` and `pdftoppm`.
- `cast_sound_only` casts a silent AIFF, MP3 and FLAC with `--audio`. The AIFF is converted
  for every TV, and the FLAC for one that doesn't list it. The TV's clock and cast status
  both have to count up 3 s in each, the queue goes on by itself after the AIFF,
  `cast next` goes to the FLAC, and `cast stop` brings back the app from before.
- `whose_video` answers the six questions of #824. Twice a second it asks the TV what
  `GetMediaInfo` and `GetPositionInfo` name, as it casts a file, a converted one, one
  that's stopped a second later, and a queue whose first video ends by itself. Each change
  gets a line, with `HOST` for an address and `<16 characters>` for the part that only our
  own have; the `CASE:` lines say which of the cases it was. It fails if the TV names our
  video by an address without those characters, if a stopped video plays on, or if the
  queue doesn't go on. An empty address or no answer isn't a failure.
  - Question 5 opens the Web Browser over a film, for 30 s, and reads the app in front,
    too. After 10 s comes `cast quit`. If the TV still names our film then, the check sends
    it the stop that a cast sends when it ends sooner. It fails if the other app goes off
    the screen after either. With `RIMOKON_E2E_PUBLIC_YOUTUBE=1` the app is YouTube, which
    plays the public video.
  - Question 6 sends the TV the film once more, as another program would, from port 8766 of
    this computer. It fails if that one doesn't go on after `cast quit`. If the TV never
    fetches it, a `CASE:` line says that a firewall has to let it in.
- `status_after_resume` pauses a cast for 10 s and resumes it. From 2 s after that, cast
  status has to say playing, within 2 s of the TV's own clock (#782).
- `activity_plan_and_start` saves an activity in the scratch that mutes the TV and opens
  its Web Browser. `--plan` mustn't change anything, and `activity stop` has to put both
  back. While it runs, the scratch profile has the TV's saved MAC: without it Rimokon would save
  the MAC as it connects, and an activity takes that for a change of the TV. `on` and `off`
  stay refused. It skips if the Web Browser is on screen already, or no MAC is saved.

A cast has 75 s to play, as Rimokon's own error comes at 60 s: without that error, the
TV didn't answer in time. If anything fails or is `WRONG`, and after each of the five
starts, the TV's power and app follow, and what the two logs have had since the load.

`RIMOKON_E2E_RUN=starts_after_on` with `RIMOKON_E2E_WOL=1` turns the TV off and on five
times, a minute off each time, and casts the same clip 0, 2, 4, 6 and 9 s after the TV
says it's on, each with a new caster (#690). It takes about 10 minutes. Each line gives
what cast status said and when, until it played, and why the video was sent twice if it
was. A cast that says it's waking the TV is `WRONG`. No other name runs it: `timing` doesn't.

Without `RIMOKON_E2E_WOL=1`, the generic runner refuses power cycles and removes
the saved MAC from its scratch profile. Rimokon learns the MAC again from the
neighbour table on each connection and saves it, so before each command the
runner takes a learned MAC back out of the scratch profile; if it isn't the
MAC the real profile had, the address now answers as another TV, and the
run stops there: no next journey, and no command at all to that address,
restoration included (only `cast quit`, to the run's own caster). The
runner says it didn't put the TV back. The optional `RIMOKON_E2E_LATE_BOOT` sets a positive late-boot restoration wait in seconds (default 60).
The Sonos journeys also refuse
power cycles, limit speaker volume movements to two points and restore
volume and mute; playback-changing cases skip. The runner verifies
cleanup of detached scratch processes on Linux. On Darwin it can stop
registered process groups, but cannot verify independently detached
descendants through the Linux HOME process scan.

## Results and failures

Each journey prints `RUN <name>`, then `PASS`, `FAIL` or `SKIP <reason>`. A
failed journey's error goes to standard error, the runner restores the device
and goes on with the next journey. The run stops at once only when it can't
check or restore the device after a journey (the TV stopped answering, or a
restoration step failed); the summary then counts the journeys not run. At the
end it prints

```text
summary: 25 passed, 1 failed, 3 skipped
failed: cast_right_after_wake_on_lan
```

and exits 1 if any journey failed, 0 otherwise.

`RIMOKON_E2E_RUN=<Go regexp>` runs only the journeys whose names it matches, as
`go test -run` does: `RIMOKON_E2E_RUN='cast|^notify'`. The runner refuses a
pattern that doesn't compile or matches none of the mode's journeys before it
contacts the device, and the summary says how many it chose. The real-TV mode
check always runs first.

## Journeys

In order, so that each one starts from the state the last restored: volume,
mute, `sleep_timer_set_and_cancel` (the old no-timer check, then on Linux
`tv off --in 2m`, `status` showing about 120 s left, and `tv off --cancel`;
a generic run sets that timer only when it may wake the TV, with
`RIMOKON_E2E_WOL=1` and the MAC saved, as a run that stalled before
cancelling it would leave the TV off),
apps, inputs (switched by number, then by the id as typed, `hdmi_2`),
`key_presses`, the terminal remote, `notify` and
`notify_in_arabic`, `-t` and `rimokon use`, `rimokon web`'s `/tvs`,
`youtube_search_on_tv`, `private_input_stays_out_of_the_log`, the casts, then
power off and Wake-on-LAN, `sound_right_after_wake_on_lan`, and
`cast_right_after_wake_on_lan` last. The ordinary cast journeys run before
the power journeys; the final cast explicitly exercises renderer readiness
after a wake.

- The YouTube journeys must start somewhere they can come back to. When
  YouTube is already on screen, they first open the Web Browser
  (`tv app com.webos.app.browser`) and close it again however the journey
  ends; if it doesn't open, the journey skips.
- `private_input_stays_out_of_the_log` gives `youtube search --on-tv --stdin`
  a random word on standard input, checks the results are on the TV, closes
  YouTube, and requires the scratch `rimokon.log` to exist and have no line with
  that word. The search goes into the TV's YouTube history. `type --stdin` is
  not run: it types into whatever text field is open on the TV.
- `cast_a_file_and_stop` casts a 75-second clip from the scratch `Videos`,
  requires `cast status` to reach playing, keep the file in its queue, and its
  position to follow the clock over 10 s, within 3 s, once it first moves (it may stand for up to
  15 s first, the same #606 standstill, which this journey allows). Cast status runs on for up to
  5 s from the TV's last answer while the TV is slow to answer again, so a shorter span could
  pass a TV that has stopped (#629); then after each of `seek 30`, `seek +10` and
  `seek -5`, the first `cast status` that plays, within 5 s, must read from
  the target less 1 s to the target plus the time since the position was read
  before the seek plus 3 s. The caster shows the landing at once, and goes on
  from it for the 4 s it doesn't believe the TV after a seek (#645; before, it
  held the bare target, which the check also allows). Then `cast stop` must
  bring back the app from before.
- `cast_a_broadcast_and_stop` casts the 75-second clip with `--to` this TV, as
  a broadcast to one TV. `cast status` must have it alone in the group, playing
  and leading, and follow the clock as above. After `seek 30` it must read where
  it should, after `cast resync` be within 3 s of where it was, and hold its
  place for 6 s of `cast pause`. It must go on from there after `cast resume`,
  and `cast stop` must bring back the app from before.
- `cast_a_queue_next_jump_and_prev` casts two such clips, then runs `cast next`,
  `cast jump 1`, and `cast next` then at once `cast prev` (which restarts a
  video it has played 10 s of, instead of going back). After each of next,
  jump 1 and prev it reads `cast status --json` each second for 12 s, and the
  position must stay within 2 s of the TV's clock (and 1 s for whole
  seconds). It tries every move and lists the readings. The fake-device
  runs require this journey to pass; their LG loads each video as a real one
  does (#629): for a moment it still says PLAYING for the video before, then
  STOPPED, then TRANSITIONING, with slow replies, so `cast status` must say
  `starting` until the TV plays the new video. A video it has played before
  it loads as the real one did (#636): STOPPED, then PLAYING at once, its
  clock saying 0:00 for 7 s as it plays. The fakes have one clock, which
  starts 2.5 s after that PLAYING, and say where it is after the 7 s; what
  they say they have played starts that late too. `cast status` must count on
  from when that PLAYING is believed. The fakes
  know a file as played before by its name (the caster's
  `/file/<token>/<name>` address), so `jump 1`, the second `next` and `prev`
  load as played before. A conversion's address has a new `n=` for each load,
  so the fakes load every conversion as a first load: a played-before
  conversion is only checked on a real TV. After a seek as it plays (`prev`
  over 10 s into a video, say), the fakes' clock goes on from the target
  1.5 s after the seek, as the real one's did (#645). This journey's `prev`
  comes too soon for that; the LG caster contract test checks it.
- The power-off journey also requires `tv vol` to fail, while the TV doesn't
  answer, within 25 s (the LG driver waits 14 s for a connection) and with
  "Is it on? Try: rimokon on" said once: no retry loop.
- `sound_right_after_wake_on_lan` (wake required) leaves the TV off for a
  minute, runs `rimokon on` and `wait-tv 40`, then at once `vol` (at the level it
  had), `mute`, `unmute` and `status`. At most one may fail, with a one-line
  error; none may take more than 30 s; and the TV must end on, unmuted, at its
  level (#479).
- `cast_right_after_wake_on_lan` (wake required) turns the TV off, waits for
  it to be off, runs `rimokon on` and casts at once; the cast must play within
  90 s of the wake, allowing for the renderer to become available after the
  TV wakes.

## Preview

For a configuration-only preview, use `rimokon-e2e-real --dry-run-real-config`.
`RIMOKON_E2E_HOST` may be omitted to select the first saved LG as Rimokon lists it.
`RIMOKON_E2E_SPEAKER` optionally selects one saved Sonos. With no staged artifact
and no explicitly selected real run, the test executable uses its own
native profile-list commands in a private `config.toml` copy. The preview prints
the scratch profile and files copied, and the journeys the mode would run
(those `RIMOKON_E2E_RUN` chooses, when it is set), and makes no device calls.

The short guide for running this on your own TV, and the checks only a person
can make (picture and sound, the TV's prompts, the bar, the Mac app, the
wireless screen and speakers), is [Testing on a real TV](../../../docs/testing-on-a-real-tv.md).

## Another make of TV

The journeys need an LG. `rimokon-e2e-real --what-it-names <address>` takes any TV that plays
over DLNA. It asks what `whose_video` asks, and prints each change in the same way until
Ctrl-C. It needs no setting, no saved TV and no staged artifact, and sends the TV nothing
else. The guide says [what to do meanwhile](../../../docs/testing-on-a-real-tv.md#whose-video-is-on-the-tv-824).

## Native simulator suite

From the repository root, `tests/e2e/run -v` runs the native simulator
and directed fake-device suites against the built Rimokon. Set
`RIMOKON_E2E_BIN` to the absolute path to test a specific staged executable.
An unfiltered run requires the actual native LG and Sonos simulator,
in-flight signal restoration drill, directed LG, Sonos and generic PASS markers,
and the timing checks'.

These tests mostly wait, many on a video's own clock, so an unfiltered run
has them in four parts side by side, each in a private network of its own: the
timing checks (`TestTiming...`), the seven that run only by name
(`TestAsked...`), the directed ones (`TestDirected...`) and all others. With `-run`, they run in turn.

Use Linux with working unprivileged user namespaces, including a Linux
VM or container. The old simulator fallback without a private network
has been retired. The native suites prove their own loopback-only
network before running the device journeys. The launcher also requires
a private PID namespace supervisor with parent-death cleanup so its Go
build and test descendants stop if the launcher ends. Bash reaps
adopted children inside the PID namespace during each suite.

Use `tests/e2e/run -run Volume` (a Go regexp) for some of the tests. The native
simulators run in-process, so no external simulator binary resolver is
required. The full strict simulator run requires installed FFmpeg and
yt-dlp for the local file, link and web cast journeys, and poppler (`pdfinfo` and
`pdftoppm`) for `present_pages`. yt-dlp is optional
for Rimokon itself and for filtered tests that do not exercise those journeys.
The link fixture uses the installed tool and, if needed, its explicitly
resolved interpreter. A PATH-resolved env python3 shebang receives an
explicit `-B` to prevent bytecode writes, including under Python's
isolated or environment-ignoring flags. An absolute Python interpreter in a shebang (including via `env -S`)
that ignores its environment without an explicit `-B` is refused with a
tool-specific error. The fixture accepts literal `env -S` arguments and
refuses quoting, escapes, expansion, comments and env options or assignments
before the interpreter. Opaque non-Python wrappers retain their own behavior.
To exercise the actual pinned optional SoCo CLI 0.4.82 in a
local verified simulator network, supply an absolute executable path in
`RIMOKON_E2E_SOCO_CLI` and run
`tests/e2e/run -run TestOptionalActualSocoCLI`.
