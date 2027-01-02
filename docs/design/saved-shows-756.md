# A button for a film, a series or a clip (#756)

**Built and tested on simulators. No title was asked of a real TV yet.** This page says what a button asks each TV for, why, and what isn't known. The table and the design are from 25 December 2026, before anything was built. Both were brought up to date on 2 January 2027. [The guide](../using-beam.md#a-button-for-a-film-a-series-or-a-clip) says how to use it.

You save a title from its link and give it a name. The name is a button on every remote. It also works in a scene, on the command line and in the Linux palette. Where Rimokon knows a way, it asks the TV's app for the title. Where it doesn't, it opens the app and says so.

## What the TV is asked for

**Asked** means that Rimokon asks for the title. **App only** means that it opens just the app, since it doesn't know a way. The letters are [the sources](#sources). "Reported" is what somebody else published about their own TV. It is not our test.

| Service | LG webOS | Android TV, Google TV | Samsung Tizen | Roku |
|---|---|---|---|---|
| Netflix | **Asked** for a film. The launcher gets the film's number the way Connect SDK sends it. Reports about it conflict. [L1, L2, L3]<br>**App only** for a series or an episode. Another program sends those as a `/watch/` address. Nothing is reported about what opened. [L4] | **Asked.** `netflix.com/title/ID?source=30`. Reported to open the title, and something else without that ending. One report says that a plain title link is ignored. On one Google TV `/watch/ID` is reported to open Netflix. Nobody saw the page there, since Netflix blocks screenshots. [A1, A3, A6] | **App only.** Tizen 9 is reported to open Netflix and ignore the title. Older ones are said to follow it. Another program first asks over DIAL, as a phone's cast button does, and lists that as working. Rimokon can't do that on a Samsung yet. [S2] | **Asked**, when you said whether it's a film, a series or an episode. Channel 12, with the ID and the kind. A link doesn't say the kind, so Rimokon doesn't guess it. [R0, R1, R2] |
| YouTube, a video | **Asked**, as `rimokon youtube` does. That plays on a real LG. | **Asked.** `youtube.com/watch?v=ID`. Reported to work. [A1, A3] | **Asked.** `DEEP_LINK` with `v=ID`. Older ones are said to follow it. [S1, S2] | **Asked.** Channel 837, with the ID. Reported to work. [R3] |
| YouTube, a playlist | **App only.** Not looked into yet. | **App only.** Not looked into yet. | **App only.** Not looked into yet. | **App only.** Not looked into yet. |
| Disney+ | **App only.** No report found. | **App only.** `/play/ID` is reported to open the app, which then asks who's watching. What comes after that isn't said. Another program uses `/browse/entity-ID` and says that it was checked on a real device. Home Assistant only opens the app. [A3, A4, A1] | **App only.** Tizen 9 is reported to ignore the title. [S2] | **Asked** for a film from a `/video/` link, when you said that it's a film. Two films are reported. [R4]<br>**App only** for the rest. Another program sends the last part of any link. Nothing is reported about what opened. [R5] |
| Prime Video | **App only.** No report found. | **App only.** `app.primevideo.com/detail?gti=ID` is reported to open the app and load. Another program uses it and says that it was checked on a real device. On a Fire TV `watch.amazon.com/detail?gti=ID` opens the title, and the 26 characters from the website give an error. One list says that only the app opens. [A3, A4, A5, A7] | **App only.** Mixed reports. [S2, S3] | **App only.** Channel 13. Other programs send the ID. Nothing is reported about what opened. [R1, R5] |
| Shahid | **App only.** No report found. | **App only.** No report found. | **App only**, if the TV lists it. Rimokon knows no ID of its app there. | **App only**, if the Roku lists it. Rimokon knows no channel of it. |
| Plex | **App only.** No report found. | **App only.** Another program uses `watch.plex.tv/movie/NAME`. A title in your own library needs your server's identity and a key, and some versions of the app fail then. [A4, P] | **App only.** No report found. | **App only.** Channel 13535. Another program sends the title's name. Nothing is reported about what opened. [R5] |

A TV never says that the title opened. An LG and a Roku say that they took the request. An Android TV's remote protocol says only when the TV refuses one, and a Samsung says nothing. So the button says "Asked Netflix to open it", and never that it plays.

## What doesn't work

