# Testing Rimokon on a real TV

Most of Rimokon can be checked on your own TV by a program, `rimokon-e2e-real`. It saves the TV's state first, puts it back after each check, and says what passed. This page says how to run it, then lists what only a person can check: what you see and hear, the TV's own prompts, and the apps. Take the parts for what you have: [any TV](#by-hand), [an LG](#by-hand-on-an-lg-tv), [another make](#by-hand-on-another-make-of-tv), [speakers](#by-hand-with-speakers), [the apps on your computer](#by-hand-on-this-computer) and [a TV away from home](#a-tv-away-from-home-191).

Run these only on a TV and speakers you may change. Other people in the room will see and hear the tests.

## The automated checks

Build the runner from a source checkout. It is a test tool, not part of Rimokon:

```sh
go -C core build -tags rimokon_e2e_real -o "$HOME/rimokon-e2e-real" ./cmd/rimokon-e2e-real
```

It tests a Rimokon program you name with its full path, and it must be the program itself, not a script that starts it. Either one you built:

```sh
go -C core build -o "$HOME/rimokon-under-test" ./cmd/rimokon
RIMOKON="$HOME/rimokon-under-test"
```

or the installed one:

```sh
RIMOKON="$(readlink -f "$(command -v rimokon)")"
```

Installed with Nix, that is a wrapper script, which the runner refuses; the program is next to it:

```sh
RIMOKON="$(readlink -f "$(dirname "$RIMOKON")/../lib/rimokon/bin/rimokon")"
```

First, a dry run. It reads your config.toml, prints which TV it would test and which checks it would run, and contacts nothing:

```sh
RIMOKON_E2E_GENERIC=1 "$HOME/rimokon-e2e-real" --dry-run-real-config
```

Then the real run, with the TV on:

```sh
RIMOKON_E2E_REAL=1 RIMOKON_E2E_GENERIC=1 RIMOKON_E2E_BEAM="$RIMOKON" \
"$HOME/rimokon-e2e-real"
```

It prints `RUN`, then `PASS`, `FAIL` or `SKIP` (with the reason) for each check, and a summary at the end. After a failed check it puts the TV back and goes on with the next one. It stops early only when it can't put the TV back or the TV stops answering. It ends with 1 if any check failed.

What you can add:

| Setting | What it does |
|---|---|
| `RIMOKON_E2E_HOST=<address>` | The TV to test, by its IP address as saved in your settings. Without it, the first LG there. |
| `RIMOKON_E2E_WOL=1` | Lets it turn the TV off and wake it again (Wake-on-LAN), and set a real sleep timer. Needs the TV's MAC saved and an IPv4 address. |
| `RIMOKON_E2E_SCREENSHOT=1` | Lets it take screenshots of the TV, and run `rimokon peek`. They stay in its scratch folder, which it removes at the end. |
| `RIMOKON_E2E_SHOTS=<folder>` | Keeps the screenshots that a person has to look at, in that folder (a full path). Needs `RIMOKON_E2E_SCREENSHOT=1`. |
| `RIMOKON_E2E_NETFLIX_MOVIE` | Only with `RIMOKON_E2E_GENERIC=1` and `RIMOKON_E2E_RUN='^netflix_movie$'`. Give the public numeric ID from the chosen film's title page. It opens Netflix, may start playback and affect viewing history. Check the title **by eye** as described [below](#saved-shows-on-lg). |
| `RIMOKON_E2E_PUBLIC_YOUTUBE=1` | Lets it play a public YouTube video on the TV, and cast one. These reach YouTube over the internet, and play with sound. |
| `RIMOKON_E2E_4K=1` | Also casts a 4K60 YouTube video, which Rimokon converts. It is heavy on this computer. Needs `RIMOKON_E2E_PUBLIC_YOUTUBE=1`. |
| `RIMOKON_E2E_DEVMODE=1` | Reads LG Developer Mode's time left, without changing it. Needs the TV's Developer Mode token saved (`rimokon devmode fetch` or `rimokon devmode set`). |
| `RIMOKON_E2E_RUN=<pattern>` | Only the checks whose names match, as `go test -run` does: `RIMOKON_E2E_RUN='cast\|notify'`. The dry run lists the names. |
| `RIMOKON_E2E_SPEAKER=<name>` | Instead of the TV checks, the Sonos checks, with that saved Sonos. Use it instead of `RIMOKON_E2E_GENERIC`. Ask whoever owns the speaker first. |

The full run, everything allowed:

```sh
RIMOKON_E2E_REAL=1 RIMOKON_E2E_GENERIC=1 RIMOKON_E2E_WOL=1 \
RIMOKON_E2E_SCREENSHOT=1 RIMOKON_E2E_PUBLIC_YOUTUBE=1 RIMOKON_E2E_4K=1 RIMOKON_E2E_DEVMODE=1 \
RIMOKON_E2E_BEAM="$RIMOKON" \
"$HOME/rimokon-e2e-real"
```

Its checks: volume, mute, the sleep timer (set for 2 minutes and cancelled, only with `RIMOKON_E2E_WOL=1` and the TV's MAC saved: if the run stalled, it would turn the TV off), apps, inputs (by number and by id, such as `hdmi_2`), keys, the terminal remote, notices in English and Arabic, `-t` and `rimokon use`, `rimokon web`'s token, YouTube search on the TV, that a search given on stdin stays out of the log, casting a file (with seeking) and a link, a queue of two files (`rimokon cast next`, `jump 1` and `prev`, with `rimokon cast status` following the TV's clock), a broadcast to this one TV (`--to`, with a jump, `resync`, pause and resume), power off (with `rimokon status` and `rimokon tv vol` failing fast, and `rimokon pipe` saying off) and Wake-on-LAN, volume and mute right after a wake, a cast right after a wake, a public video (`rimokon youtube` and `rimokon tv youtube`, with pause and play), a public link cast to its end, the 4K60 conversion, screenshots, `rimokon peek` with Ctrl-C, and Developer Mode (with its token saved; without it, that check skips). [The runner's guide](../core/cmd/rimokon-e2e-real/README.md) has the details.

To check `rimokon cast status` against the TV's own clock, through starts, pauses and seeks, add `RIMOKON_E2E_RUN=timing`. It casts a silent test video for about 12 minutes, and runs only when you ask for it like this. Name one part to run just that: `timing_of_starts`, `timing_of_pauses`, `timing_of_quick_pauses`, `timing_of_seeks`, `timing_of_seeks_then_pauses` or `timing_of_jumps_while_paused` (which presses PAUSE on the TV twice). (`timing_of_seeks` alone runs that last one too.) To check casts sent just after the TV was turned on, use `RIMOKON_E2E_RUN=starts_after_on` with `RIMOKON_E2E_WOL=1`. It turns the TV off and on five times, in about 10 minutes.

For what v0.14.0 still needs from a real LG, seven more run only when you name them. All of them, in about seven minutes, with the TV on:

```sh
RIMOKON_E2E_REAL=1 RIMOKON_E2E_GENERIC=1 RIMOKON_E2E_SCREENSHOT=1 RIMOKON_E2E_SHOTS="$HOME/rimokon-shots" \
RIMOKON_E2E_RUN='^(message_full_screen|message_over_a_film|present_pages|cast_sound_only|whose_video|status_after_resume|activity_plan_and_start)$' \
RIMOKON_E2E_BEAM="$RIMOKON" \
"$HOME/rimokon-e2e-real" 2>&1 | tee "$HOME/rimokon-e2e.log"
```

| Check | Seconds | What it does |
|---|---|---|
| `message_full_screen` | 35 | Shows a message in English and one in Arabic, about 6 seconds each, and closes each with `rimokon message --clear`. The app or input from before has to come back |
| `message_over_a_film` | 40 | Asks for a message while a silent test film plays. Without `--over` it has to be refused; with it, the film has to go on within 2 seconds of the same place, by the TV's own clock |
| `present_pages` | 100 | Presents three photos and a PDF of two pages, all drawn by the check, with `next`, `prev` and `stop`, and prints the seconds for each page |
| `cast_sound_only` | 45 | Casts a silent AIFF, which is converted, an MP3 and a FLAC with `--audio`. The position has to count up in each, and the MP3 has to start by itself after the AIFF |
| `whose_video` | 140 | Prints which address the TV names for our own video as it is, converted, stopped as it starts and in a queue, and with another app or another sender's video over it (#824). Those two have to go on after `rimokon cast quit` |
| `status_after_resume` | 20 | Pauses a cast for 10 seconds. After `rimokon cast resume`, `rimokon cast status` has to say playing, at the TV's place, within 2 seconds |
| `activity_plan_and_start` | 10 | Mutes the TV and opens its Web Browser with an activity, then stops it. It never turns the TV off |

The seconds were measured on the simulator, which loads a video as slowly as a real LG did. None of them plays a sound, raises the volume or wakes a TV that's off. Afterwards, look at the ten pictures in `rimokon-shots`: the messages whole and readable, the Arabic one joined and from right to left, and each page upright, with a red band at the top, a green one at the foot, an arrow up and as many white squares as its number. The two that begin with `whose-app` show the TV's Web Browser, before and after the cast ended, with nothing over it.

In `whose_video`, this computer is the other sender, too. The TV fetches that video at port 8766 here, next to the port of Rimokon's own casts, 8765. If a firewall keeps it out, the check says so and goes on. With `RIMOKON_E2E_PUBLIC_YOUTUBE=1` the other app is YouTube with a short public video, which plays with sound.

To see how soon the TV answers before a key, add `RIMOKON_E2E_RUN=key_answers`. It presses right and left in turn for about half a minute, and also runs only when you ask for it.

To measure how fast commands are on your LG, add `RIMOKON_E2E_RUN=speed`. It took less than a minute on a simulator, and runs only when you ask for it. It prints the median and the 90th percentile of 40 runs of `rimokon vol down` and `vol up`, from the start of the command until the TV says its new volume, and of `rimokon status` and `rimokon status --json`, from start to end. The volume goes one step down and up again, and ends where it was. The TV has to be on, not muted, and at a volume of 1 or more. These times include your Wi-Fi, which the ones in [Rimokon speed and size](performance.md) don't.

The YouTube searches (`nature documentary`, and a made-up word such as `zqx123456789`) go into the TV's YouTube search history. The Arabic notice and the screenshot checks prove Rimokon sent them, not that they look right: see below.

## By hand

These need a person. For each: the command, what you should see or hear, and how to put things back. Note the volume first (`rimokon vol`) so you can set it back. If something doesn't work, `rimokon logs` says what Rimokon did, and [Troubleshooting](troubleshooting.md) has fixes.

After a change of the panel, the Remote or Cast, also run the [design acceptance checks](design/remote-controls.md#acceptance-checks). Record the device that actually responded, including which speaker changed volume.

### Picture and sound

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon cast <a video of yours>` | It plays smoothly, the whole picture fits, and the sound matches the lips | `rimokon cast stop`: the app from before comes back |
| `rimokon cast <an album of MP3, M4A, FLAC and Opus files>` | Each track plays as sound only. Note what the TV shows meanwhile (`rimokon shot` on an LG): it gets the title, artist, album and cover from each file, for the converted one too. Pause, resume, seek, next and prev work, also on the Opus file, which is converted. Note what the TV refuses, and how long it's quiet between two tracks. On an OLED C1 that was 9 to 11 seconds, and its screen saver came after about two minutes while the music went on | `rimokon cast stop` |
| On an LG, the same album, and `rimokon tv screen off` a few seconds before a track ends | Note whether the next track plays, and whether the picture stays dark when it starts. Nobody has tried this yet | `rimokon tv screen on`, then `rimokon cast stop` |
| `rimokon cast 'https://www.youtube.com/watch?v=LXb3EKWsInQ'` (4K60) | Smooth motion, no stutter, colours as on YouTube; `rimokon cast status` counts up | `rimokon cast stop` |
| `rimokon present <the TV's full name> <a folder with an upright phone photo, a wide one and a PNG>`, then `next` and `prev`. If you've cast something before, run `rimokon cast quit` first | Each photo upright, whole and in its right colours. (`present_pages` above checks this with drawn pictures.) The page stays for ten minutes without the TV's screensaver or a message over it | `stop`, then the app or input from before |
| The same with a PDF of small text, turning pages with `rimokon present next` and on the phone's page | The text is sharp, and the next page comes within a few seconds | `rimokon present stop` |
| During it, cast something to the TV from a phone, then `rimokon present next` | The phone's video stays, and the presentation says that it was replaced | Stop the phone's cast |
| On an LG with Quick Start+, start it again, turn the TV off with its own remote, wait ten seconds, then `rimokon present next` | The presentation says that the TV is off and ends. The TV stays off | Nothing |
| The same with `rimokon test-screen` and `next` | The command says that the TV is off and ends. The TV stays off | Nothing |
| `rimokon cast --audio <a radio station's address>`, and `rimokon cast --audio desktop` with music playing on the computer | Sound only, without gaps for five minutes. Note what the TV shows meanwhile, and how many seconds it is behind the computer | `rimokon cast stop` |
| `rimokon vol up`, then `rimokon vol down` | The TV's volume bar, and the sound one step louder, then back | `rimokon vol <what it was>` |
| `rimokon notify 'تجربة ريموكون ١٢٣'` | The notice reads right to left, with the digits ١٢٣, and no boxes | Nothing: it goes by itself |
| `rimokon key right right`, on the Home screen | The focus moves two places right | `rimokon key left left` |
| With Netflix, then an HDMI input, on screen: `rimokon vol up`, `rimokon vol down`, `rimokon mute`, `rimokon unmute` | Each works there too: the volume bar, then the sound goes and comes back | `rimokon vol <what it was>` |
| `rimokon shot` | A picture in `~/Pictures` that matches the TV's screen | Delete the picture |
| Play something in Netflix, then `rimokon shot` | The picture is black: the TV hides protected video | Delete the picture; `rimokon tv close netflix` |
| `rimokon peek 2; echo went-on` | A window with the TV's screen, a new picture every 2 seconds. Ctrl-C closes it, and `went-on` isn't printed | Nothing |
| Open a box on the TV that shows the TV's own keyboard (the address box of its web browser, say), then `echo hello \| rimokon type --stdin` | `hello` in the box; `rimokon logs -n 5` doesn't show it | `rimokon key back` |

### Power, apps and inputs

| Do | You should see | Put back |
|---|---|---|
| Turn Quick Start+ on in the TV's settings (under General; where depends on the model). Run the automated power checks: `RIMOKON_E2E_RUN='power_\|after_wake'` with `RIMOKON_E2E_WOL=1`. Then turn Quick Start+ off and run them again | They pass both ways. With Quick Start+ on, the TV wakes in a few seconds; with it off, it takes longer | Set Quick Start+ back as it was |
| `rimokon tv app netflix`, then `rimokon tv close netflix` | Netflix opens (it may play a trailer, with sound), then the app from before comes back | Nothing |
| Rename an input on the TV (in its list of inputs) to a name with another input's id in it, such as `my hdmi_2 box` for HDMI 3. Then `rimokon tv input hdmi_2`, then `rimokon tv input box` | `hdmi_2` goes to HDMI 2, not to the renamed input: an exact id wins over a name that contains it. `box` goes to the renamed one | Rename it back; `rimokon tv input <the one before>` |
| With `rimokon tv pipe` running in a terminal, press volume up, then mute, on the TV's own remote | The TV's volume bar. The pipe prints a line at once for each press, such as `{"volume": 13, "muted": false}` and then `{"volume": 13, "muted": true}`. With the bar's remote open, its volume follows at once, unless a speaker is linked: then the bar keeps showing the speaker's. `rimokon status` shows the new volume and muted | Unmute and set the volume back with the TV's remote; Ctrl-C ends the pipe |

### The remote and the pointer

On an LG TV. `rimokon remote` runs in a terminal (`q` quits); the bar's remote is `omarchy-shell eyad.rimokon remote`.

| Do | You should see or feel | Put back |
|---|---|---|
| `rimokon remote`: move the mouse over it, click, and scroll | The TV's pointer follows smoothly; a click selects what's under it; scrolling scrolls the list on screen | `q` |
| `rimokon remote`, then leave it alone for more than a minute; then the arrows and OK | They work at once, with no reconnecting: the remote keeps the connection alive | `q` |
| Open the address box of the TV's web browser, then `printf 'key RIGHT\ntext abc\nkey ENTER\nmove 40 0\nclick\n' \| rimokon tv pipe` | In this order: the focus moves right, `abc` is typed, Enter, then the pointer moves right and clicks | Press Home on the TV's remote |
| In the bar's remote, with no text box open on the TV, type a few letters in its box, then press an arrow | The arrow may wait up to about 10 s; then the remote reconnects by itself within about 3 s, and keys work again | Nothing |
| In Plex's, Prime Video's and Shahid's search, one after the other: `rimokon tv gridtype --replace "star"` | The box is cleared, then `star` is typed on the app's letter grid. If the app's keyboard has changed, Rimokon says so and presses nothing: save the screen with `rimokon shot` for a new layout. Plex's layout was measured last on 2 January 2027, the other two on 29 November 2026 | `rimokon tv close <the app>` |
| The same, and press Home on the TV's remote while it types | The typing stops, and Rimokon says so | `rimokon tv close <the app>` |
| Play a YouTube video, open the bar's remote and drag its seek bar back and forth quickly, then let go | The TV ends where you let go | `rimokon tv close youtube` |
| Play a YouTube video on the TV with `rimokon web` open on a phone, then open the computer's remote too, and leave both open for two minutes. Then press ten seconds forward twice on the phone, and drag the bar in the computer's remote | The phone's card has the video's title and its place, and goes on with the video; so does the computer's remote. YouTube shows a notice on the TV for each of the two, once. The two presses go twenty seconds on, and the bar goes to where you let go of it; both remotes show the new place within a few seconds | Close both, then `rimokon tv close youtube` |
| The same, and go to an HDMI input with the TV's own remote, then back to YouTube | The phone's card goes, **Inputs** comes, and back in YouTube the card is there again. The arrows, the volume and the playback keys stay where they are | `rimokon tv close youtube` |
| Show an HDMI input with a device on it that the TV's own remote can control (the TV's HDMI-CEC setting has to be on for that). In the computer's remote press the arrows, OK, Back, Home, rewind, play, pause and fast forward, one at a time | Write down for each key whether the device took it, the TV took it, or nothing happened. The remote shows all of them on an input, and [which ones arrive isn't known yet](design/adaptive-remote-264.md#whats-left) | Nothing |
| Cast two videos (`rimokon cast one.mp4 two.mp4`). Press ten seconds forward, then back, on the phone and in the computer's remote, then open the queue on the phone and tap the second video | Each press jumps about ten seconds. The second video plays | `rimokon cast stop` |
| Cast a video to an LG, and pause it with the TV's own remote. Press ten seconds forward three times on the phone, then play on the TV's remote | The picture stays as it is, and the phone shows a place half a minute on, and that the video goes on from there. Once it plays, the TV goes there. This was tried on a simulated LG only | `rimokon cast stop` |
| With the bar's remote open: `rimokon tv screen off`, then `rimokon tv screen on` | The remote's pointer and keys work again within a few seconds | Nothing |

### The TV's own prompts

| Do | You should see | Put back |
|---|---|---|
| `rimokon pair` | The TV asks to allow the connection; accept it with the TV's remote, and Rimokon says it paired | Nothing: the new pairing replaces the old one |
| With “Who's watching?” on an LG's screen: `rimokon youtube <a video>`. On one LG the question came by itself once a video from Rimokon was over, and not when Rimokon had started YouTube | Rimokon says that it waits for the YouTube app, and to pick an account if the TV asks. It presses nothing. Choose an account with the TV's remote: the video is seen and heard, and the command ends without an error | `rimokon tv close youtube` |
| The same from the phone page (`rimokon web`), with the page open on a second phone too | Both pages say that the video waits for YouTube, and to pick an account if the TV asks. Choose it with the arrows and OK on a page. The words go once the video plays, and the phone that sent it says so | `rimokon tv close youtube` |
| The same, but open another app with the TV's remote instead of choosing | Within half a minute the command stops and says that you left YouTube. YouTube doesn't come back | Nothing |
| The same, but send another video from `rimokon web` while the first one waits | The first command stops and says that YouTube on the TV was asked for something else. Once an account is chosen, the second video plays | `rimokon tv close youtube` |
| With `youtube_account = 1` in the TV's table in `config.toml`, and “Who's watching?” on the screen: `rimokon youtube <a video>`. The video goes into that account's history | The ring goes to the first account, which is chosen, and the video is seen and heard. Rimokon says which account it chose. Nobody has tried this on a real TV yet | Remove the setting, then `rimokon tv close youtube` |
| With the same setting, and “Who's watching?” left alone until the TV's own screen saver lies over it (about two minutes): `rimokon youtube <a video>` | Rimokon says that the screen saver is on, and to pick an account if the TV asks. It presses nothing. A key on the TV's remote ends the screen saver, and the question is there again | The same |
| With the same setting, while another video plays in YouTube on the TV: `rimokon youtube <a video>` | The new video takes its place within a few seconds. No arrow or OK is seen on the TV | The same |
| `rimokon screen pair` | Moonlight opens on the TV; pick this computer, and the TV shows a PIN; type it where Rimokon asks, and Rimokon says it paired | Press Home on the TV's remote |

### Full-screen messages

`message_full_screen` and `message_over_a_film` [above](#the-automated-checks) show the messages, close them, and check that the film goes on. In their pictures, compare the size, the colours and the Arabic letters with the picture that `rimokon message --save` makes. These are left for a person. Ask the TV's owner first:

| Do | You should see | Put back |
|---|---|---|
| Show a message and leave it alone. Show another, and press Ctrl-C | The first one goes after 15 seconds, the second one at once | Nothing |
| Change to another app with the TV's own remote while a message is on | That app stays in front | The app from before |
| Cast a film, pause it, and show a message with `--over` | The film is still paused afterwards, at the same place | `rimokon cast stop` |
| Show a message with the TV in standby | The TV stays asleep | Nothing |

On a Chromecast, which knows only by HDMI-CEC that its TV is off. So far this was tried on a simulated one only. Record the model of the Chromecast and of the TV:

| Do | You should see or hear | Put back |
|---|---|---|
| Turn the TV off with its own remote, wait ten seconds, then `rimokon -t <the Chromecast's name> message "Dinner is ready"` | The command says that the TV is off, and ends with 3. The TV stays off | Nothing |
| The same with HDMI-CEC turned off in the TV's settings | Record whether the message turns the TV on, and what the command says | Turn HDMI-CEC on again |
| Turn the TV off while a message is on it, then the same command with `message --clear` | The TV stays off | Nothing |
| With the TV off for ten seconds, `rimokon -t <the Chromecast's name> test-screen` | The command says that the TV is off. The TV stays off | Nothing |
| The same command with the TV on. At the first pattern, turn the TV off, wait ten seconds, then type `next` | The command says that the TV is off and ends. The TV stays off | Nothing |
| The same while a film from Rimokon plays, with `message --over "Dinner is ready"` | The TV stays off, and `rimokon cast status` says that the film is paused. With the TV on again, `rimokon cast resume` plays it on from its place | `rimokon cast stop` |

### One video on several TVs (#139)

Rimokon has played one video on several TVs with simulated ones only. The one real TV in a broadcast was an LG on its own. This takes two real TVs, best of different makes, and about half an hour. They're called `living` and `bedroom` here. [The guide](using-beam.md#one-video-on-several-tvs) says what each kind of TV can do.

Take a film of half an hour or longer with people talking in it, and turn both TVs low. `rimokon cast --plan film.mp4 --to living,bedroom` plays nothing and says how each TV gets the film. Write that down, with the model of each TV and the version of its system.

To see how far apart the TVs are, film both screens at once with a phone. Then go through the recording picture by picture, from a cut on one TV to the same cut on the other. Most phones take 30 pictures a second. If the TVs aren't in one room, stand where you hear both, and count between the same word. `rimokon cast status` shows whole seconds only.

| Do | You should see or hear | Write down |
|---|---|---|
| `rimokon cast film.mp4 --to living,bedroom`, and a minute later `rimokon cast status` | Both play the film. Each TV has its own line, with where it is in the film. One of the lines ends with `[leader]` | How many seconds each TV took to begin, and how far apart they are |
| `rimokon cast pause`, ten seconds later `rimokon cast resume` | Both stand still, then both go on from there | How far apart they are now |
| `rimokon cast seek 10:00` | Both jump there. An LG may land some seconds before it | The same |
| `rimokon cast pause`, `rimokon cast seek 12:00`, `rimokon cast status`, then `rimokon cast resume` | An LG takes no jump while it's paused, and another TV may not either. The command and its line say that it goes on from 12:00, and it does once it plays again. A TV that can jump does so at once | Which TV waited, and how far apart they are once both play |
| Let it play for ten minutes, then `rimokon cast resync` | The leader plays on, and the other one jumps to where it is. If Rimokon converts the film for both, it starts again there on both | How far apart they were before it, and are after it |
| Turn one TV off with its own remote | The other one plays on without a stop. `rimokon cast status` says `Lost the TV` or `Stopped on the TV` for the one that's off, and it stays off | How long it took until the status said so, and whether the other one ever stopped |
| `rimokon cast stop`, then the first command again with that TV still off | It's turned on if its kind can be, and joins where the other one is | How long it took to join, and how far apart they are then |
| `rimokon cast stop`, then `rimokon cast 'https://www.youtube.com/watch?v=LXb3EKWsInQ&t=60' --to living,bedroom` | Each TV opens it in its own YouTube app, where it has one. An LG, an Android TV, a Fire TV and a Google Cast TV begin at one minute, a Roku and a Samsung at the beginning | How far apart they are once the ads are over. What an LG shows first, such as a notice or a question who's watching |
| `pause`, `resume`, `seek 2:00` and `resync` there too | Both pause and go on. Those that can jump do. The command names the others, and ends with 1 | Which TV didn't do what it should, and how far apart they are after `resync` |
| `rimokon cast seek 4:30`, and let the video end | On an LG, a Google Cast TV, a Fire TV and an Android TV with network debugging, the TV's line says `finished` within a minute. Any other TV's line says that Rimokon can't tell when the video ends there, and is over with the others | What each line says, and how long after the end |
| The link again. Then open another app on one TV with its own remote, and wait a minute | That TV's line says why it's out, such as `The TV left its YouTube app`, and the other one plays on. A Samsung's line stays as it was | What each line says |
| The link again. Open another app on one TV, and run `rimokon cast quit` at once | The other app stays. The video ends on the other TV, but not on a Samsung, which doesn't say what's in front | Whether either TV did something else |
| The link again, then `rimokon cast stop` | The video ends on both. A Roku goes to its Home screen | Which TV plays on |

Afterwards set each TV's volume back, and write what you found on [#139](https://github.com/eyadsibai/rimokon/issues/139), without links or account details.

### Whose video is on the TV (#824)

When a cast ends by itself, or with `rimokon cast quit`, Rimokon stops the TV only if its own video is still on it. Your own `rimokon cast stop` always stops the TV. To know whose video it is, Rimokon asks the TV. For an LG, `whose_video` above asks all of this. What a Samsung and an Android TV answer isn't known yet: only simulated ones were asked. Record the model and its software version with the result.

A Samsung, and any other TV that you cast to over DLNA, names an address. The [runner](#the-automated-checks) of the automated checks prints it, each time it changes, until you press Ctrl-C. It only asks the TV. It hides the addresses, and the 16 characters by which Rimokon knows its own video, but not what a video's file is called. So try it with names that anybody may see:

```sh
"$HOME/rimokon-e2e-real" --what-it-names "$(rimokon tv host)"
```

Leave that open, and do these in a second terminal with a video of a few minutes. Copy what the first one printed for each:

| Do | You should see | Put back |
|---|---|---|
| `rimokon cast film.mp4`. Once it plays, `rimokon cast stop` | While it loads and plays, an address with `<16 characters>` in it. Record the states, and what it names after the stop | Nothing |
| The same with `rimokon cast --transcode film.mp4` | The same, with `/stream/` in the address | Nothing |
| `rimokon cast film.mp4`. Once it plays, open YouTube with the TV's own remote and play something. Wait ten seconds, then `rimokon cast quit` | The video in YouTube goes on. Record the states and what the TV names, once YouTube is in front | Leave YouTube |
| `rimokon cast film.mp4`. Once it plays, send the TV a video from another program or from a phone. Then `rimokon cast quit` | An address without `<16 characters>`, and that video goes on | Stop it where you sent it from |

An Android TV, a Google TV or a Chromecast that you cast to with Google Cast tells Rimokon in another way, so the program above doesn't help there:

| Do | You should see | Put back |
|---|---|---|
| `rimokon cast film.mp4`. Once it plays, open YouTube with the TV's own remote and play something. Then `rimokon cast quit` | The video in YouTube goes on | Leave YouTube |
| `rimokon cast film.mp4`. Once it plays, cast a video to the same TV from an app on a phone. Then `rimokon cast quit` | The phone's video goes on | Stop it on the phone |
| `rimokon cast film.mp4`. Once it plays, `rimokon cast quit` | The film stops | Nothing |

If something else stops, comment on [#824](https://github.com/eyadsibai/rimokon/issues/824) with what you did, and add the file that `rimokon logs --bundle` writes.

### A changed address (#187, #901)

Rimokon finds a device again after the router gave it another address. To try that, you need a router in which you can reserve an address for a device. Record the model and its software version with the result.

1. While the device has its old address, run the command in the table once. Rimokon saves then which device it is. `rimokon tvs` and `rimokon speakers` show the address.
2. Reserve another address for it in the router, and restart the device.
3. Run the command again.

Each time you should see the same answer as before, after a few seconds, and then the new address in `rimokon tvs` or `rimokon speakers`. The next command is as quick as ever, and no TV asks whether to pair. To put it back, remove the reservation and restart the device. The next command finds it at its old address in the same way.

| Device | Do | You should see as well |
|---|---|---|
| LG | `rimokon tv vol`. In a home with two LG TVs, do it with both of them on | The volume of the TV that moved, not the other one's |
| Samsung | `rimokon tv key HOME` | The TV's home screen |
| Samsung that goes from Wi-Fi to a cable, or back | `rimokon tv key HOME`, then `rimokon setup` in a terminal, then the key again | The first key isn't sent. Setup then asks whether it's your TV. After your yes the key arrives, and the TV hasn't asked to allow this computer |
| Android TV | `rimokon tv key HOME` | The TV's home screen, and no code |
| Chromecast | `rimokon vol`, then `rimokon cast <a video of yours>` | The video on that device |
| Another DLNA TV, while it's on | `rimokon vol`, then `rimokon cast <a video of yours>` | The video on that TV |
| Roku | `rimokon tv key HOME` | The Roku's home screen |
| Fire TV | `rimokon tv key HOME` | The Fire TV's Home screen, and no question about this computer |
| Sonos, HEOS or MusicCast | `rimokon -s <name> vol` | |
| Denon or Marantz with IP Control | `rimokon -s <name> vol` | |
| Any of them, with a `config.toml` that Rimokon can't change (home-manager's, say) | The same command, twice | The second answer comes as quickly as before the move. `rimokon doctor` names the new address, for your config. Once it's there, `rimokon doctor` doesn't say so any more |
| Any of them, unplugged | The same command | An error after a few seconds. The address in the settings is as it was |
| Any of them, unplugged, when another device of its kind has its old address | `rimokon vol 10`, or `rimokon -s <name> vol 10` | `another device answers at the TV's address`, with *the Roku's*, *the speaker's* and so on for some. For an Android TV it's `a different device answers at the TV's address`. The other device's volume is as it was |

### What a device is known by (#187)

Rimokon tells an Android TV by the key of its certificate, and a Chromecast or a DLNA TV by its own ID. So these have to stay the same, and only real devices can show that. Write on the issue whether they did, with the model. Yes or no is enough. Keep the sums and the IDs to yourself, as they tell your device from every other one.

An Android TV shows its certificate at two ports, for the remote and for pairing. This prints a sum of the key at each of them. Put the TV's address in its first line. It needs `openssl`. It doesn't pair, and it doesn't show the TV this computer's certificate:

```sh
TV=192.0.2.31
for port in 6466 6467; do
  openssl s_client -connect "$TV:$port" </dev/null 2>/dev/null | openssl x509 -noout -pubkey |
    openssl pkey -pubin -outform der | openssl dgst -sha256
done
```

A Cast device gives its ID to anyone who asks. This asks the one whose address is in `TV`:

```sh
curl -sk "https://$TV:8443/setup/eureka_info?params=device_info,name" | jq -r .device_info.ssdp_udn
```

| Do | You should see |
|---|---|
| With a paired Android TV on, run the first commands | The same sum twice. `~/.config/rimokon/keys/<name>.androidtv-fingerprint` has it too |
| Restart the TV, and run them again | The same sum |
| Before a system update of the TV, note the sum and the build in its settings. Run them again after the update, then `rimokon tv vol` | The same sum. If it's another one, note whether `rimokon tv vol` still answers without pairing |
| Run the last command with a Chromecast's address, before and after it was restarted | The same ID, with 36 characters |
| With a DLNA TV on, run `rimokon vol`, then `jq -r .id ~/.local/state/rimokon/known/dlna.<name>.json`. Remove that file, restart the TV and do it again | The same ID |

If the key is the same at both ports, and after a restart and an update, Rimokon can refuse an Android TV with another key at the saved address. For now it uses one whose certificate has the saved MAC address, or none, as an update may have given your TV a new key. The Android TV emulator in CI checks the two ports with Google's own image, and a restart if the emulator manages that within three minutes. If it doesn't, the run says that it left the restart out. An update isn't checked there.

## By hand, on an LG TV

These are for what only an LG can do.

### LG alerts

Run these only with the viewer's permission and with an already paired LG. Replace `living` with the exact configured name of the TV.

What a real LG did (OLED C1, webOS 6, 2026-12-23):

| Tried | Result |
|---|---|
| `--for 8s` and `--for 25s`, Arabic text | Shown, and closed by itself; exit 0 |
| `--for 30s`, and OK pressed on the TV's remote after a few seconds | The window went at once. When the time was over, the TV answered `closeAlert` for the closed window with a plain `returnValue: true`; exit 0 |
| Arabic text with digits and `!` | Letters joined and in the right order; the button says موافق. The text starts at the window's left side |
| Where it is | A small window in the lower part of the screen. Its size can't be chosen |
| A title | Not shown at all, so `rimokon alert` has none |

Not tried yet. Record the model and webOS version with the result:

| Do | You should see or hear | Put back |
|---|---|---|
| While a video plays, `rimokon -t living alert "Dinner is ready"` | The window with exactly one OK button; picture and sound go on | Press OK on the TV |
| Send a message of 160 characters | Record whether the TV refuses, cuts or wraps it | Press OK |
| Show an alert without `--for`, then a second one with `--for 10s` | Only the second closes by itself, if the TV shows both | Press OK on what remains |
| Start one with `--for 1m`, then press Ctrl-C | It closes its own window, or says that it may still be open | Press OK if it's still open |
| With the panel already off, try an alert | A refusal; the TV doesn't wake or ask to pair | Nothing |
| Turn the TV off, wait a minute, then `rimokon -t living alert --wake "Dinner is ready"` | The TV turns on and shows the window once, not hidden by what it shows while it starts. Record the seconds | Press OK; `rimokon off` |
| The same with `rimokon -t living notify --wake "Dinner is ready"` | The toast is on screen long enough to read | `rimokon off` |
| `rimokon tv screen off`, then `rimokon -t living notify --wake "Dinner is ready"` | The picture comes back, and then the toast | Nothing |

### Saved shows on LG

Ask the TV's owner first. This is **not tried on a real TV yet**, for any service and on any kind of TV. [The table](design/saved-shows-756.md#what-the-tv-is-asked-for) says what each TV is asked for. The launcher can confirm the app, never the title.

| Step | Check |
|---|---|
| A | Use a paired, already-on LG with a consenting profile. Pick two available Netflix films A and B. Note the model, webOS and app versions. With permission, take a private photo of B's detail page showing just its title. Save A with `rimokon shows add testfilm --kind movie` and paste its public title link. |
| B | From Home or another app, start the [automated checks](#the-automated-checks) with `RIMOKON_E2E_RUN='^netflix_movie$'` and with A's numeric ID in `RIMOKON_E2E_NETFLIX_MOVIE`. It saves a temporary button in its scratch home and opens it once. Photograph the screen within 15 seconds, before restoration. A's detail page or A playing counts. Home, B, search or a profile chooser alone counts as app only. If a profile is required, record what appears after selecting the same one. A runner PASS means only that Netflix came to the front. |
| C | Leave B's page open, select the same room on the owner phone page, tap **testfilm** once and check the visible title again. Keep account details out of the pictures. If either trial misses A, report the mismatch so LG can fall back to the app. |
| D | Repeat from Home and from another clip with two distinct public YouTube videos. Save one with `rimokon shows add testclip`. Use `rimokon show testclip` and then the phone. Check the title after ads. Record the command's reply, without links or account details. |
| E | With Quick Start+ on, turn the TV off and wait a minute. Use `rimokon show testfilm`. The reply begins with "the TV is off: turning it on", and the TV turns on. Note whether the film comes up then, or what the TV had on before. Do the same with `testclip`, and then once more with both and Quick Start+ off. |
| F | Remove both buttons with `rimokon shows remove testfilm` and `rimokon shows remove testclip` and return to the original screen. |

### Sound Share on LG (#716), read-only

With the owner's permission, wait for an **already paired, already on** LG to show Sound Share during normal use. Use the configured room in place of `den`. If the TV is off or asks to pair, stop. Leave the screen, Bluetooth and audio routing alone.

1. Note whether the TV itself shows a waiting screen or a source, without recording its name. Run `rimokon -t =den tv foreground`. Expect `com.webos.app.btspeakerapp`.
2. Run `rimokon -t =den tv status`. Expect the same `app:` and `screen:  Sound Share (Bluetooth speaker)`.
3. Run `rimokon -t =den status --json | jq '.tv | {app, app_name, app_builtin}'`. Check that the ID is unchanged, the name matches the screen line and the key is `soundShare`. Check the same room's remote if already open. No connection state or peer should be inferred.
4. If the viewer later changes screens on their own, repeat the status check and verify that the old label clears. Save only the three fields, the TV model and the webOS version. Launch, close and the HDMI return are simulator checks only.

### This computer's sound over Bluetooth (#716)

So far this has only run against a simulated Bluetooth service, sound server and LG TV. It needs a Linux computer with Bluetooth, near the device. Begin with the computer's volume at about 20 %, and keep a hand near it. Note first how it all was. Under `bluetooth`, the doctor should say `can go to a speaker, or to a TV that takes it`:

```sh
rimokon doctor
pactl get-default-sink
pactl get-sink-volume @DEFAULT_SINK@
bluetoothctl devices Paired
```

**An LG TV with Sound Share.** Have music playing on the computer, and an app or an HDMI input on the TV. `living` is the TV's name.

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon -t living cast --audio desktop --bluetooth` | The TV opens Sound Share. Write down the name that it shows there and the one in Rimokon's line `Looking for …`, and whether the TV asks anything. Then the music comes from the TV only, without having stopped. Its first seconds aren't louder than the rest, nor than the computer was | Nothing yet: the next rows need it |
| Only if it says `no Bluetooth device called … answered`: the same again, with the name from the TV's screen in quotes at the end | It finds the TV now. Add both names to the issue | Nothing yet |
| `rimokon cast status`, then look at the Cast window, the phone's page and, on Omarchy, the bar's panel | `playing  live  on living over Bluetooth`. The window and the page name the TV too, and none of the three offers a pause, only to stop it | Nothing |
| One step up and down with the computer's volume keys, then with the TV's remote | Both change what you hear | Both as they were |
| On the computer, watch somebody speak in a video | Whether the lips match, and if not, by how much. Say which player it was | Nothing |
| The same with `rimokon cast --audio desktop`, which goes over the network | It's some seconds behind. Note how many, for comparison | The first command again |
| Leave it alone for ten minutes | No gaps, and the TV stays on and in Sound Share | Nothing |
| Press Home on the TV's remote | Write down whether the sound goes on. Nobody knows that yet | `rimokon cast stop`, then the first command again |
| `rimokon cast stop` | The music goes on from the computer, as loud as before, without stopping. The TV shows the app or input from before. `pactl get-default-sink` prints the same as at first, and `bluetoothctl info ADDRESS` says `Connected: no` | Nothing |
| The first command again | This time the TV doesn't ask anything. Count the seconds until it plays | Nothing yet |
| Turn the TV off with its own remote | The music comes from the computer within a few seconds, no louder than before. About 20 seconds later `rimokon cast status` says that the connection ended | Nothing: the next row needs it off |
| The first command again, a minute later, while the TV is off | Rimokon says `Turning living on`, the TV turns on and opens Sound Share, and the music comes from it. Count the seconds. If the TV has Quick Start+, try this once with it on and once with it off | `rimokon cast stop` |
| `rimokon -t living tv screen off`, then the first command again | Rimokon says `Turning living on`, the picture comes back with Sound Share on it, and the music comes from the TV | `rimokon cast stop` |
| The first command again, and Ctrl-C while it says `Connecting to …` | It says that the sound goes where it went before, and the TV leaves Sound Share | Nothing |
| The first command again. Once it plays, put the computer to sleep, and wake it a minute later | The sound comes from the computer. Look what the TV shows | `rimokon cast stop`, and leave Sound Share if the TV still shows it |

**A Bluetooth speaker.** Put it into pairing mode. `JBL Go 3` stands for the name that Bluetooth shows for it.

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon cast --audio desktop --bluetooth "JBL Go 3"` | The music comes from the speaker only, and its first seconds aren't louder than the rest. No TV turns on. Bluetooth headphones that were connected before still are | Nothing yet |
| `rimokon cast stop`. Turn the speaker up with its own buttons, then the first command again | Write down whether the first seconds are louder than the rest. Rimokon turns down what the speaker tells it, and some speakers don't tell their own volume | Turn the speaker down again |
| Switch the speaker off. Five seconds later switch it on again | The music comes from the computer meanwhile. If the speaker connects by itself, it plays there again, as loud as before, also in the first seconds | The first command again, if it ended |
| Choose another output in the computer's sound settings, then `rimokon cast stop` | The music stays where you put it, and the speaker is disconnected | Choose the old output |
| Connect your Bluetooth headphones as you always do | Write down whether the sound goes to them by itself, as it did before this test. Rimokon has chosen the old output again, and the sound server may take that as your wish from now on | Choose them in the sound settings |

**Take the pairings back.** `bluetoothctl devices Paired` lists the new ones with their addresses, and `bluetoothctl remove ADDRESS` forgets one. Remove this computer from the TV's list of Bluetooth devices and the speaker's too. Write down the TV's model and webOS version, the speaker, and what `bluetoothctl --version` and `pactl info` say.

### LG Developer Mode and Moonlight installation (#108)

Only run these manually with the maintainer's permission, an LG in Developer Mode and an already authorized Developer Mode SSH key. Use a disposable TV setup without Moonlight for the initial install.

| Do | You should see | Put back |
|---|---|---|
| Run `rimokon devmode install moonlight` | Manifest and package downloads, verified SHA-256, upload, installation confirmation. Moonlight appears in the TV's apps. | Remove the newly installed Moonlight only if it was absent originally. |
| Run the install again with Moonlight present | Rimokon says it is already installed, preserving its version and settings. | Nothing. |
| Try with Developer Mode disabled, or disconnect the TV during upload or installation | A clear refusal or uncertain-outcome message. After reconnecting, inspect installed apps and the temporary package directory. Rimokon must not retry the package-manager operation automatically. | Re-enable Developer Mode, clear only the temporary Rimokon package if necessary and restore the original app list. |
| With the valid saved session and the renewal timer installed but off, run `rimokon setup`, decline the renewal offer, then repeat with `rimokon setup --yes` | First the timer stays off, then it is enabled and running. | Restore the timer's previous state. |
| Run `rimokon screen setup` followed by `rimokon screen pair` | The guide recognizes the newly installed Moonlight and pairs it using the PIN from the TV. | Restore the previous Sunshine pairing if changed. |

## By hand, on another make of TV

Each part says what to have ready, and what nobody knows yet about that kind of TV.

### A Samsung TV

Rimokon has only been tried with a simulated Samsung TV, and the automated checks above are for an LG. So [a report](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) about a real one helps, also when everything works. Say which model it is and its software version, which the TV shows under **Settings > Support > About This TV**, but not its serial number. If something fails, add the file that `rimokon logs --bundle` writes. Addresses and names are taken out of it.

Set the TV up with `rimokon setup`, choose it with `rimokon use <name>` if you have other TVs, and keep its own remote at hand. What's in [Picture and sound](#picture-and-sound) can be tried on a Samsung TV too, except for notices, screenshots and typing.

Is it from before 2016? Then `rimokon discover` should call it `dlna`, and only casting and the volume can be tried. If it says `samsung`, please tell us the model and its year.

Pairing, with the TV on:

| Do | You should see | Put back |
|---|---|---|
| `rimokon pair`, and allow it on the TV | The TV asks once, and its question stays until you answer. Then Rimokon says that it's paired. Record how many seconds the question took to come | Nothing |
| `rimokon key home`, then `rimokon key right right` | The Home screen, then the focus two places to the right. The TV doesn't ask again | `rimokon key left left` |
| `rimokon pair`, and leave the TV's question alone | Rimokon gives up after 45 seconds at most. Record what it says, and whether the question goes away by itself. `rimokon key right` still works | `rimokon key left` |
| `rimokon pair`, and refuse it on the TV. Then `rimokon pair` once more | Rimokon says that the TV refused, and where the TV keeps its Device List. The second time the TV doesn't ask at all. Record where you found that list | Take this computer off the list, then `rimokon pair`, and allow it |

Holding a key. Rimokon only tells the TV when the key goes down and when it comes up:

| Do | You should see | Put back |
|---|---|---|
| `rimokon key home`, then `rimokon key --hold 3s right` | The focus moves on for three seconds and gets faster, as when you hold that arrow on the TV's own remote. Record it if the focus moves one place only | `rimokon key home` |
| Hold an arrow in each remote that you use: the Remote window, with the mouse and on the keyboard, the [phone page](using-beam.md#from-your-phone), and `RIMOKON_REMOTE_KEY_EVENTS=1 rimokon remote` in Kitty | The same, and it stops when you let go. A short press still moves one place | `rimokon key home` |
| Hold an arrow on the phone page, and lock the phone meanwhile | The focus stops within three seconds | `rimokon key home` |
| `rimokon key --hold 30s right`, and turn this computer's Wi-Fi off after two seconds | Nobody knows yet. Record whether the focus goes on, for how long, and whether a press of the same arrow on the TV's own remote stops it | Turn the Wi-Fi on, then `rimokon key home` |

Apps, and a TV that's asleep. First turn on **Power On with Mobile** on the TV, under General or Connection > Network > Expert Settings:

| Do | You should see | Put back |
|---|---|---|
| `rimokon off`, wait a minute, then `rimokon app netflix` | The TV goes off, then comes on with Netflix open. Record the seconds. On The Frame, record whether it goes off or shows its art | `rimokon key home` |
| The same, but tap Netflix on the phone page | The same. The button waits until the TV has opened it | `rimokon key home` |
| `rimokon apps --all` | The apps on the TV. Many models from 2020 or newer don't list them, and Rimokon says so | Nothing |
| With Developer Mode and `sdb` [set up](using-beam.md#samsung-tvs): `rimokon apps --all`, then `rimokon app <one that you installed from a computer>` | The app is in the list, and it opens. If Rimokon says that the TV doesn't have it, record what its ID looks like: digits only, or letters and a dot | `rimokon key home` |

A remote that stays open:

| Do | You should see | Put back |
|---|---|---|
| `rimokon remote`. Leave it alone for two minutes, then press the right arrow | The focus moves at once, and the TV doesn't ask again | `q` |
| `rimokon remote`, and meanwhile `rimokon key left left` in another terminal. Then press the right arrow in the remote | The focus moves two places to the left, then one to the right, and the TV doesn't ask again. Record it if the remote stops working | `q` |
| `RIMOKON_DEBUG=1 rimokon remote`, press the right arrow, then `q`. Then `rimokon logs -n 20 \| grep pings` | A line that ends in `the TV answers pings`. Record it if there's none: then a key that you press while the TV hangs may reach it late | Nothing |
| Keep the Remote window open for 15 minutes while somebody watches the TV | They notice nothing. Rimokon makes about one short connection a second to the TV meanwhile. Record it if a message shows, or if the TV gets slow | Close the window |

The TV's certificate. A device that has taken both your TV's address and its MAC address [gets the pairing token](using-beam.md#when-a-tv-changes-address), as nothing tells it from your TV. Rimokon could remember the TV's certificate, or the key in it, and refuse any other. That only works if the TV keeps one of them for good, and nobody has checked that yet ([#270](https://github.com/eyadsibai/rimokon/issues/270)). This reads the certificate from a TV that's on, and changes nothing:

```sh
TV="$(rimokon tv host)"
CERT="$(openssl s_client -connect "$TV:8002" </dev/null 2>/dev/null)"
printf '%s\n' "$CERT" | openssl x509 -noout -fingerprint -sha256 -dates
printf '%s\n' "$CERT" | openssl x509 -noout -pubkey | openssl pkey -pubin -outform der | openssl dgst -sha256
```

It prints the certificate's fingerprint, its two dates and a sum of its key. Record them now, once more after the TV was without power for a minute, and before and after its next software update, each time with the software version. Do the same around a factory reset only if you were going to do one anyway. The fingerprint may change while the key's sum stays the same. That's good enough, as Rimokon could remember the key. If you have two Samsung TVs, compare theirs: the same key in both couldn't tell them apart. So here the sums themselves help, other than with [the other kinds](#what-a-device-is-known-by-187): two people's TVs may have the same. Send only what this prints, as the certificate itself may have the TV's ID in it.

Casting: [whose video is on the TV](#whose-video-is-on-the-tv-824) has what nobody knows yet about a Samsung.

### An Amazon Fire TV

Rimokon has only been tried with a simulated Fire TV, which was written from Amazon's and Android's own pages ([#15](https://github.com/eyadsibai/rimokon/issues/15)). So [a report](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml) about a real one helps, also when everything works. Say which model it is, such as AFTKM, whether it's a stick, a box or a TV set, and its Fire OS version. The TV shows them under **Settings > My Fire TV > About**. If something fails, add the file that `rimokon logs --bundle` writes. Addresses and names are taken out of it.

Begin with ADB Debugging off on the TV, and keep its own remote at hand. Once it's set up, choose it with `rimokon use <name>` if you have other TVs.

Setup, with the TV on:

| Do | You should see | Put back |
|---|---|---|
| `rimokon discover` | The Fire TV is in the list with its name, though its debugging is off. Record it if it's missing, or called something else than a Fire TV | Nothing |
| `rimokon setup`, and choose it | Setup says where ADB Debugging is, and waits. Record it if a menu has another name on your TV, or isn't where setup says | Nothing |
| Turn on ADB Debugging, and leave the TV's question alone for a minute | Setup goes on by itself within a few seconds, and the TV asks about this computer. Record the question's words, and whether it stays | Nothing |
| Tick *Always allow from this computer* and choose OK | Setup says `paired.`, and the TV doesn't ask a second time | Nothing |
| `rimokon status` | On, the app on the screen and, on a TV set, its volume. Compare all of it with what the TV shows | Nothing |

What the TV remembers:

| Do | You should see | Put back |
|---|---|---|
| Move the file `<name>.firetv-adb-key` out of `~/.config/rimokon/keys/`, run `rimokon pair`, and choose Cancel on the TV | The TV asks, as it doesn't know the new key. Rimokon waits 2 minutes and says that nobody allowed this computer. Record it if it says so sooner | Move the file back. `rimokon key right` works without a question |
| Take the TV's power away for 10 seconds, wait for its Home screen, then `rimokon key right` | The focus moves, and the TV doesn't ask. Record it if ADB Debugging is off now | `rimokon key left` |
| With Fire OS 8 or 14: leave the TV alone for more than 7 days, then `rimokon key right` | Record whether it asks again | `rimokon key left` |

Keys, and a remote that stays open:

| Do | You should see | Put back |
|---|---|---|
| `rimokon key home`, `rimokon key right right down`, then `rimokon key menu` and `rimokon key back` | The focus moves two places to the right and one down. Then a menu opens and closes. Record how long one press takes | `rimokon key home` |
| `rimokon remote`: press the right arrow five times quickly, then hold it for three seconds | The focus moves each time, and stops within two seconds when you let go. Record it if it goes on for longer | Nothing |
| In the same remote, wait ten seconds, then press the left arrow once | The focus moves at once. Record it if it takes longer than before, or if the remote says `not sent, the TV is taking too long`: a TV that was quiet is first asked whether it still answers | `q` |
| Keep the Remote window open for 15 minutes while somebody watches the TV | They notice nothing, and the window shows what plays. Record it if the TV gets slow | Close the window |
| With the Remote window open, turn off ADB Debugging on the TV | The window says within about 10 seconds that the TV is gone | Turn it on again |

Sleep, and the TV that a stick is plugged into:

| Do | You should see | Put back |
|---|---|---|
| `rimokon off`, wait a minute, then `rimokon on` | The Fire TV goes to sleep, then shows its Home screen. Record how long it takes, and whether the TV that it's plugged into goes off and on too | Nothing |
| `rimokon off`, and `rimokon on` the next morning | The same. Record what Rimokon says if the Fire TV doesn't answer | Turn it on with its own remote |
| Wait for the screensaver, then `rimokon status` and `rimokon on` | On in both. The screensaver ends | Nothing |
| On a stick or a box: turn off only the TV, with the TV's own remote. Then `rimokon key home` | The TV comes on, if HDMI-CEC is on in both | Nothing |

Volume:

| Do | You should see | Put back |
|---|---|---|
| `rimokon vol up`, then `rimokon vol down` | The TV or the soundbar goes up by one step, then down. Record it if nothing happens, or if it's more than one step | Nothing |
| `rimokon mute`, then `rimokon unmute` | Silence, then the sound again | Nothing |
| On a stick or a box: `rimokon vol` | It says that the Fire TV doesn't know the volume | Nothing |
| On a TV set: `rimokon vol`, then `rimokon vol 5` | The number that the TV's volume bar shows, then the bar at 5. Record the highest number on the bar, and what `rimokon status` says at the same time. With Fire OS 14 Rimokon goes there by the volume keys, so record also how long it takes | Set the volume back |

Apps:

| Do | You should see | Put back |
|---|---|---|
| `rimokon apps --all` | The apps of the TV's launcher. Record those that are missing, and those that have only a package name | Nothing |
| `rimokon app netflix`, then `rimokon tv foreground`. The same for YouTube, Prime Video and Disney+ | Each opens, and the second command gives its package name. Record the ones that Rimokon doesn't open | `rimokon key home` |
| `rimokon off`, wait a minute, then `rimokon app youtube` | The Fire TV wakes and opens YouTube | `rimokon key home` |
| `rimokon youtube <a link>` | That video plays, not only the app's first page | `rimokon tv close youtube` |
| While a video plays: `rimokon tv playing`, `rimokon pause`, `rimokon play`, then `rimokon tv seek 120` | The title and the time, as on the TV. It pauses, goes on, and then goes to about 2 minutes | `rimokon tv close youtube` |
| Open the search of YouTube, then of the TV itself, and `rimokon type 'big buck'` in each | The text is in the field. Record it if an app's own letter keys don't take it | `rimokon key home` |
| `rimokon shot` at the Home screen, and while Netflix plays | A picture of the Home screen. Netflix's video is black | Delete the pictures |

If Rimokon says something else than what the TV does, its own words help. With the `adb` program, this reads them and changes nothing. The TV asks about `adb` first, as that has a key of its own. The last line also gives the title of what plays:

```sh
adb connect "$(rimokon tv host)"
adb shell getprop ro.build.version.sdk
adb shell 'dumpsys power | grep -m 1 mWakefulness='
adb shell 'dumpsys activity activities | grep -m 1 ResumedActivity'
adb shell dumpsys audio | grep -A 12 "^- STREAM_MUSIC"
adb shell dumpsys media_session | head -n 60
```

### Android TV and Google TV

Rimokon's support for these is tested with Google's own emulator, not on a real TV yet. If you have one, these checks help the most ([#82](https://github.com/eyadsibai/rimokon/issues/82)). They take about ten minutes.

Set the TV up first (`rimokon setup`). It needs Netflix on it, the sound low and its Home screen showing. Write down its model and its Android version, which is in its settings under System, About.

| Do | You should see | Put back |
|---|---|---|
| `rimokon tv off`, ten seconds later `rimokon status`, then `rimokon tv on` | The TV goes into standby. The second command says `power:   Standby`. Then the picture comes back | Nothing |
| `for n in 1 2 3 4 5; do rimokon tv key right; rimokon tv key left; done` | The focus moves right and back, five times, and misses none | Nothing |
| Open the TV's settings with its own remote, then `rimokon tv key home`. Do it five times | The Home screen, every time | Nothing |
| `rimokon tv app netflix` | Netflix opens | Nothing: leave it open for the next line |
| `rimokon status --json`, five times | `"app": "com.netflix.ninja"` every time, and never `"?"` | `rimokon tv key home` |
| `rimokon tv app com.example.not.installed` | The TV's Play Store says that it isn't there, or Rimokon says that the TV couldn't open it | `rimokon tv key home` |
| `rimokon doctor` | The last line says `all good` | Nothing |

These ask what only a real TV can tell:

| Do | Write down | Put back |
|---|---|---|
| `for way in up up up down down down; do rimokon tv vol $way; rimokon tv vol; done` | The six numbers. Is every step as large as the others, and does it end where it began? Volume limits count on that (#738, #789). There are [more checks](#volume-limits-on-an-android-tv-or-an-audio-system-over-hdmi-cec-738) for them | `rimokon tv vol <what it was>` |
| On a long list, such as the TV's settings: `rimokon tv key --hold 2s down` | Does the focus run down the list until the key is let go (#189)? | `rimokon tv key home` |
| On the Home screen, with an app in focus: `rimokon tv key --hold 1s enter` | Does the app's menu open, as when you hold OK on the TV's own remote? | `rimokon tv key back` |
| The same with `rimokon tv key info` | Is it the same menu? Rimokon holds OK for INFO, because Google's own remotes have no such key | `rimokon tv key back` |
| With [network debugging](using-beam.md#android-tv-network-debugging-adb) set up and a search box open: `rimokon type --adb "it's 50% off"` | Is that exactly the text in the box? | `rimokon tv key back` |
| On Linux or a Mac: `rimokon voice`. Say "open YouTube", and press Enter | Does Rimokon say that the TV is listening, and does YouTube open? Or does it say that the TV can't listen to what you say? [Talking to a TV](using-beam.md#talking-to-an-android-tv) was tried on a simulator only ([#188](https://github.com/eyadsibai/rimokon/issues/188)) | `rimokon tv key home` |
| The same, but don't press Enter, and be quiet after the words | How long after your last word does Rimokon say that the TV has stopped listening? After half a minute Rimokon itself ends it | `rimokon tv key home` |
| On Linux or a Mac: `rimokon remote`. Press `v`, say "open YouTube", and press `q` right after the last word | Does YouTube still open? The remote waits about two seconds before it closes, so that the TV can make out the words. Nobody knows yet whether that's enough | `rimokon tv key home` |

Does the TV keep the key that Rimokon knows it by? [Two short commands](#what-a-device-is-known-by-187) show that. Run them now, after the TV was unplugged for a minute, and after its next system update.

Does a cast that ends leave somebody else's video alone? [Whose video is on the TV](#whose-video-is-on-the-tv-824) has what to try.

Then comment on [#82](https://github.com/eyadsibai/rimokon/issues/82), or fill in [the form](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml), with the model, the Android version, what `rimokon version` says and what each line did. If one fails, run it again with the details on, and attach the file that the second command here writes. It has no addresses and no names in it:

```sh
RIMOKON_DEBUG=1 rimokon tv key home
rimokon logs --bundle
```

### Volume limits on an Android TV or an audio system over HDMI-CEC (#738)

There, Rimokon can only press the volume keys. So its [limit](configuration.md#volume-limits) depends on how the device counts, and that has only been tried with simulated ones. Keep the device's own remote at hand, and begin with the volume low. Record the model and every number with the result, also when something isn't as written here.

First without any limit in `config.toml`:

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon vol`, press Volume up once on the device's own remote, and `rimokon vol` again. Five times up, then five times down | Each press changes the number by the same amount, and by as much up as down. Over HDMI-CEC the numbers may come out one apart | The volume from before |
| `rimokon vol up; rimokon vol` | One step louder, and the new number at once. If the old number is still there, record how many seconds it takes until the new one is. Rimokon waits 1 second for it on an Android TV and 2 over HDMI-CEC | `rimokon vol down` |

Then set a limit for the whole day, about three steps above the volume it has now. `living` is the TV's name, and with a soundbar linked to it the limit goes under `[volume_limits.speaker.<its name>]`:

```toml
[volume_limits.tv.living]
quiet_hours = [{ from = "00:00", to = "23:59", max = 20 }]
```

Watch the volume bar on the screen for the rest. It's the only thing that shows a level between two numbers:

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon vol up` | One step down, back, and one up. The sound dips for a moment | Nothing |
| The same again, until Rimokon refuses | The bar never goes above the limit, not even for a moment. The last answer says why it stopped. That can be a step or two below the limit | Nothing |
| `rimokon vol 100` | Refused, with the highest level allowed. The bar doesn't come up | Nothing |
| The limit's own number: `rimokon vol 20` | It ends at 20 or below, never above, and prints the level it reached | Nothing |
| Hold Volume up in the remote that you use, for three seconds | It stops below the limit | Nothing |
| Turn the volume to 0 with the device's own remote, then `rimokon vol up` | Refused: at 0 a step can't be measured | One step up with the device's own remote |
| `rimokon mute`, then `rimokon unmute` | The sound goes, and comes back at the same level | `rimokon unmute` |
| On an Android TV, with the volume below 20 and `app_startup = { "com.netflix.ninja" = 20 }` under `quiet_hours`: `rimokon app netflix` | Netflix opens and the volume bar doesn't come up. A line says that the startup volume couldn't be set | `rimokon key home`, and take that line out of `config.toml` |
| `rimokon vol up`, and press Volume up on the device's own remote at the same moment | Rimokon stops, and says that a step wasn't what it measured, or that it couldn't confirm the level. It sends nothing more | The volume from before |

Take the limit out of `config.toml` again.

### Saved shows on other TVs

No title has been tried on a real one of these either. Ask the TV's owner first, and take titles that anybody may know about. Save each one with `rimokon shows add`. Leave another title open in the same app, run `rimokon -t =den show` with the name, and look at the TV. Do it again from the TV's home screen.

| TV | Titles to save | What counts |
|---|---|---|
| Android TV | A Netflix film and a Netflix series, from their title pages, and a YouTube video. Once without network debugging and once with it. Then the film again with the TV in standby | The title's page, or the title playing. An app's first page, a search or a choice of profiles alone counts as app only |
| Roku | A Netflix film with `--kind movie`, a series with `--kind series` and an episode's watch link with `--kind episode`, a Disney+ film's `/video/` link with `--kind movie`, and a YouTube video | The same |
| Samsung | A YouTube video | The same. Note the version of Tizen: the newest is said to ignore titles |
| Fire TV | A YouTube video. Then the same with the TV asleep | The same. A Fire TV that's asleep should turn on first |
| Each of them | A Disney+ title from a `/browse/` link, one from Prime Video, one from Shahid and one from Plex | The right app opens, and Rimokon says that it doesn't know a way yet |

Record the TV's model, the versions of its system and of the app, what came up and Rimokon's reply, without links or account details. Put the result into [the table](design/saved-shows-756.md#what-the-tv-is-asked-for). That page also has [other forms to try](design/saved-shows-756.md#try-it-on-your-tv).

### Plex with your own account (#141)

So far this has been tried on simulators only. It needs your own Plex account, so nobody else can do it for you. It takes about ten minutes. In these commands `living` is an LG TV with the Plex app, turned on, and `bedroom` is another TV.

| Do | You should see | Put back |
|---|---|---|
| `rimokon plex login`. Then open https://plex.tv/link on your phone, sign in to Plex there, and type the code that the terminal shows | `Signed in to Plex as` and your name, some seconds after you type the code. With one server also `Added ... as the library ...` | The last row takes the sign-in back |
| Only with several servers: `rimokon plex servers`, then `rimokon plex use NAME` with a name from the first column | All your servers, also those that somebody shares with you. Then `Added ... as the library ...` | The same |
| `rimokon plex continue` | What the Plex app has under *Continue Watching*, in the same order and with the same places | Nothing |
| Play a film in Plex on your phone for two minutes, stop it and note the time. Then `rimokon plex continue` again | That film is the first one, at the time that you noted | Nothing |
| `rimokon plex resume living 1` | The film starts on the TV at that time, with its picture and sound. Note how many seconds it is off | `rimokon cast stop` |
| Open Plex on the TV with its own remote and start a film. Then `rimokon plex bind living` | `Plex on living:` with the film that plays and its time. Type `y` if that's right. Or `no Plex app answers on living`: then look for *Advertise as player* in the app's settings, turn it on and try once more. If it still doesn't answer, this app can't be controlled. Write that down and leave out the next row | `rimokon plex unbind living` |
| `rimokon plex titles living on`, then `rimokon -t living status` twice, some seconds apart | `title:` with the film and `position:` with its time, which goes on. The same in the bar and on the phone page, when they show that TV | `rimokon plex titles living off` |
| Only with a second TV: turn it on and leave it at its home screen. If it has Plex, open it there once and run `rimokon plex bind bedroom` too. Play a film in Plex on the living-room TV. Then `rimokon -t =living move =bedroom` | The film is paused in the living room and goes on in the bedroom at the same second. Rimokon says how it did it: in the Plex app, or as a cast from your server. If it only opened Plex on the bedroom TV, it says why. If it says that the film didn't start there, note what that TV shows | `rimokon cast stop`, or stop the film in the bedroom's app |
| `rimokon logs -n 50` | No title of a film, no code and no address of your server | Nothing |
| `rimokon plex logout`. Then open https://app.plex.tv, go to *Settings*, then *Authorized Devices*, and remove Rimokon | `Signed out of Plex.` and what went with it. `rimokon plex continue` says to sign in | Nothing: this takes the sign-in back |

Write down the TV's model and its webOS version, the version of its Plex app, whether `rimokon plex bind` found the app, and how many seconds the film was off. Leave out your account, your server's name and address, and the titles.

## By hand, with speakers

Start quietly, and write down how loud each speaker was.

### A soundbar or a Sonos with a TV

Ask whoever owns the speaker first: these change its volume, and turning the TV off and on can switch a soundbar too. The automated Sonos checks are `RIMOKON_E2E_SPEAKER=<name>` above.

| Do | You should hear | Put back |
|---|---|---|
| With the speaker linked (`rimokon link <speaker>`), `rimokon vol up`, then `rimokon vol down` | The speaker gets one step louder, then back; the TV's own volume doesn't change | `rimokon vol <what it was>` |
| `rimokon mute`, then `rimokon unmute` | The speaker goes quiet, then plays again | `rimokon unmute` |
| On a Sonos soundbar, `rimokon sound-mode` (it only asks), and compare it with Night Sound and Speech Enhancement in the Sonos app | Nothing changes, and `*` marks what the app shows | Nothing |
| `rimokon sound-mode night_sound`, then look in the app | Quieter loud parts; Night Sound is on in the app, and Speech Enhancement is off | `rimokon sound-mode <what was marked>` |
| With two Sonos or two HEOS speakers set up, play music on one, then `rimokon -s <other> speaker join <one>` and `rimokon -s <one> speaker group` | Both play the same, in time, and `*` marks the other. The maker's app shows the group too | `rimokon -s <other> speaker leave` |
| Group them again, then take out the one that the music was on: `rimokon -s <one> speaker leave` | Sonos: the other plays on. HEOS: both stop being a group | `rimokon -s <other> speaker leave`, then play the music again |
| A soundbar on HDMI: `rimokon off`, wait, then `rimokon on` | The soundbar goes off with the TV and comes back with it | `rimokon on` |

### One song in two Sonos rooms (#139)

Rimokon has played on simulated Sonos speakers only, so this shows what real ones do. It takes about ten minutes and two rooms, `kitchen` and `bath` here. You need no TV. Ask everybody at home first: what these two rooms play has to stop.

**Before you start**

1. Look in the Sonos app, and write down which rooms play together, what they play, and how loud each one is.
2. Pause the music in both rooms, and make both quiet: `rimokon -s kitchen vol 10`, then `rimokon -s bath vol 10`. A cast leaves each speaker as loud as it is.
3. If this computer runs ufw, let both speakers in: `rimokon firewall --speakers kitchen,bath`.
4. Start the caster so that it writes down who asks for the sound: `rimokon cast quit`, then `RIMOKON_CAST_DEBUG=1 rimokon cast speakers kitchen,bath`. This only says what would change. Nothing plays yet. Compare it with what the app shows.
5. The old groups come back after each cast, so the next one asks again before it changes them. Type `y` each time.

**What to try**

| Do | You should hear or see | Write down if it's different |
|---|---|---|
| `rimokon cast --speakers kitchen,bath song.mp3`, then `y` | Both rooms play the song, in time with each other. The app shows them as one group. Every other room goes on as before | How long it took to begin, and whether a room was silent |
| `rimokon cast pause`, wait ten seconds, `rimokon cast resume` | Both stop, and go on at the same place | |
| `rimokon cast seek 1:00` | Both jump to one minute | |
| `rimokon cast vol up`, then `rimokon cast vol down` | Both get a little louder, then as they were | |
| `rimokon cast stop` | Silence, and within half a minute the app shows the groups that you wrote down | Which group isn't back |
| `rimokon cast --speakers kitchen,bath first.mp3 second.mp3`, then `rimokon cast next`. Jump close to the end: `rimokon cast seek 3:00`, for a song of a little over three minutes | The second song plays to its end. Then the old groups are back by themselves | |
| `rimokon cast --speakers kitchen film.mkv`, then `rimokon cast seek 10:00` | The film's sound, converted on the way, and it jumps | |
| A radio station: `rimokon cast --speakers kitchen,bath <its link>`, then `pause` and `resume` | The station plays, and `rimokon cast status` says `live`. A real Sonos may not take Pause here | What it does instead |
| While a song plays, start other music on these speakers in the Sonos app | Your music goes on. `rimokon cast status` says that something else was started. The two rooms stay together | |
| Start the song again. In the app, take `bath` out of the group. Then `rimokon cast stop` | `kitchen` stops. `bath` stays as you put it | |
| Start the song again, then end the caster as a crash would: `pkill -KILL -fx 'cast daemon'` | The song may go on for some seconds. `rimokon cast status` says that the groups are still changed. After `rimokon cast stop` it's quiet, and the old groups are back | |

Then look at the caster's own log: `grep refused ~/.local/state/cast/daemon.log`. A line such as `refused 192.0.2.40, which isn't a TV being cast to` means that a speaker asked for the sound from an address that Rimokon didn't expect. Write it down, with the room that it belongs to.

**To get everything back, whatever happened**

1. `rimokon cast stop` ends the sound and puts the groups back. `rimokon cast quit` then ends the caster.
2. If a room is still in the wrong group: `rimokon -s bath speaker leave` has it on its own, and `rimokon -s bath speaker join office` puts it back with `office`. The Sonos app can do both too.
3. Set each room as loud as it was: `rimokon -s kitchen vol <what it was>`.
4. `rimokon firewall remove --speakers kitchen,bath` takes the firewall's rules away, if you don't want to cast there again.
5. Start your own music again in the Sonos app. Rimokon stops what was playing for good, and can't bring it back.

### A Yamaha MusicCast or Denon/Marantz IP Control receiver

These are proposed checks. The tests so far used simulators. With the owner's permission, use a quiet source and note the model, firmware, zone, input and current setting in the maker's app. Keep the volume low. Use the speaker's saved name in place of NAME. Leave a receiver alone if you cannot put the old mode back.

| Do | What to check | Put back |
|---|---|---|
| MusicCast: `rimokon -s NAME sound-mode --list`, then `rimokon -s NAME sound-mode --json` | The programs belong to the selected zone. Compare the marked line and the current ID with the app. Each program has an ID and a name. | Nothing changed. |
| If it lists both `straight` and `2ch_stereo`, choose whichever is not marked with `rimokon -s NAME sound-mode 2ch_stereo` or `rimokon -s NAME sound-mode straight`. | The app shows that program. Read it back with `rimokon -s NAME sound-mode`. No other zone changed. | Set the old program by its short name. Check the app again. |
| Denon or Marantz: `rimokon -s NAME sound-mode --list`, then `rimokon -s NAME sound-mode --json` | Compare the marked mode with the receiver display. The choices come from the protocol document. A model can have fewer. | Nothing changed. |
| With permission and stereo PCM playing, start from Stereo and try `rimokon -s NAME sound-mode direct`. | Look for DIRECT on the display and `* direct` in a second listing. | `rimokon -s NAME sound-mode stereo`, then check the display. |
| On each receiver, link it to the TV. Save a scene with one sound-mode line from the check above, without -s. Run it with `rimokon -t =ROOM activity SCENE`. Stop it with `rimokon -t =ROOM activity stop`. Repeat, picking another mode in the app before stopping. | The first stop restores the old mode. The second leaves the mode set by hand. | Set the original mode in the app. Remove the test scene and restore the old speaker link. |

### A Denon or Marantz receiver

Rimokon has only ever talked to a simulator of one, so these show what a real receiver does. Ask whoever owns it first: they change its power, its input and its sound. Turn on **Network/IP Control (Always On)** in its settings, [set it up](using-beam.md#denon-and-marantz-av-receivers), here as `avr`, write down how it was, and start at a level that's safe for the speakers.

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon -s avr vol`, then `rimokon -s avr status --json` | The level in dB. The receiver's own display counts from 0 to 98 unless its **Scale** setting says dB: 80 there is 0 dB, and 45 is -35 dB ([from a Denon manual](https://manuals.denon.com/avrx1700h/eu/en/GFNFSYwrfimgdw.php)). Try half a dB too. At the minimum, `vol` prints `minimum`. In the JSON, `volume` is `null` and `volume_db` has the level. At the minimum `volume_db` is `null` too, and `volume_minimum` is `true` | Nothing |
| `rimokon -s avr vol down`, then `rimokon -s avr vol up` | Half a dB down, then back | `rimokon -s avr vol <what it was>dB` |
| Link it to the TV (`rimokon link avr`). Press volume down, then up, in the remote on the computer and on the phone | The level stands there in dB, without a slider, and each press steps it by half a dB | `rimokon -s avr vol <what it was>dB`. After the last row, `rimokon link none`, or link the speaker from before |
| `rimokon -s avr mute`, then `rimokon -s avr unmute` | The sound goes, then comes back at the same level | `rimokon -s avr unmute` |
| `rimokon -s avr speaker input TV`, then `rimokon -s avr sound-mode direct` | The receiver's display shows the new input, then the new sound mode | The same commands with what they were |
| With it linked, and no `speaker_power` in the settings: `rimokon off`, wait, then `rimokon on` | Rimokon leaves the receiver's power alone. HDMI may still switch it, if HDMI control is on in both | `rimokon on` |
| Set `speaker_power = true` and `speaker_input` for that TV, and put the receiver in standby. `rimokon on`, wait, then `rimokon off` | The receiver wakes with the TV and goes to that input. With the TV off, it stays on | Take the two settings out again |
| The same with the receiver already on | It goes to that input, and stays on after the TV is off | Take the two settings out again |
| `rimokon -s avr speaker power off`, then `rimokon -s avr speaker power on` | The receiver goes to standby, then wakes | `rimokon -s avr speaker power on` |
| Leave the maker's app open and connected, then `rimokon -s avr vol` | The level, or an error that says to close other control apps | Close the app |

## By hand, on this computer

These are for the windows, the bar and the apps on the computer, with any TV that's set up.

### The Omarchy bar and the remote

| Do | You should see or feel | Put back |
|---|---|---|
| Click the Rimokon widget on the bar | The panel shows the TV's power, app and volume as the TV has them, within a second or two | Click again to close it |
| `omarchy-shell eyad.rimokon remote` | The remote opens. The touchpad moves the TV's pointer smoothly and right away; the arrows, OK, Back and Home work; volume changes the TV's | Close the remote |
| Type in the remote's box while a search box is open on the TV | The letters appear on the TV as you type | `rimokon key back` |
| The keyboard's play/pause key while casting | The cast pauses, then plays | `rimokon cast stop` |
| *Setup > Region > Language*: Arabic | The panel and the remote lay out right to left; the touchpad and arrows still move the way the TV does | Set the language back |

### The Mac app

| Do | You should see | Put back |
|---|---|---|
| Click Rimokon in the menu bar | The TV's power, volume and scenes, and the TV picker | Click again |
| Power, then power again | The TV turns off, then on | Leave it as it was |
| `open rimokon://remote` | The Remote window; the D-pad and touchpad move things on the TV | Close the window |
| `open rimokon://cast`, play one of your videos | It plays on the TV; now playing and the queue show it | Stop it in the window, or `rimokon cast stop` |
| With macOS 14.2 or later and music playing on the Mac, `rimokon cast --audio desktop` | macOS asks whether **Rimokon Sound** may record the Mac's sound, and the TV plays silence meanwhile. After **Allow**, the music comes by itself within half a minute. Note what macOS asks, how long it took, and how many seconds the TV is behind | Go on with the next row |
| Then plug in headphones, or pick another output on the Mac | The music on the TV goes on, after a few seconds of silence at most | The output as it was |
| Then `rimokon cast stop` | The Activity Monitor has no *Rimokon Sound* any more, and the menu bar no sign of a recording | Nothing |
| Turn **Rimokon Sound** off in System Settings > Privacy & Security > Screen & System Audio Recording, and cast the sound again | The TV plays silence, and after 20 seconds `rimokon cast status` says where to allow it | Turn it on again, `rimokon cast stop` |
| Put a newer build of the app in its place, and cast the sound again | Note whether macOS asks again, and whether the music comes | `rimokon cast stop` |
| With an Android TV that listens, hold the microphone key under Home | The Remote waits for the TV, and macOS asks whether **Rimokon Sound** may use the microphone. Choose **Allow**. Note what macOS asks | Go on with the next row |
| Hold it again, say "open YouTube" once the Remote says that the TV is listening, and let go | YouTube opens. The menu bar has the sign of the microphone only while the key is down. Note how long it takes until the TV listens | `rimokon tv key home` |
| Turn **Rimokon Sound** off in System Settings > Privacy & Security > Microphone, and hold the key again | The Remote says where to allow it | Turn it on again |
| Put a newer build of the app in its place, and hold the key again | Note whether macOS asks again | Nothing |
| The Remote with an LG, a Samsung, a Roku or a Fire TV | There's no microphone key under Home | Close the window |

### The wireless screen

Linux only, with an LG or Android TV. [The wireless screen guide](wireless-screen.md) has the setup.

| Do | You should see or hear | Put back |
|---|---|---|
| `rimokon screen setup` | Each check says it's fine or what to do. It changes nothing without your yes | Nothing |
| `rimokon screen extend` | Moonlight opens straight into the stream. The TV is an extra screen: a window dragged there shows on the TV, and the mouse moves smoothly. `rimokon screen status` says `extra screen TV, streaming` | `rimokon screen off` |
| `rimokon screen mirror` | The TV shows this computer's screen. `rimokon screen status` says `mirroring ...` | `rimokon screen extend` |
| `rimokon screen audio tv`, then `rimokon screen audio local` | The sound moves to the TV, then back to this computer | `rimokon screen audio local` |
| `rimokon screen off` | The stream ends, the extra screen goes, the sound comes back here, and the TV shows what it did before | Nothing |
| `rimokon screen on`, then Ctrl-C while it starts | It says what it's putting back, and the desktop is as it was | `rimokon screen off` if anything is left |

### A call on this computer

[Pausing the TV during a call](using-beam.md#pause-the-tv-during-a-call) has only been tried with simulated TVs and a stand-in for `pactl`. This needs Linux, the real TV and a real call, for which a browser is enough: many call services have a page to test the microphone, and two tabs or a phone can join the same call. Write `pause = true` under `[calls]` in `config.toml`, and see that `rimokon doctor` says that `rimokon mpris` runs. Record the TV's model and webOS or Android version, and what `rimokon logs -n 20` says after each.

| Do | You should see or hear | Put back |
|---|---|---|
| Before it: `rimokon doctor`, once with nothing using the microphone and once during a call in the browser | `records now: nothing`, and then the browser's name with *(a call)* | Nothing |
| `rimokon cast <a video of yours>`, then begin a call | The video pauses about two seconds after the browser takes the microphone. The player in the desktop shows it paused | Nothing |
| End the call | About four seconds later the video plays on from the same place | Nothing |
| Again, and during the call press Play on the TV's own remote, then end the call | The video plays during the call, and nothing happens at its end | Nothing |
| Again, and during the call turn the TV off. End the call | The TV stays off. The log says that what played isn't as the call left it, or that the TV doesn't say whether it's still paused | `rimokon on` |
| The same call over the TV's own Netflix or Prime Video, on an LG with webOS 7 or newer, a Fire TV, an Android TV with network debugging or a Roku | As with the cast. Note each app that isn't paused: it may not say that it plays | Leave the app |
| The same on an LG with webOS 6 or older | Nothing happens. The log has no line about the call, as that TV doesn't say what Netflix does | Leave the app |
| There, `rimokon youtube <a link>`, then a call | The video pauses, and plays on afterwards. Note how long the TV shows that a device has linked | Leave the app |
| There, open YouTube with the TV's own remote and play something, then a call | The same. If nothing happens, record that: an LG names its screen to Rimokon only sometimes | Leave the app |
| The last two on a Samsung | The same. `rimokon doctor` says that only YouTube says whether it plays. If nothing happens, record the model and its year: where a Samsung names YouTube's screen is known from other people's notes only | Leave the app |
| On a TV of the kind `dlna`: send it a video from a phone, with an app that plays on DLNA TVs, then a call | The video pauses, and plays on afterwards from the same place. If it doesn't, record the TV's model and the app | Stop it on the phone |
| A call of three minutes, so that the TV's screen saver comes (an LG's came after 2 to 2.5 minutes), once over a cast and once over an app | The video is still paused afterwards, and plays on. Note it if the screen saver stays | Press a key |
| Begin a call while only the computer's own sound is on the TV (`rimokon cast --audio desktop`) | The sound goes on | `rimokon cast stop` |

## A TV away from home (#191)

These are for a TV that you reach over a private network ([how that works](using-beam.md#away-from-home)). Ask the TV's owner first. Try it with a subnet router, and with a TV that has a tailnet address of its own. Check that:

- pairing works, and a No at the TV is said,
- after the network was gone for a moment, or the way to the TV has changed, commands still go to the same TV by its name,
- the volume and the apps work,
- a pairing that failed leaves no key behind that's used later,
- `via` is right in `rimokon status --json`. On a Mac, leave `remote` out: `via` is `tailscale` there too, for a tailnet address, for a name that ends in `.ts.net` and for a TV behind the subnet router,
- Rimokon searches for nothing, sends no wake packet, and opens no port for casts or a screen,
- with `wake_relay`, `rimokon on` turns the TV on through your saved SSH alias, and says so when the computer at home refuses the login,
- the TV can't reach the laptop, also while the laptop controls it,
- at home, with the VPN off, everything works as usual.

Then with the laptop away, on a phone's hotspot for example:

| Do | You should see |
|---|---|
| `rimokon doctor` and `rimokon status --json` | The doctor names the route, and `via` is `tailscale` |
| `rimokon vol`, ten times, and once more right after the VPN connects | The number each time. Record how long each takes, as a TV away has three seconds longer to answer than one at home |
| `rimokon cast <link>` with a link straight to an MP4 file over `http`, then one over `https`, to a DLNA TV and to a Cast device | The TV plays it. Record what the TV does with each. If Rimokon says that the player didn't answer, its answer came from another port and the subnet router dropped it. Run `rimokon cast quit` and try it again after casting one file at home |
| The same with a link that leads on to another address | The TV plays it, as it follows such a link by itself |
| `rimokon cast <link to a radio station>` | It plays, and can't be jumped in |
| `rimokon cast film.mkv`, `rimokon present photos`, `rimokon test-screen` and `rimokon message hello` | Each is refused at once, with the reason |
| `rimokon off`, wait a minute, `rimokon on` | Without `wake_relay` it says how to set up a computer at home. With it, the TV comes on |
| Give the TV another address in the router, then `rimokon vol` | It says that it can't look for the TV from away |
