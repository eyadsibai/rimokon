# Move Plex playback between TVs

**Approved on 2 January 2027**, all of it for v0.14.0. Built and tested with simulators. No real Plex account and no real Plex app has been tried yet: [the steps for that](../testing-on-a-real-tv.md#plex-with-your-own-account-141) are for the owner. The [end of this page](#what-was-decided) has the decisions and where the program differs from this design. [The guide](../using-beam.md#your-plex-account) says how to use it. What follows is the proposal as it was written in December 2026.

Design proposal for [#141](https://github.com/eyadsibai/rimokon/issues/141) and the general move action in [#140](https://github.com/eyadsibai/rimokon/issues/140). The viewer has their own Plex account with access to a shared or hosted server operated by somebody else. The goal is to pause on one TV and resume the same item at the same second on another. Exact playback support requires evidence from specific Plex client versions.

## What Plex provides

| Need | Interface | Limit |
| --- | --- | --- |
| Sign-in and authorized servers | PIN authorization, then `GET https://clients.plex.tv/api/v2/resources` | The account receives a resource list and separate server access tokens. |
| Saved progress | `GET /hubs/continueWatching` and item metadata | `viewOffset` is saved account progress. It may lag playback and does not identify a particular TV. |
| Live position | Companion `/player/timeline/poll` | The player must return trustworthy state, item identity and position. |
| Start at an offset | Companion `/player/playback/playMedia` | The historical protocol specifies a millisecond offset and server/item identity. Current receiver behavior needs proof. |

Plex's [developer API](https://developer.plex.tv/pms/) documents PIN authorization, account resources, Continue Watching and metadata. Its [Companion protocol](https://github.com/plexinc/plex-media-player/wiki/Remote-control-API) defines player identity, timeline and offset control. The protocol wiki is from 2015 and belongs to an archived player project, so treat it as a protocol reference with an app-by-app acceptance gate. Plex's [watch state sync](https://support.plex.tv/articles/sync-watch-state-and-ratings/) excludes in-progress offsets from cross-server sync, and [Continue Watching](https://support.plex.tv/articles/navigating-the-mobile-apps/) can include a next unwatched episode. Exclude `/status/sessions`, `/security/resources` and other administration endpoints. A shared account must remain within its own grant. [Plex library access](https://support.plex.tv/articles/201105738-creating-and-managing-server-shares/)

## Sign in and choose resources

The proposed commands are as follows.

- `rimokon plex login` presents the Plex authorization page. The user approves Rimokon using their own account. Rimokon waits for approval, expiry or Ctrl-C.
- `rimokon plex servers` lists authorized servers, disambiguated by stable local aliases. The user chooses the relevant server.
- `rimokon plex bind <tv>` identifies the running Plex player on a configured TV and asks the user to confirm its binding. Changed player or account identity requires rebinding.
- `rimokon plex logout` clears Rimokon's account credentials, binding and private caches. Document how the user can remove Rimokon from the [authorized devices list](https://support.plex.tv/articles/115007577087-devices/).

Prefer Plex's documented PIN flow with a device Ed25519 key and short-lived JWTs, gated on account/resource API compatibility. Legacy token authentication is a separate compatibility decision. Keep the device identity and private authorization material in Rimokon's `keys/` directory through the existing `config.SecretFile` and atomic-write conventions. Restrict secret files to owner access. Save non-secret choices separately. A changed account invalidates the previous grants and bindings. An expired or revoked grant requires renewed authorization. Plex's [developer authentication guidance](https://developer.plex.tv/pms/) recommends the short-lived scheme for new apps. Managed accounts require a full Home member's sign-in and profile selection, so defer them initially. [Plex Managed Accounts](https://support.plex.tv/articles/203948776-managed-users/)

Send the account token exclusively to Plex's authenticated HTTPS service. Use the resource response's server-specific token only for the selected authorized server and approved origin. Validate its certificate and `machineIdentifier`. Prefer verified direct HTTPS, and use a verified advertised HTTPS relay only if supported. Validate connection URIs and resolved destinations. Reject unexpected redirects, cross-origin credentials, downgrades, rebinding and arbitrary host/port referrals from player metadata. Recheck grants before playback. Plex's [resource guidance](https://developer.plex.tv/pms/) supplies server tokens and connection priorities. Do not acquire another person's credential or scrape tokens from a real Plex account.

## Item identity and position

The transferable reference contains the authenticated account ID, PMS `machineIdentifier`, `ratingKey`, canonical metadata path, media type, edition/media/part identity where needed, integer-millisecond position and duration. Titles are display labels only. Verify the item with the original authorized server's metadata. Initially support movies and single-file episodes with an unambiguous edition. Refuse a mismatched server, item, version or invalid position.

Associate each configured TV with the verified player's stable client ID and approved endpoint. Its advertised timeline and playback capabilities, response identity and active account/profile must match the binding. Use account resources and `/clients` as optional candidate sources, with `/resources` and a directed connectivity check to confirm the player. Names, addresses and advertisements alone do not authenticate it. A hosted server may be remote from both TVs, while Plex's [Companion troubleshooting](https://support.plex.tv/articles/201812803-plex-companion-remote-control-issues/) describes a same-network arrangement. Direct and authorized proxy routes need separate proof.

Poll the verified timeline with bounded deadlines, serialized operations and monotonically increasing command IDs for that controller. Establish a fresh verified baseline or maintain the counter under a lock across invocations. Ignore earlier responses. After pause, the fresh source timeline supplies the authoritative offset for the same media and paused state. The [Companion timeline reference](https://github.com/plexinc/plex-media-player/wiki/Remote-control-API#timeline-request) describes the state, playback time and identity fields.

Continue Watching serves as an account-level resume picker and cross-check. Poll the selected item's saved position after pause, for example every second for at most ten seconds. Agreement within one second of the verified paused position is evidence of recent agreement. Stale or conflicting values are labelled as saved progress and cannot override the player. Multiple TVs can share an account, so selecting the newest hub row would risk moving somebody else's playback. If the source timeline is unavailable, offer explicit item selection and a saved-position resume action. Missing offset means unknown. Zero is valid only when the user chooses to start from the beginning or a verified timeline reports it.

## Move workflow

Use `rimokon -t <source> move <destination>` for #140, with the shorter command using the selected TV. A separate `rimokon plex resume <destination>` can list and select the account's in-progress items.

1. Preflight the source and destination binding, active profile, item, grant, capabilities and reachability. Verify the destination can resolve and play the same item. Require an idle destination or explicit consent to replace its playback. If exact control is unavailable, offer app-only opening before pausing the source.
2. Record the source state, send an explicit pause if playing, verify the matching paused timeline and capture its offset. Preserve an already paused source. Any change of item/profile or unverified pause aborts the move. Avoid an ambiguous play/pause toggle.
3. Ask the destination to play the exact metadata key and server identity at that offset. Where a client requires a fresh single-item play queue, first establish that queue creation is isolated to the destination and cannot reset the source queue. Create it with the authorized server token and verify its selected item. Refuse when this isolation is unproven. Use the bound, authenticated Companion route and target client ID. [Plex server API](https://developer.plex.tv/pms/), [Companion playMedia parameters](https://github.com/plexinc/plex-media-player/wiki/Remote-control-API#modified-commands)
4. Verify a fresh target timeline for the same media within one second of the expected start, accounting for confirmed elapsed playback, and observe its clock advance. An acknowledgement alone is insufficient. Measure start latency and offset error for each client. Report success only on verified playback.
5. Leave the source paused on success. Apply #140's optional `--off` only afterwards. On a definite destination failure, explicitly resume the source if it was playing and is still paused on the original item. If a destination command might have executed, leave the source recoverable, explain the uncertain state and avoid further playback commands until reconciled. Do not power off either TV in this case.

## Platform support and authorization

| Destination | Existing Rimokon path | Exact handoff gate |
| --- | --- | --- |
| LG webOS | `rimokon -t <tv> app Plex` | Prove shared-account timeline and authenticated play at offset on the tested app and webOS version. |
| Samsung Tizen | Same app launch | Same gate, including certificate and transport compatibility. |
| Android/Google TV | Same app launch | Same gate. Android media-session text alone is insufficient for Plex identity. |
| Chromecast, Roku and other clients | Supported app-launch or caster action | Defer exact handoff until a compatible route is proven. |

Plex lists Android TV and supported smart TVs as Companion receivers. LG and Samsung vary in supported app/OS versions and certificate capabilities. These lists do not prove precise seek, shared-token authorization or reachability on a hosted setup. [Companion app list](https://support.plex.tv/articles/203082707-supported-plex-companion-apps/), [Smart TV support](https://support.plex.tv/articles/204080173-which-smart-tv-models-are-supported/)

Prefer the already signed-in Plex player using its own authorized session. The historical Companion `playMedia` accepts a transient server token when required. Plex documents `POST /security/token` for delegation at the caller's current access level. It can refuse a shared account. Obtain a transient token in memory only if the authorized operation requires it, and supply it only through verified encrypted transport to the bound receiver. A receiver with only plaintext credential-bearing commands stays on the app-only path. Never send a permanent account or library credential to a player, accept a token out of an unsolicited timeline, or elevate to the server owner's credential. [Plex server security API](https://developer.plex.tv/pms/), [Companion playMedia parameters](https://github.com/plexinc/plex-media-player/wiki/Remote-control-API#modified-commands)

Remote video may require a Plex Pass or Remote Watch Pass depending on the viewer, server owner and app. Preserve Plex's entitlement decisions. [Remote playback requirements](https://support.plex.tv/articles/requirements-for-remote-playback-of-personal-media/)

For unsupported exact control, Rimokon can open the Plex app for manual Continue Watching. State clearly that the user must resume there. Exact-item deep links need separate evidence. Another optional, user-chosen path could reuse Rimokon's library caster for content this account is authorized to play. Current `core/internal/shared/library/plex.go` reads metadata, and `core/internal/caster/ready.go` can send a token-bearing direct TV URL. For this new path, require the server token in Rimokon's in-process HTTP headers, a token-free TV-facing relay and a verified seek from the captured offset. Never bypass Plex playback restrictions, expose new credentials in a direct TV URL or silently switch to the caster.

## Integration and privacy

Extend the existing shared library code for authorized item lookup and saved progress. Add account/session credentials and Companion transport in `core/internal/shared/plex`, with #140's coordinator consuming verified identity and position. Reuse the origin-bound library handling in `core/internal/shared/library/fetch.go`, with stricter TLS and redirect rules for the new credentials. Use bounded in-process Go requests. No passwords, tokens, PINs or private URLs in argv, logs, support bundles, config.toml, public status or persisted queues. A transient credential in an API-mandated query parameter must remain in the verified HTTP request and be stripped from errors and traces. Register secrets with the existing log redactor, and emit fixed safe error messages without the response body or library title.

Opt-in per-TV enrichment can use `device.Playing` and `rimokon tv playing --json` to show verified current Plex title and position. Keep account-level saved progress in the explicit resume picker. Normal status/doctor/help/completion and guest remotes should never initiate account calls or disclose history. The local bar or remote can follow the approved [remote design](remote-controls.md) when implemented, and unavailable identity remains visibly unknown. No always-running Plex discovery worker is needed.

## Simulator and acceptance plan

Extend the Go library fixtures with a loopback Plex account authority, two authorized servers, verified player identities and an unauthorized server/player. Use local HTTP/TLS fakes, injected clocks and transports, isolated HOME/XDG, `RIMOKON_NO_DISCOVERY=1` and the sealed namespace. Fixtures use generated credentials and synthetic titles.

| Fixture | Required behavior |
| --- | --- |
| Login expiry, cancellation, revocation or changed account | No partial credentials or stale binding. Authentication secrets stay out of logs and bundles. |
| Shared grant, refused admin/delegation routes, hostile redirect, wrong TLS cert/player/profile | No admin requests, credential leakage or playback effect. Cross-origin and downgrade requests refused. |
| Same rating key on two servers, concurrent TVs, next episode at zero, stale saved position | Match only the verified item and paused timeline. Account history never identifies live playback. Multi-part or ambiguous editions refused. |
| Delayed or uncertain pause, outdated command ID, delayed hub update, ignored target offset | Acknowledge only confirmed state. Require same item, matching offset and advancing target position. Keep the source recoverable on failure. |
| Occupied target, already paused source, cancellation, revocation mid-move | No unintended overwrite of playback, resume, repeated ambiguous command or power-off. |
| Unsupported player, manual app open, separately approved cast fallback | Honest capability result. Manual app opening claims no offset. Cast fallback requires token-free relay, granted item and verified offset. |

Before enabling exact handoff on each LG, Samsung or Android TV app version, the lead must run an authorized directed acceptance journey with the viewer's own shared account and consented playback. Measure pause-to-saved-position delay, initial target offset error, actual playback and source recovery on failure. Record app/OS versions and the working authenticated route. Keep private identities, titles, URLs and addresses out of public evidence. Simulator results establish the integration's contract behavior. The directed journey establishes real client compatibility.

## What was decided

The owner answered the four questions of this design on 2 January 2027:

- **Casting from the server is part of the first version**, next to the resume picker and the exact move between two Plex apps.
- **Only opening the app is acceptable** where the exact way can't be proved. Rimokon says then that it only opens the app.
- **The title and the place** of what the Plex app plays are shown in the status and the bar, switched on for each TV.
- **One account is enough.** Home users and managed users come later.

## How it was built

What this page proposes is how the program works, with these choices and differences:

- **Sign-in.** Each `rimokon plex login` makes a new Ed25519 key pair and client ID. Every poll for the code carries the proof, so plex.tv can't fall back to a token that doesn't end. The code is the short one that a person types at plex.tv/link.
- **Server keys.** The key of each server goes only over HTTPS, in a header, after the server has said that it's the one (`/identity`). A server without secure connections is refused. Plex's relay is used last. The key is the one that plex.tv's list has for that server, never the account's own token: a Plex server doesn't take that one yet, as Plex's staff [wrote on 3 November 2026](https://forums.plex.tv/t/jwt-authentication/931646/34). Until the next day, the list had no key that works for somebody's own servers after this way to sign in, and [Plex changed that](https://forums.plex.tv/t/jwt-authentication/931646/36). So if a real server refuses its key, look there first.
- **No key reaches a TV or a player.** No transient token is asked for (`POST /security/token`), as the app plays with its own sign-in. A cast from Plex always goes through this computer.
- **Finding the app.** `rimokon plex bind` asks the TV's own address (GDM, UDP 32412), then plex.tv's list of devices, then the account's servers (`/clients`). Each candidate has to answer as itself, and the person says which one it is. The choice belongs to the account: another sign-in unties the apps.
- **The move** follows the five steps above. A second TV that still has the same film paused counts as idle, so that a film can go back. A single-item play queue is made on the film's server for a player that understands queues, before anything is paused. The second player has 25 seconds to play the film within one second of its place, with a clock that moves. If it starts somewhere else, it's told the place once more. The first player is told to play again only when it still has the same film paused.
- **The saved place isn't asked for after the pause.** This design has the server's saved place as a second check. The program goes by the player alone: the server can be many seconds late, and it would only ever have been a label.
- **A cast takes over** when the second TV's app isn't known or can't be told to play, and Rimokon says so. It's never used after the app was told to play.
- **Titles** are in `rimokon status` (text and `--json`), for a TV where they were turned on. On a TV that can't say what's on its screen (Samsung), the tied app is asked all the same, by the status and by a move. Status asks the app and the film's server, for a second and a half at most, and never plex.tv.

The simulator's comments (`core/internal/sim/plex`) name the page that each behavior comes from, and mark what Plex doesn't document. What stays open until somebody tries it: whether the Plex apps of LG, Samsung, Android and Roku TVs let another program control them at all, how soon they answer, and how far off their place is. People who control Plex on an LG TV with Home Assistant wrote that pause and play work there, and that telling the app what to play works on some TVs and not on others, where it says *An error occurred loading items into the play queue* ([2020](https://community.home-assistant.io/t/media-player-play-media-to-plex-on-lg-webostv-does-not-work/181243), [2021](https://community.home-assistant.io/t/plex-for-lg-media-player-play-media-service/350594)). On such a TV a move ends with the first TV going on, and Rimokon says how to cast the film instead.
