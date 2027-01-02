# A background service (#185)

**Not built, as decided on 2 January 2027.** It may come back later. [The study](daemon-185-measurements.md) has the numbers, and what was changed instead. Casting has a background service of its own already, and this page isn't about that one.

## What was proposed

1. One description of what a TV and a speaker say, for every part of Rimokon: what's known, how old it is, and what isn't known.
2. `rimokon status --json --cached` for the windows. Those that ask within two seconds would share one answer, through a private file.
3. If that wasn't enough, a service for each user that keeps the connections. The windows would talk to it over a private socket, and every command would still work without it.

## Why not

Most of the cost was the start of the program, and a start is cheap now. The keys of an open remote are already as fast as a service could send them. The shared file was tried: it saved nothing with only the bar open, and it said that a TV was on after it had been turned off.

## If it comes back

First find out whether many short connections bother a real TV. That would be the best reason for a service, and no simulator shows it. Then decide:

- **Its start and its end.** What starts it, when it ends by itself, and how an update replaces it while a key is held or something plays.
- **Samsung and Roku.** They say little by themselves, so a service has to go on asking them. How often, and only while somebody looks?
- **Life without it.** Every command works alone today. That has to stay so, also while the service hangs. And nothing may be sent twice because nobody knows whether the first one arrived: no key, no step of the volume, no text and no link.
- **Several TVs and speakers.** Which TV a window means once another one has been picked elsewhere, and which volume it changes when a speaker belongs to the TV.
- **Who may talk to it.** Only programs of the same user, over a private socket. Pairing keys, texts and links stay out of command lines and logs.
- **The media keys.** `rimokon mpris` shows the player on the desktop today. There can be only one.
- **The Mac.** At the same time, or later.