- **The example in the issue.** A series in Netflix or Shahid opens only the app on an LG and on a Samsung.
- **Prime Video, Shahid and Plex open only as apps, on every TV.** So does Disney+, except for a film on a Roku.
- **Nothing was tried on a real TV.** Simulators took each request and showed that it has the right form. They can't show what a service's app does with it. On Google's Android TV emulator, Rimokon opened YouTube, without a video.
- **An LG that was off.** In Quick Start+ standby a real one took a cast and played it with the screen off, so Rimokon turns the TV on first, and asks for the title once the TV says that it's on. The simulated one opens it then. On a real one this wasn't tried. What the TV shows while it starts could come over the app.
- **An Android TV in standby.** Rimokon sends the request without turning the TV on. What a real one does isn't known.
- **A profile choice.** An app that asks who's watching can forget the title after it. That is up to the app.
- **The palette and Home Assistant.** A palette row can't say why a show didn't open, only that it didn't. A scene that Home Assistant starts doesn't set the app's startup volume. It turns the TV on only with `on`. Without that, a show for an LG that's off fails.
- **Recurring schedules and activities** refuse `show`. Both take only a short list of actions: a schedule because nobody is there, and an activity because it has to put everything back.
- **A Fire TV** is asked for a YouTube video only, as `rimokon youtube` does. For every other title, only the app opens.
- **A Chromecast** plays a YouTube video with `rimokon youtube`. It has no app buttons, and so no shows.

## As it was built

1. **Saving.** `rimokon shows add family` asks for the link and doesn't show it. A script gives it on stdin. What a Share button copies can have words before the link, and the link on the next line. Rimokon takes the line that has the link, drops the words, and leaves nothing of the paste to the shell. Brackets, a full stop, an emoji, or the marks that nobody sees in an Arabic message can touch the link. They are dropped too. It refuses two links, since nobody knows which was meant, and a link that was cut short with "…", since its number would be another title's.
2. **The link is never looked up.** Rimokon takes the service's public ID out of it and drops the rest, such as tracking, a session or a start time. It opens no web page and follows no short link. Only the services' own addresses count, over HTTPS. A link with a login, a port or an escaped path separator in it is refused. No message and no log quotes a link.
3. **In the settings** a show is a table, `[show.family]`, with the `service` and the `id`. The ID has all that the link says, also where no TV can be asked for it yet. A button that you save today works once there's a way. The ID is checked again each time the settings are read.
4. **`rimokon shows`** lists the shows, and `rimokon shows remove family` forgets one. A name that's taken is refused before the question comes. Commands at the same moment wait for each other, and the rest of your file stays as it is.
5. **`rimokon -t den show family`** opens it. A scene has the same line. All the names in a scene are checked before its first line runs.
6. **The buttons** come from `shows` in `rimokon apps --json` and `rimokon status --json`, in the order of your settings. Each has its name, its service, and whether only the app opens. The ID isn't there. A remote sends only the name back.
7. **Each driver keeps its own way of asking.** What a kind of TV can be asked for is one fact in `device.Kind`, and the command, the buttons, the scenes and the palette go by it.
8. **On an Android TV** the link is made anew from the ID. Over network debugging only the service's own app may take it. [A2] The remote's protocol has no way to say which app, so there only the service's canonical address is sent.
9. **Where only the app opens**, the button says it: "Opening Netflix. Choose the title there. Rimokon doesn't know a way yet to open it directly on this TV." If saying the kind would help, it says that instead. It opens no browser and no store. If the TV doesn't have the app, Rimokon names it and opens nothing else.
10. **The palette** offers the shows after each TV's apps, by the same rule and in the same words as the buttons. Its row says before you choose that only the app opens. A scene that you reviewed for Home Assistant has the title in it, so another title under the same name has to be reviewed again.

What you read when it can't open:

| What happened | What Rimokon says |
|---|---|
| An LG or a Samsung is off, or in standby | "the TV is off: turning it on". It waits up to a minute |
| An LG answers nothing, and its MAC address isn't known, or YouTube has a startup volume | That the TV isn't reachable, and to try `rimokon on` |
| The TV took the request and didn't answer | After 15 seconds, on an LG: "the TV didn't answer" |
| The app isn't there | Its name, as in "the TV doesn't have Netflix" or "the TV couldn't open Netflix" |
| A Samsung doesn't say which apps it has, and the show is on Shahid | "this TV can't list its apps, so Rimokon can't find Shahid on it" |
| The name isn't saved | "no such saved show; see rimokon shows" |

## The links that are taken

