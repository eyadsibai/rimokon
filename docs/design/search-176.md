# Where search lives (#176)

**Not decided: a proposal of 2 January 2027.** It changes no command. [The guide](../using-beam.md#searching-from-your-computer-or-phone) says what Rimokon can search on which TV today, and how each was tried.

## The proposal

There is no new command. Each search stays where its results appear:

- `rimokon youtube search` lists YouTube's videos on this computer. With `--on-tv`, an LG shows them.
- `rimokon library search` looks in your own Jellyfin, Plex or DLNA server.
- `rimokon type` types into a search that's open on the TV.
- `rimokon gridtype` does the same where an app on an LG has letters of its own.

## Why not one `rimokon search`

We know of no TV that takes one search for every app. `rimokon search APP QUERY` would have to open that app's search first. We know one app that takes the words in the link that opens it: YouTube on an LG. In every other app Rimokon would have to press the arrows and OK to get to its search, through screens that change. Plex got a new keyboard in November 2026, for example. So the command would refuse most apps on most TVs. What it could do, the four commands do today.

## What each kind of TV could do

| TV | Today | What more would take |
|---|---|---|
| LG | YouTube's results on the TV, text where the TV's own keyboard opens, and the letters of Plex, Prime Video and Shahid | For each app, a link that opens its search with the words in it. We know of none but YouTube's. The open-source edition of webOS has [a search service](https://webosose.org/docs/reference/ls2-api/com-webos-service-unifiedsearch), but its page doesn't say that LG's TVs have it, or that another device may ask it |
| Android TV and Google TV | `rimokon key search` presses the key for the TV's own search, and `rimokon type` types there | One command could do both. In 2017 Google showed app makers [an `adb` command](https://android-developers.googleblog.com/2017/10/video-playback-with-google-assistant-on.html) that searches the TV for a title. We haven't tried it. The TV's own search shows what's in an app only if [the app's maker offers it](https://developer.android.com/training/tv/discovery/searchable) |
| Roku | The same two commands, for Roku's own search | One command could do both by pressing the keys. We don't know whether a Roku takes the words in one step: Roku's pages for developers didn't open for us |
| Samsung | Nothing. Rimokon doesn't type on a Samsung | Typing into the TV's own keyboard, for which [samsungtvws](https://github.com/xchwarze/samsung-tv-ws-api/blob/5a2f4c5ab20b14cf9de03e2e7c394aae3aa5cc8e/samsungtvws/remote.py) has a command. We haven't tried it |
| Chromecast and Nest displays, other TVs with DLNA, and TVs over HDMI-CEC | Nothing | Nothing. They take a video or a key, and no text |

The TV's own search on Android TV and Roku is the one thing here that could be easier. If somebody asks for it, it can be an option of `rimokon type`, and still no new command.

## For the owner

May search stay in these four commands, without a `rimokon search`?
