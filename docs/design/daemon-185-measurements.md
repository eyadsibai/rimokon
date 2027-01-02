# What a background service would save (#185)

**Not built, as decided on 2 January 2027.** Rimokon gets no background service through which all its programs talk to the TV, and no file in which they share what the TV last said. Most of what a service would save came from a few smaller changes instead ([#920](https://github.com/eyadsibai/rimokon/pull/920)). This is the study behind that, from 25 and 26 December 2026. All of it ran against simulated TVs, nothing against a real one. [A short page](daemon-185.md) says what would have to be decided if the service comes back.

## In short

- With a remote open, Rimokon uses about a quarter of a percent of one processor core. With only the bar it's less than a tenth of a percent.
- What cost the most was starting the program, again and again. A start takes about a third of the processor time that it took before.
- A key through an open remote already gets to the TV as fast as a service could send it. Only single commands would be quicker: key bindings, scripts and media keys.
- A shared file saved nothing with only the bar open, and it said that a TV was on after it had been turned off.

## What was measured

Casting has a background service of its own, and this study isn't about that one. For each look at the TV, the bar and the windows start the program `rimokon`: it connects, asks and ends. A few more programs stay while something is open, and they are named below. So there are two questions. What does all that take while nobody presses anything, and how long does a button take?

Three things can be open:

- **The bar**, with its panel closed. It asks for the status every 30 s. It also keeps `rimokon mpris` running for the media keys, which looks at the TV every 10 s while it's on. This is what runs all day.
- **The bar and a remote.** The remote's window asks for the status every 5 s and for the apps once a minute. It keeps an open remote (`rimokon pipe`), a program that hears what is being cast, and with that the casting service.
- **All:** the bar, two remotes, and the page on a phone, which asks every 4 s.

## A minute in which nobody presses anything

"Before" and "after" are without and with #920. "Service" is an estimate, added up from measured parts.

| TV | Open | Processor time: before | After | Service | New connections to the TV: before | After | Service |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| LG | bar | 127 ms | 36 ms | 30 ms | 16 | 13 | 0 |
| | bar, remote | 402 ms | 125 ms | 30 to 60 ms | 40 | 28 | 0 |
| | all | 1248 ms | 312 ms | 100 ms | 94 | 82 | 0 |
| Samsung | bar | 116 ms | 40 ms | 20 ms | 24 | 20 | 2 to 4 |
| | bar, remote | 370 ms | 141 ms | 40 ms | 61 | 73 | 12 to 24 |
| | all | 1159 ms | 350 ms | 100 ms | 141 | 183 | 12 to 24 |
| Android TV | bar | 144 ms | 52 ms | 25 ms | 8 | 6 | 0 |
| | bar, remote | 473 ms | 165 ms | 25 to 60 ms | 20 | 14 | 0 |
| | all | 1389 ms | 420 ms | 100 ms | 47 | 41 | 0 |
| Roku | bar | 117 ms | 35 ms | 20 ms | 16 | 14 | 2 to 4 |
| | bar, remote | 425 ms | 140 ms | 60 ms | 70 | 58 | 12 to 30 |
| | all | 1255 ms | 325 ms | 120 ms | 154 | 142 | 12 to 30 |

600 ms in a minute is one percent of one processor core.

- An LG and an Android TV tell an open connection what changes, so a service wouldn't have to ask them. A Samsung and a Roku say little by themselves, so it would have to go on asking.
- A Samsung gets more connections with a remote open than before. Its open remote is new, and asks every 2 s whether the TV is on, as the one for a Roku does.
- A Roku gets a new connection for each request on purpose, so that no key is ever sent twice.
- The phone's page makes 15 more in a minute, from the phone to this computer. They aren't in the table.

The same minute in wake-ups and memory, from the kind of TV with the least to the one with the most:

| Open | Wake-ups: before | After | Memory: before | After |
| --- | ---: | ---: | ---: | ---: |
| bar | 1,764 to 2,180 | 940 to 1,414 | 7 MB | 2 MB |
| bar, remote | 5,217 to 10,311 | 4,642 to 7,062 | 20 to 28 MB | 9 to 13 MB |
| all | 19,032 to 28,763 | 12,683 to 17,988 | 35 to 51 MB | 21 to 28 MB |

A wake-up is a program that waited for something and went on. The memory is what the programs that stay have for themselves, without what they share with others.

## How long a button takes

From the press until the simulated TV has the key, in ms: the middle of 120 presses, and the time within which 95% of them were done. The rows with 10 ms have a network that takes that long there and back, about as a good Wi-Fi does.

| TV | Network | One command | Through an open remote |
| --- | --- | ---: | ---: |
| LG | no delay | 12.0 / 15.2 | 0.3 / 0.6 |
| | 10 ms | 110 / 113 | 5.3 / 15.5 |
| Samsung, before | no delay | 10.4 / 12.9 | it had none |
| | 10 ms | 78 / 81 | it had none |
| Samsung, after | no delay | 5.8 / 7.9 | 0.2 / 1.2 |
| | 10 ms | 73 / 74 | 5.2 / 5.3 |
| Android TV | no delay | 262 / 265 | 0.2 / 0.3 |
| | 10 ms | 319 / 324 | 5.2 / 5.4 |
| Roku | no delay | 9.9 / 13.0 | 1.3 / 2.2 |
| | 10 ms | 66 / 75 | 37 / 40 |

- LG, Android TV and Roku were measured before #920 only. Their single commands have the same cheaper start as Samsung's.
- Samsung's times through an open remote are those of the first key, in 20 remotes that had just been opened. Rimokon leaves a Samsung 200 ms between two keys, as the TV needs that to take them all, so a key that comes sooner waits. Of 120 keys with 60 ms between them, each took about 140 ms.
- When a Samsung has said nothing for a quarter of a second, its open remote first asks whether it still answers. That's one more exchange, so a key takes about 15 ms with the 10 ms network. That's also what the check below says for a Samsung, as it leaves 300 ms between two keys. Without the question, a TV that hung for a while would do the keys late.
- 250 ms of an Android TV's 262 are a pause that Rimokon makes after connecting, as the TV can lose a key that comes too soon.
- The first key after five quiet minutes was as quick: 0.2 to 2.2 ms with no delay.

## What was changed instead (#920)

- The program prepares its tables and text patterns when they're first needed, not at every start. `rimokon version`, which does nothing else, went from about 8 to about 3 ms of processor time.
- `rimokon status --json` starts no second program any more. It went from about 20 to about 5 ms of processor time.
- `rimokon mpris` takes what a status has just learnt, and then doesn't ask the TV for 10 s.
- The phone's page starts no programs any more to ask what's being cast and presented.
- A Samsung has an open remote too.

## Tried and dropped: a shared file

Each look at the TV went into a file, and whoever asked within 3 s got the same answer.

- With only the bar open it saved nothing: 121 ms instead of 120 in a minute with an LG, and 16 connections both times.
- With one remote it saved 6 to 10% of the connections, and little or no processor time.
- With all open it saved a fifth to a quarter of the processor time, and a third to a good half of the connections.
- **It said what was no longer so.** 1.5 s after `rimokon tv off`, the bar's next look still said that the TV was on. A volume changed at the TV was wrong for 3.1 to 3.4 s. Without the file, the next look was right.

Each command that changes something would have to delete the file, and a change made with the TV's own remote would still be shown late.

## What a service would still bring, and what it would cost

It would bring:

- Single commands that take about as long as a key through an open remote, and a few ms for the program's start.
- No new connections to an LG or an Android TV while nobody presses anything.
- What changes on an LG or an Android TV at once in the closed bar, which now takes up to 30 s to see it.
- With only the bar open, up to half of the processor time that's left. With more open, more than half of it.

It would cost:

- A lot of work: starting and stopping it, updating it while it runs, several TVs, the speakers, a private socket, and every window as its client, on Linux and on the Mac.
- When it hangs, everything stands still. After an update, a new program can meet an old service.
- It holds a connection to the TV all the time, and some TVs allow only a few.
- Every command has to work without it too, so all of today's code stays.

## What a simulator doesn't show

- It answers in well under a millisecond, as it's on the same computer. A TV on Wi-Fi takes a few milliseconds for each exchange, and now and then a hundred or more. The rows with 10 ms show the first, not the second.
- A TV's processor is slow at setting up an encrypted connection. That's in none of the numbers.
- **Whether many short connections bother a real TV.** That would be the one good reason to look at a service again.

## How it was measured, and how to do it again

Each number for a minute comes from one run of five minutes, which began 5 s after everything was open. It had two processor threads of an AMD Ryzen 9 8945HS, at the lowest priority (nice 19), while other work ran on the other threads. The four kinds of TV ran side by side on those two, while the harness takes one after the other. A stand-in for the windows asked as often as they do, so what the bar and the windows take themselves isn't in the numbers. The shared file, and the times of a button before #920, were measured first, with four threads.

[The harness](../../core/internal/contract/speed/idle_test.go) is part of the contract tests. It needs Linux, and no TV: it makes a network of its own that has only loopback. Each ordinary test run opens everything once, to see that it still works. To measure, take a time when the computer has nothing else to do, and build the program as for [the table of commands](../performance.md#repeat-it). Then:

```sh
cd core
# What stays open, 300 seconds of each row: an hour
RIMOKON_BIN=/tmp/rimokon-speed/rimokon RIMOKON_MEASURE_IDLE=300 nice -n 19 taskset -c 0,1 go test -count=1 -timeout 90m -v -run TestIdle ./internal/contract/speed
# Commands and keys, 120 of each, in a network that takes 5 ms each way
RIMOKON_BIN=/tmp/rimokon-speed/rimokon RIMOKON_MEASURE_SPEED=120 RIMOKON_MEASURE_DELAY=5ms nice -n 19 taskset -c 0,1 go test -count=1 -timeout 30m -v -run TestSpeed ./internal/contract/speed
```

Both end with a table. `-run TestIdle/Roku` measures one kind of TV, in a quarter of the time. The slower network needs `tc` from iproute2.

## The study before this one

On 23 December 2026, v0.13.0 was compared with a small service that was written for the test, for LG only. With the bar alone it brought a mute from 14.4 to 1.5 ms and the wake-ups from 3,138 to 320 in a minute, and it kept 15 MB of memory. That study advised trying the shared file first. But it had measured two windows that ask one second apart, which is the best case for the file. It had left out `rimokon mpris`, and it hadn't looked for wrong answers. Its text, its harness and the small service are in the history: commit `a1af399ee` has the last version.