| Service | Addresses | Where the form is known from |
|---|---|---|
| Netflix | `/title/N`, `/watch/N`, and `jbv=N` on the page that the title is open on | [F], [W] P1874, links in public code |
| YouTube | `watch?v=`, `youtu.be`, `/shorts/`, `/live/`, `/embed/` and `playlist?list=` | YouTube's own addresses |
| Disney+ | `/video/ID`, `/browse/entity-ID`, `/play/ID`, `/movies/NAME/ID`, `/series/NAME/ID` | [F], [W] P13902, P7595, P7596 |
| Prime Video | `primevideo.com/detail/ID`, `app.primevideo.com/detail?gti=ID`, `watch.amazon.com/detail?gti=ID`, and on Amazon's stores `/gp/video/detail/ID` and `/dp/ID` | [F], [W] P14440, P14462, P8055, [V], links that people published |
| Shahid | `/series/NAME/series-N`, `/shows/…`, `/movies/…` and the player's pages | [F], [Y] |
| Plex | `watch.plex.tv/movie/NAME`, `/show/NAME`, and a season or an episode of it | [F] |

A language or a country before these is fine. Nobody pressed a Share button for this page. Posts show what Prime Video's copies: a line of words, then the link. Disney+ says that its Share button copies a link, and not what it looks like. [D]

Refused, since they name no title: a channel, a live stream without a fixed video, your "Watch later" list, a shelf of films, a service's front page, and a page on your own Plex server.

## Try it on your TV

