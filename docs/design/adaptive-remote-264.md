# What the Remote shows for what's on (#264)

**Built**, but for [what's left](#whats-left). This page says how it works now.

The name, the power, the volume, Back, Home and the ring of arrows are always there and always in the same place, as the [approved design](remote-controls.md#how-the-remote-should-feel) has them. What fits what's on right now stands beside them: YouTube's search, the TV's inputs, what plays, and who plays along with a speaker.

## Who decides

One piece of Go decides for every remote: [`core/internal/remotecontrol`](../../core/internal/remotecontrol/control.go). It's given a status that was read already, and never connects to a TV, asks it anything or sends it a key. `rimokon status --json --remote-controls` has its answer in `contextual`:

```json
{"mode": "youtube", "target": "living_room", "route": "tv", "controls": [{"action": "search_youtube", "enabled": true}]}
```

| What's on | How that's known | `mode` | `controls` |
| --- | --- | --- | --- |
| YouTube, on an LG, an Android TV, a Fire TV or a Roku | The TV says which app is in front, and that's YouTube's ID on this kind of TV | `youtube` | `search_youtube` |
| An input, on an LG or a Roku | The app in front is the one the TV shows an input with | `hdmi` | `inputs` |
| A speaker without a TV | The speaker said its volume, its mute or what it does | `speaker` | `volume_up` and `volume_down`, `mute` or `unmute`, `play` or `pause` on a Sonos, and `group` when another speaker is set up that it could play along with |
| Anything else | | `basic` | None |

A TV counts only when it's on, says what's in front, and its answer came from the address that the remote is for. Otherwise it's `basic`. So nothing is guessed: a Samsung TV, a TV over HDMI-CEC and a cast-only device don't say which app is in front, and keep the keys that every TV has. Rewind, play, pause and fast forward are among those, whatever is on.

## What plays

The title and the place of a video come from the TV's own word:

- **An LG** says them for YouTube only, and only over its open connection (`rimokon tv pipe`), which links to the TV's YouTube app while that's in front. Its status doesn't have them.
- **A Fire TV, and an Android TV** with network debugging, say them for any app that has a media session, in their status too. They name the app that plays, which needn't be the one in front. They give no length, and no place either when the app has none, as in a live broadcast. While the app that plays is the one in front, `playing` has `actions` too: which of `play`, `pause`, `stop`, `prev`, `next`, `rew` and `ff` the app says it takes. That's in the answer that's read anyway, so the TV isn't asked anything more. What the app calls its own buttons isn't read as part of it. The remotes' playback keys are always there, and don't follow this list. `rimokon tv playing` leaves it out, as it doesn't know which app is in front.

The Linux app and the Mac app show them with a bar to jump in the video, and the phone in a card with ten seconds back and forward. All three jump over that open connection, and only in a video with a known length, so not on an Android TV or a Fire TV, and not in an ad. None of them shows them while an input is on.

The Linux app and the Mac app have that connection open for the keys as long as the remote is open. The phone's server keeps it open while YouTube is in front and a page asks how the TV is. So the TV isn't asked more often for this. YouTube shows a notice on the TV for each new link. That's why the server waits a minute before it opens a connection again that ended, and why the phone's link has an ID of its own: with one ID for both, the phone and the computer's own remote would go on taking each other's place.

**A cast** has a card of its own, by the caster's word: its name, its place in the queue, its subtitles, ten seconds back and forward beside a bar, play or pause, next, stop, and a way to the queue. Without a known length there's no bar, and in a radio station and in a video that waits to start there's nothing to jump to. A cast on another TV says which one, and its buttons are for that TV. While a cast plays on this TV, what the TV says itself isn't shown a second time.

## Nothing moves the keys

People press the arrows, the volume and the playback keys without looking. So nothing that comes or goes may move them.

- On the phone everything that comes and goes stands after the keys.
- In the Linux app and the Mac app it stands above them, and takes its room from the touchpad. Where a window is too low for everything, the list of inputs and what a search found come first, then the cast, then this TV's own video. On Linux a cast without room for its bar still has its name and its buttons.

OK stays OK as well. A film that starts while a finger is on a key changes nothing about that key.

## An old answer brings nothing back

What's on can change while a status is on its way.

- Once a press here opens an app, an input or a scene, or another TV is picked, the buttons for what was on are gone. A status that was asked for before that doesn't bring them back.
- On the phone each set of buttons has a stamp for its TV, its app and the buttons themselves. A press brings the stamp along, and the server refuses one that's out of date. The command it runs names the TV or the speaker in full (`-t =living_room`), so another room can't get it.
- An answer that only changes a level leaves the buttons as they are, also under a finger.
- The list of inputs is asked for by a press only, and goes once the TV, or what's on it, is another.

## Who plays along

Sonos rooms and HEOS speakers can play together. `rimokon speaker group --json` says who does, by the speakers' own word, and `join` and `leave` change it. The remotes ask for it when somebody presses **Group**, and again after each change. The button is there only when another speaker of the same kind is set up. The volume stays that of the one speaker.

## What's left

- **The volume of a whole group.** One press changes one speaker.
- **The keys on an input.** They're the usual ones. Which of them reach a device behind the TV has to be tried on a real LG with one plugged in.

The tests are in [`core/internal/remotecontrol`](../../core/internal/remotecontrol/), [`core/internal/web`](../../core/internal/web/) (the phone), [`core/internal/contract/linuxapp`](../../core/internal/contract/linuxapp/) and [`macos/Tests`](../../macos/Tests/). They use simulators only.
