# Showing the screen in the TV's browser (#278)

**Not built.** `rimokon screen` already shows this computer's screen on an LG or Android TV, with Sunshine on the computer and Moonlight on the TV ([the TV as a wireless screen](../wireless-screen.md)). A page in the TV's browser would save installing Moonlight. But it would be a second way to do the same thing, it would need WebRTC, which Rimokon has no code for, and nobody has tried it on a TV.

What follows is the experiment of 22 December 2026. One browser on one computer sent the picture and received it. It shows what the encoding, the way between the two ends and the decoding cost there, and nothing about a TV.

## What it found

- With H.264, 1080p at 30 frames a second came through: 29.0 to 29.5 of them were seen each second, and 95% of them within 51 ms of being drawn.
- At 60 frames a second, H.264 gave 50 to 52 frames a second.
- VP8, which the browser takes by itself, gave about five frames a second at 1080p on the same three processor threads. So the codec matters as much as the way between the two ends.
- A TV's browser, the delay of taking the picture from the desktop, the quality of the picture and working with the mouse are open.

## How it was measured

[The experiment](webrtc-278/) ran Chrome 159 on Linux, on an AMD Ryzen 9 8945HS. Chrome had no window and no graphics card, and shared three processor threads (0 to 2, at nice 19) between both ends. One page had both of them, each with an `RTCPeerConnection` of its own. The browser encoded, sent (RTP) and decoded. The picture was drawn on a canvas: moving bars, a text and the frame's number. The sound was a tone. No desktop, microphone, speaker, TV or existing browser profile took part.

Both ends were in a network of their own, with no way out and no server but the experiment's: a page on 127.0.0.1, and an answer to STUN's question "which address do I have?". With loopback alone, Chrome offers the other end no address, and the two never meet. So that network has a second interface, which leads nowhere, with an address that's meant for documents. The experiment checks that the connection was made between exactly these addresses. Every run that counts used UDP, and asked STUN twice.

Each frame has its number in black and white blocks, with a checksum of four bits. The receiver reads it from the picture in `requestVideoFrameCallback`. The delay is the time from drawing a frame to that call, on the browser's one clock. So it has the drawing, the capture, the encoding, the way, the decoding and the reading of the number in it. It doesn't have a TV's panel, a real network, a desktop's capture or the sound's way out. "First frame" is the time from the offer to the first number that was read, looked for every 20 ms. The browser runs by then.

Each case was measured for six seconds after two seconds of warming up, three times, with a new browser profile each time. The table has the range of the three. A run needs 30 different frames to count. All 2,190 frames that were looked at had a number that could be read. The browser didn't say which encoder and decoder it used.

## Results

| Asked for | Codec | Drawn a second | Seen a second | Frames that count | First frame (ms) | Half within (ms) | 95% within (ms) |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| 1280 × 720, 30 a second | VP8 | 30.3 | 29.0–29.3 | 174–176 | 281–299 | 30.6–32.0 | 50.1–58.5 |
| 1920 × 1080, 30 a second | VP8 | 30.2–30.3 | 5.3–5.5 | 32–33 | 612–691 | 230.4–234.3 | 276.1–333.9 |
| 1920 × 1080, 30 a second | H.264 | 30.3 | 29.0–29.5 | 174–177 | 356–367 | 31.6–33.1 | 50.7–51.4 |
| 1920 × 1080, 60 a second | VP8 | 56.0–58.4 | 4.8–5.7 | 29–34 | 565–599 | 216.5–229.1 | 256.1–319.9 |
| 1920 × 1080, 60 a second | H.264 | 62.0–62.5 | 50.0–52.3 | 301–314 | 327–369 | 45.4–46.7 | 50.7–64.1 |

Every picture had the size that was asked for. H.264 was asked for by the codec preferences, and what arrived was H.264 with `profile-level-id=42001f` and packetization mode 1. Every run took Opus at 48 kHz for the sound, and 405 to 423 of its packets arrived. No packet was lost, of the picture or of the sound. The receiver held the sound back for 32 to 54 ms on average. Nobody listened to it, and whether picture and sound fit together wasn't measured.

One of the three runs with VP8 at 60 frames a second had only 29 frames that count. Its delays aren't in the table, the rest of it is. The 95% of both VP8 cases at 1080p rest on very few frames. All of this is small: three short runs on one computer.

## Run it again

It needs Linux, Node, Chrome or Chromium, `unshare` and `ip`. It downloads and installs nothing, needs no root, and uses neither your network nor your browser profile. From the repository:

```sh
docs/design/webrtc-278/run.sh --unit     # the tests of its helpers, without a browser
docs/design/webrtc-278/run.sh --smoke    # one short run, to see that it works
nice -n 19 taskset -c 0-2 docs/design/webrtc-278/run.sh --repeat
nice -n 19 taskset -c 0-2 docs/design/webrtc-278/run.sh --high-fps --repeat
```

`CHROME=/path/to/chromium` picks another browser. `--pure-loopback --smoke` shows that two ends with loopback alone don't meet, and fails. Each run prints one line of JSON, with what the browser says about the connection and the codecs. A run with too few frames prints what it has, and the command ends with an error.

## If it comes back

These have to be found out first, on one TV, at 1080p with 30 frames a second, H.264 and Opus:

- Whether the TV's browser plays it at all: a page from this computer (its certificate too), finding each other, starting to play by itself, the full screen, the screensaver. Rimokon can open a page on an LG. Many Android TVs have no browser, and a TV that only takes casts needs something else.
- Whether the TV's own decoder does the work, how sharp a text is, and whether 60 frames a second or 4K are possible.
- What sends the picture. The browser did it here. FFmpeg can send it too (WHIP), which wasn't tried, and neither was encoding on the graphics card. A library for it would be one more dependency, and a small program of its own one more thing to install.
- The real delay, from the desktop to the TV's picture over Wi-Fi, and the sound with it.
- Who may watch. The page shows the whole desktop: one invitation, which only the chosen TV can use, once and for a short time, and which ends with the stream. The experiment's page has nothing of the kind.