A report from a real TV is what's missing most. Use a title that anybody may know about. For each, note the TV's model, the app's version and what came up: the title, the app's first page, a choice of profiles, or nothing. Then [tell us](https://github.com/eyadsibai/rimokon/issues/new?template=tv_report.yml).

**What Rimokon asks for today.** Save a title, leave another title open in the app, and run `rimokon -t =den show family`. Do it again from the TV's home screen. [The steps for an LG and for the others](../testing-on-a-real-tv.md#saved-shows-on-lg) are on the page about real TVs.

**What it might ask for later.** These send a form that somebody reports, or that nobody has tried. The command line shows it to other programs on your computer, so take a public title.

| TV | How to send it | Which forms |
|---|---|---|
| Android TV | `rimokon -t =den app 'LINK'` | `https://app.primevideo.com/detail?gti=…`, `https://watch.amazon.com/detail?gti=…`, `https://www.disneyplus.com/play/…`, `https://www.disneyplus.com/browse/entity-…`, `https://watch.plex.tv/movie/…`, and a series' page on shahid.mbc.net |
| LG | `rimokon -t =den app "Disney+" --params '{"contentTarget": "LINK"}'` | The same links, with each service's app |
| Roku | `curl -d '' 'http://ADDRESS:8060/launch/CHANNEL?contentId=ID&mediaType=movie'` | Prime Video is channel 13 and Plex 13535. Use `series` or `episode` where it is one |
| Samsung | Rimokon has no command for it yet | None |

## Decisions for the owner

1. **"Say so once".** The issue asks for it where only the app opens. It was built as once for each press, so that somebody else in the family reads it too. The other reading is once for each show and TV. Recommended: keep it as it is.
2. **Trials on other TVs.** They need an Android TV, a Samsung and a Roku. [#82](https://github.com/eyadsibai/rimokon/issues/82) is about a real Android TV and [#270](https://github.com/eyadsibai/rimokon/issues/270) about Samsung. No open issue is about a Roku. Recommended: move the trials there, open one for the Roku, and close #756 once an LG was tried.

## Sources

Read between 25 December 2026 and 2 January 2027. An update of an app can change what it does.

**LG**
- **L1** [Connect SDK](https://github.com/ConnectSDK/Connect-SDK-Android-Core/blob/master/src/com/connectsdk/service/WebOSTVService.java#L585-L602), LG's library for phone apps, opens a Netflix title with `contentId` at the top and in `params`. It shows what is sent. It doesn't show what opens.
- **L2** [snabb/webostv](https://github.com/snabb/webostv/blob/master/mapps.go#L195-L255) sends the same for Netflix.
- **L3** [One report](https://github.com/hobbyquaker/lgtv2/issues/25) and [another with other contents](https://github.com/merdok/homebridge-webos-tv/issues/335) differ on what works.
- **L4** [smartest-tv](https://github.com/Hybirdss/smartest-tv/blob/HEAD/src/smartest_tv/_engine/drivers/lg.py) sends Netflix a `/watch/` address instead.

**Android TV**
- **A1** [Home Assistant's page on the Android TV Remote](https://www.home-assistant.io/integrations/androidtv_remote/#launching-activities) lists links for Netflix titles and YouTube videos. For Prime Video, Disney+ and Plex it has one that opens the app.
- **A2** [Android's page on testing links](https://developer.android.com/training/app-links/create-deeplinks#testing-filters) shows how a link is given to one app.
- **A3** [couch-tv](https://github.com/Seagey/couch-tv/blob/HEAD/bridge/DEEPLINKS.md) has a table of what opened on one Google TV. It also says that opening an app by its package through the Play Store did nothing there. That is how Rimokon opens an app without network debugging.
- **A4** [multistream](https://github.com/renaudallard/multistream#readme) opens titles of Disney+, Prime Video, Netflix and Plex from another app on the TV.
- **A5** [rpi-media-app](https://github.com/vitorbaptista/rpi-media-app/blob/HEAD/FIRETV.md) describes Prime Video on a Fire TV Cube.
- **A6** [tv-town-launcher](https://github.com/NareshJagriya/tv-town-launcher/blob/HEAD/app/src/main/java/com/nareshjagriya/tvtown/AppLinks.java) says that Netflix ignores a plain title link.
- **A7** [streamhub](https://github.com/walkeryan/streamhub/blob/HEAD/docs/DEEPLINKS.md) keeps a list from other people's reports.

**Samsung**
- **S1** [A Samsung client](https://github.com/ollo69/ha-samsungtv-smart/blob/master/custom_components/samsungtv_smart/api/samsungws.py#L1130-L1178) shows how a title is sent. The app decides what to do with it.
- **S2** smartest-tv's [table](https://github.com/Hybirdss/smartest-tv/blob/HEAD/docs/reference/deep-link-support.md) and its [issue about Tizen 9](https://github.com/Hybirdss/smartest-tv/issues/8). The table calls itself anecdotal.
- **S3** [Notes on one model](https://github.com/MankhongGarden/samsung-tizen-tv-home-notes#3-deep-linking-into-a-title-prime-video-and-youtube-via-cast) open a Prime Video title from a program on the TV itself. That isn't what Rimokon can send.

**Roku**
- **R0** Roku on [its control protocol](https://developer.roku.com/dev/docs/external-control-api) and on [opening a title](https://developer.roku.com/dev/docs/implementing-deep-linking). Each channel chooses its own IDs.
- **R1** [A discussion among developers](https://forum.developer.roku.com/t/deep-linking-to-amazon-video-and-hulu/7783) shows a Netflix episode, and Prime Video without usable values.
- **R2** [A Roku client](https://github.com/zakwht/roku/blob/main/docs/api.md#L181-L183) has a Netflix series as its example.
- **R3** [YouTube on a Roku](https://community.home-assistant.io/t/getting-youtube-video-id-to-cast-to-roku/119796), with the channel and the ID that Rimokon sends.
- **R4** [Disney+ on a Roku](https://www.virtu.is/p/frozen-buttons-launching-disney-movies-on-roku-with-automator) reports two films, opened by the ID in their `/video/` links.
- **R5** [Roam](https://github.com/msdrigg/roam/blob/HEAD/Shared/Utils/Helpers.swift) turns many services' links into channels and IDs.

**Links**
- **D** [Disney+ on sharing](https://help.disneyplus.com/en-GB/article/disneyplus-en-ae-sharing-content).
- **F** The list of addresses that each service's own phone app opens, which it publishes at `/.well-known/apple-app-site-association`: [Netflix](https://www.netflix.com/.well-known/apple-app-site-association), [Disney+](https://www.disneyplus.com/.well-known/apple-app-site-association), [Prime Video](https://app.primevideo.com/.well-known/apple-app-site-association), [Shahid](https://shahid.mbc.net/.well-known/apple-app-site-association), [Plex](https://watch.plex.tv/.well-known/apple-app-site-association). It says what is a title on a phone. It says nothing about TVs.
- **P** Plex on [sharing](https://support.plex.tv/articles/share-and-report/), and [a report](https://forums.plex.tv/t/regression-android-tv-2026-19-1-breaks-deep-link-playback-app-opens-but-content-never-plays/944223) about its Android TV app.
- **V** Amazon tells film makers [which links to give out](https://videocentral.amazon.com/support/marketing/market-and-link-to-your-titles).
- **W** Wikidata's properties for the services' IDs, such as [P1874](https://www.wikidata.org/wiki/Property:P1874).
- **Y** [yt-dlp](https://github.com/yt-dlp/yt-dlp/blob/master/yt_dlp/extractor/shahid.py#L166-L170) lists the forms of Shahid's addresses.
