# HTTP API

JSON request and response field names are case-sensitive. JSON bodies accept
only the documented fields and are limited to 64 KiB. Invalid JSON or unknown
fields return 400; oversized bodies return 413. Errors use
`{"error":"<message shown to the user>"}`. Internal failures return 500
`"Something went wrong."`. JSON responses set `Cache-Control: no-store`.
A 204 response has no body.

Authentication uses the HttpOnly `cozy_session` cookie (SameSite=Lax, Secure on
HTTPS). Sessions expire after 30 days without use. Authenticated requests
extend the database expiry at most once an hour; those requests also renew
the session cookie's 30-day Max-Age with the same attributes as login. Other
requests do not renew it; expired or unknown sessions clear the session cookie.
Anonymous identity uses the HttpOnly `cozy_anon` cookie. State-changing
requests with an `Origin` whose host (including port) differs from the request
host return 403
`"cross-origin request rejected"`. WebSocket upgrades also enforce same origin.

“Account” below means a logged-in, enabled account; missing or invalid sessions
return 401 `"Please log in."` on account-only endpoints. Every admin endpoint
requires an account with global admin rights: 401 for anonymous callers, 403
`"Admins only."` for other accounts.

Unix timestamps are integer seconds unless explicitly marked as milliseconds.
Request fields omitted from full replacements take their JSON zero values;
PATCH admin flags preserve omitted or null fields.

## Response objects

| Object | Fields |
|---|---|
| Own account | `username`, `nickname`, `nameColor`, `avatarUrl`, `admin`, `verified`, `watchlogOff` |
| Admin account | Own account fields plus `disabled`, `createdAt`; excludes database ID and password hash |
| Global settings | `message`, `registration` (`open` or `invite`), `watchlog` (boolean, default `false`) |
| Room settings | `name`, `access` (`public`, `account`, `verified`, `invite`), `hidden`, `remoteOwnership`, `defaultRemote`, `defaultImage`, `defaultUpload` |
| Permission | `room`, `username`, `remote`, `image`, `upload`, `trusted`, `invited`, `inviteName`, `banned`, `bannedUntil` (seconds or null; null with `banned: true` means forever) |
| Anonymous ban | `id`, `room`, `ip`, `bannedUntil` (seconds or null for forever); excludes anonymous cookie ID |
| Invite view | `code`, `room`, `temporary`, `name`, `remote`, `image`, `upload`, `uses`, `maxUses` (integer or null for unlimited), `expiresAt` (seconds or null for never), `createdAt`, `valid`, `path` |

Invite `valid` means neither expired nor exhausted. `path` is `/invite/<code>`
for account invites and `/access/<code>` for temporary room-access invites.

## Accounts and public settings

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `GET /api/settings` | Anyone | None | 200 global settings plus `sourceUrl`, where the server's source code is | 500 on storage failure |
| `POST /api/auth/login` | Anyone | `{"username":"alice","password":"…"}` | 200 `{"user":<own account>}`; starts a session | 401 `"Wrong username or password."` (also for disabled accounts); 429 login rate limit |
| `POST /api/auth/legacy` | Anyone | `{"token":"…"}`: the refresh token an old CozyCast left in the browser's `localStorage` (`docs/migration.md`) | 200 `{"user":<own account>}`; starts a session and spends the token | 401 `"That login is no longer valid."` (unknown, used, or a disabled account); 429 login rate limit |
| `POST /api/auth/logout` | Anyone | None | 204; deletes the current session, closes its live room tabs and clears its cookie | 500 on storage failure |
| `POST /api/auth/register` | Anyone | `{"username":"alice","password":"…","inviteCode":"…"}`; code optional in open mode | 201 `{"user":<own account>}`; creates account and starts a session; an account invite also grants its room permission atomically | 400 username/password validation or `"That invite is invalid or has expired."`; 403 `"Registration requires an invite."` when invite-only and no code; 409 `"That username is taken."`; 429 registration rate limit |
| `GET /api/me` | Anyone | None | 200 `{"user":<own account>}` or `{"user":null}` | Invalid sessions become anonymous |
| `PATCH /api/me` | Account | `{"nickname":"Alice","nameColor":"#f90"}`; both required | 200 `{"user":<own account>}` | 400 invalid nickname/colour; 409 `"That nickname is another account's username."` |
| `PUT /api/me/watchlog` | Account | `{"off":true}`: leave the watchlog, or with `false` take part again | 200 `{"user":<own account>}` with `watchlogOff`; rooms stop following the account at once and drop its part of an open suggestion | |
| `POST /api/me/password` | Account | `{"current":"…","new":"…"}` | 204; keeps the current session and its room tabs; ends every other session and closes its room tabs | 403 `"Your current password is wrong."`; 400 invalid new password; 429 attempt rate limit |
| `POST /api/me/avatar` | Account | Multipart form field `avatar`; PNG, JPEG, GIF or WebP, at most 5 MiB | 200 `{"user":<own account>}`; saves a 256×256 PNG and deletes the previous avatar if no account still references it | 415 `"Use a PNG, JPEG, GIF or WebP image."`, or what to do about an image with too many pixels for its kind (below); 413 `"File is too large."`; 400 malformed multipart or missing/duplicate field |
| `DELETE /api/me/avatar` | Account | None | 200 `{"user":<own account>}`; clears the avatar and deletes its file if no account still references it | Common account errors |

Session revocation sends affected room tabs `{"type":"kicked","reason":"session"}`
and closes their sockets with code 4000; their neko members and proxy
connections are removed too. Tabs of other accounts and anonymous browsers
are unaffected.

Profile and avatar changes reach live room connections as `user_updated`.
Avatars are decoded (GIF uses its first frame), center-cropped to a square,
resized with Catmull–Rom interpolation and re-encoded as PNG. Images wider or
taller than 8000 pixels, or over 40 megapixels, are rejected before full decode
with the same 415 error as unsupported or invalid images. Progressive JPEG and
16-bit PNG take several times the memory and may have at most 26 megapixels;
their 415 says so.

Usernames are 2–12 ASCII letters/digits, optionally separated by single `-`,
`_` or `.`; stored lowercase and looked up case-insensitively. Passwords are
at least 8 characters and at most 72 bytes
(`"Passwords must be at least 8 characters and at most 72 bytes."` on validation failure).
Nicknames are 1–12 printable characters from the account validation's ASCII /
Latin-1 ranges, without leading, trailing or double spaces. A nickname may
match the caller's own username, but may not match another account's username
(case-insensitively). Colours are `#rgb` or `#rrggbb` hex values.

Login permits an initial burst of 10 attempts per IP, replenishing one every
30 seconds. Registration permits three attempts that reach account creation
per IP, replenishing one every 10 minutes. Password change shares the login
attempt limiter. Failed invite redemption during registration counts toward
its limit; malformed usernames/passwords do not.

## Admin users

All callers: admin.

| Method and path | Request body | Response | Notable errors |
|---|---|---|---|
| `GET /api/admin/users` | None | 200 array of admin accounts, ordered by username | Common admin errors |
| `PATCH /api/admin/users/{username}` | Any subset of `{"admin":true,"verified":true,"disabled":false}` | 200 updated admin account; disabling deletes all sessions; flags reach live room connections | 404 `"Unknown user."`; 403 `"You can't remove your own admin rights or disable yourself."`; 409 `"There must be at least one admin."` |
| `DELETE /api/admin/users/{username}` | None | 204; deletes account, sessions and permissions; deletes the avatar file if no account still references it; disconnects live room connections | 404 unknown user; 403 `"You can't delete yourself."`; 409 `"Remove admin rights first."` |
| `POST /api/admin/users/{username}/password` | `{"password":"…"}` | 204; resets password, deletes all of the user's sessions and closes all of their live room tabs with reason `session` | 404 unknown user; 400 password validation |

Admins may change their own verification flag, but may not change their own
admin or disabled flag. At least one enabled admin must remain.

## Password reset links

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `POST /api/admin/users/{username}/password-reset` | Admin | None | 201 `{"token":"…","path":"/reset/…","expiresAt":1234567890}`; secret returned only on issuance | 404 `"Unknown user."`; common admin errors |
| `POST /api/auth/password-reset/check` | Anyone (no session) | `{"token":"…"}` | 200 `{"valid":true,"username":"alice"}`; does not consume the link | 404 generic invalid-link error; 429 reset attempt limit |
| `POST /api/auth/password-reset/redeem` | Anyone (no session) | `{"token":"…","password":"…"}` | 204; changes password, consumes the link, revokes all sessions and legacy logins atomically, and closes live room tabs | 400 password validation; 404 generic invalid-link error; 429 reset attempt limit |

Links contain 32 random bytes encoded as unpadded URL-safe base64. Only the
SHA-256 of the token is stored. They last 24 hours and work once; issuance
invalidates earlier unused links for the account. Any other password change,
including admin reset and CLI admin recovery, invalidates outstanding links.
Expired and used rows are cleaned up when a link is issued.

Issuance uses the same global admin right as direct password reset. Admin
accounts may be targets; disabled flags and room bans are preserved, so a
reset does not enable an account or lift a ban. Redemption does not log in.
Missing, malformed, expired, replaced and used tokens all return 404
`"This reset link is invalid or has expired. Ask a moderator for a new link."`.
Check and redeem share a separate per-IP limiter: burst 10, replenishing one
attempt every 30 seconds; 429 says
`"Too many reset link attempts. Try again in a minute."`.

Public API calls carry the token in the JSON body rather than the URL.
`/reset/<token>` pages set `Referrer-Policy: no-referrer`, `Cache-Control:
no-store` and a Content Security Policy restricting requests to this server.
The SPA also sets a no-referrer meta policy, including for client navigation
and invite links. Tokens are not logged by the application.

## Admin permissions

All callers: admin.

| Method and path | Request body | Response | Notable errors |
|---|---|---|---|
| `GET /api/admin/permissions?room=<optional>` | None | 200 permission array; all rooms if the filter is absent/empty; ordered by room then username | Common admin errors |
| `PUT /api/admin/permissions/{room}/{username}` | Full replacement: `{"remote":false,"image":false,"upload":false,"trusted":false,"invited":false,"banned":false,"inviteName":"","bannedUntil":null}` | 200 saved permission with username; applies to live room connections | 404 `"Unknown room."` / `"Unknown user."`; 400 invite name over 64 characters |
| `DELETE /api/admin/permissions/{room}/{username}` | None | 204; removes the override and refreshes live rights | 404 unknown user or `"Unknown permission."` if there is no stored row |

Account bans are permission rows with `banned: true`. Removing a permission
also removes its ban and grants. A banned account is denied even if it is an
admin. `trusted` grants room admission and remote/image/upload rights;
`invited` grants admission. Effective rights also depend on room defaults and
global admin rights; see [architecture](architecture.md#permissions).

## Admin room registrations

All endpoints use the usual admin authentication and JSON error format.

| Endpoint | Body | Success | Errors |
|---|---|---|---|
| `GET /api/admin/rooms` | None | 200 sorted array of `{name,source,connected,offlineSince?,hibernating?,userCount,container?}` for all live rooms; source is `configured`, `registered` or `paired`; connected means the authenticated neko event stream is working; `offlineSince` (unix ms) is present while viewers are told the desktop is offline; `hibernating` is true while the desktop's programs are paused because nobody is in the room; `container` is `running` or `stopped` when container control is enabled and the lookup succeeds (2 s timeout per room); no tokens or addresses | Common admin errors |
| `POST /api/admin/rooms` | `{"name":"extra","nekoUrl":"http://room-extra:8080"}` | 201 room fields above plus `nekoToken`, returned once | 400 invalid name/URL, or an address inside the tunnel's network (`COZYCAST_TUNNEL_NET`), which only pairing gives out; 409 `"That room already exists."` (including configured names) |
| `PATCH /api/admin/rooms/{room}` | `{"nekoUrl":"https://neko.example/prefix"}` | 200 room fields, no token; replaces connection immediately | 400 invalid URL, or an address inside the tunnel's network; 404 `"Unknown room."`; 409 configured or paired room |
| `POST /api/admin/rooms/{room}/token` | None | 200 room fields plus a fresh `nekoToken`, returned once; replaces connection immediately | 404 unknown; 409 configured or paired room |
| `POST /api/admin/rooms/{room}/start` | None | 200 room fields above, with container state read again; starts the configured room's container | 404 `"Unknown room."`; 409 `"This room's container is not managed by the server."`; 502 `"Docker could not start the room."` |
| `POST /api/admin/rooms/{room}/stop` | None | 200 room fields above, with container state read again; stops the configured room's container with a 10 s grace period | 404 `"Unknown room."`; 409 `"This room's container is not managed by the server."`; 502 `"Docker could not stop the room."` |
| `DELETE /api/admin/rooms/{room}` | None | 204; unpublishes room and disconnects viewers | 404 unknown; 409 configured room |

Names contain one or more ASCII letters, digits, underscores or hyphens.
URLs must be absolute `http`/`https` with a hostname and no credentials,
query (including an empty `?`) or fragment. A path prefix is allowed.
Neko does not need to be reachable at registration; the hub retries.
The address is write-only: no response returns it, so a room at home does
not show its address to admins either.
Configured rooms reject changes with `"This room is managed in COZYCAST_ROOMS."`.
Paired rooms can only be removed; other changes answer `"This room is connected
by pairing. Remove it and pair the computer again."`.
Configuration wins at startup over a stored registration of the same name.

Each token is 32 random bytes encoded as unpadded URL-safe base64. Supply it to
the worker as `COZYCAST_NEKO_TOKEN`; after rotation update the worker yourself.
Lists and PATCH responses never include it. URL/token replacement sends a
terminal `room_changed` kick: viewers reopen the room to reconnect. Removal
sends `not_found`. Removing a registration keeps settings, permissions and chat
history (under normal retention); registering its name again restores them.
The public `GET /api/rooms` reflects registrations and removals immediately.
These APIs register connections only; they do not create containers.

## Pairing computers

Rooms on other computers (`docs/home-hosting.md`). When `COZYCAST_TUNNEL_PORT`
is not set, the list of requests is empty and all others answer 503.

| Endpoint | Caller | Body | Success | Errors |
|---|---|---|---|---|
| `POST /api/nodes/pair` | the computer's agent; per IP 10 in a burst, then one per minute | `{"name":"home","nodeKey":"<WireGuard public key, base64>"}` | 201 `{id,secret,hubKey,nonce,tunnelPort,expiresAt}`; the same key while pending gets the same request; that of a paired computer is accepted at once, as the room it is | 400 invalid name/key; 429 too many (20 pending, 3 per IP) |
| `GET /api/nodes/pair/{id}` | the agent, `Authorization: Bearer <secret>` | None | long poll up to 25 s: `{"status":"pending"\|"rejected"\|"expired"}`, or `{"status":"accepted",room,address,hubAddress,network}` | 404 unknown or forgotten |
| `GET /api/admin/pairing` | admin | None | 200 pending `[{id,name,code,ip,createdAt,expiresAt}]`, oldest first | |
| `POST /api/admin/pairing/{id}/accept` | admin | `{"name":"room"}` or `{"replace":"paired-room"}` | 200 the room (as in the room list) | 400 invalid name, or neither/both given; 404 no longer waiting; 409 name taken, room not paired, computer already paired as another room, no tunnel address or no media port free |
| `DELETE /api/admin/pairing/{id}` | admin | None | 204 | 404 no longer waiting |

The code (`XXXX-XXXX-XXXX-XXXX`) is never sent to the computer: the agent computes it
from `hubKey`, its own key and `nonce` (`pairing.Code`), so a swapped key
shows a different code. Requests expire after 10 minutes; answers are kept 10
more minutes for the agent to collect. Accepting a new room gives it the next
free tunnel address and a random neko token; replacing keeps both, and the
old computer's key stops working at once. A computer that missed its answer
asks again and gets it without an admin: it holds only the room's name and
addresses in the tunnel, which opens to the computer's private key alone.

Inside the tunnel only, at `http://<server tunnel address>/node/config?boot=<id>`,
a paired computer gets `{"room","nekoToken","mediaPort","publicIp"}` (the
last two when known), recognized by its tunnel
address. A new `boot` ID (the agent started again) makes the server
reconnect to that room at once.

## Admin room settings and moderation

All callers: admin.

| Method and path | Request body | Response | Notable errors |
|---|---|---|---|
| `GET /api/admin/rooms/{room}/settings` | None | 200 room settings | 404 `"Unknown room."` |
| `PUT /api/admin/rooms/{room}/settings` | Room settings: `{"access":"public","hidden":false,"remoteOwnership":false,"defaultRemote":false,"defaultImage":false,"defaultUpload":false,"screen":"1280x720@30","stream":"b2500-s100-veryfast"}`. `screen` and `stream` may be omitted (unchanged); `screen` `""` = `COZYCAST_DEFAULT_SCREEN` (the container default; leaves the screen alone if unset); `stream` is a capture pipeline id from the stream options (`b<kbit/s>-s<percent>-<x264 preset>`), `""` = neko's default; `name` is ignored (the path decides) | 200 saved settings; reloads room settings, rechecks live admission/rights, applies the screen size to the desktop, and viewers switch to the chosen stream | 404 unknown room; 400 invalid access or screen format; 400 screen or stream not offered by the desktop; 503 desktop unreachable while changing the screen or stream |
| `GET /api/admin/rooms/{room}/stream-options` | None | 200 `{"screens":["1920x1080@30",...],"streams":["b2500-s100-veryfast",...]}`: the 16:9 desktop sizes the room supports and the capture pipelines neko offers (default first) | 404 unknown room; 503 desktop unreachable |
| `POST /api/admin/rooms/{room}/bans` | `{"key":"u:123","minutes":null}`; key is an account `u:<id>` or anonymous `a:<anon id>` identity from the room protocol; minutes is an integer or null | 204; null/omitted means permanent ban, 0 means kick, positive means ban for that many minutes; disconnects all tabs | 404 unknown room or `"That user is not in the room."`; 400 negative/out-of-range minutes |
| `GET /api/admin/rooms/{room}/grants` | None | 200 array of `{"key":"a:<anon id>","remote":true,"upload":false}`: what admins gave the anonymous users now in this room | 404 `"Unknown room."` |
| `PUT /api/admin/rooms/{room}/grants` | `{"key":"a:<anon id>","remote":true,"upload":false}`; the user must be in the room | 200 the grant; applies at once, and both `false` takes it back. Anonymous users have no account to save a permission on: a grant lasts while the user is in the room and is gone once their last tab leaves (a page reload does that) | 400 `"Only anonymous users get rights this way; accounts have permissions."`; 404 `"Unknown room."` / `"That user is not in the room."` |
| `GET /api/admin/bans?room=<optional>` | None | 200 active anonymous bans; all rooms if the filter is absent/empty; ordered by room then ID | Account bans are listed under permissions |
| `DELETE /api/admin/bans/{id}` | None | 204; removes an anonymous ban | 400 invalid integer ID; 404 `"Unknown ban."` |

Anonymous bans match the browser's anonymous ID **or** IP. Kicks do not create
a ban and allow the person to rejoin immediately. An anonymous ban also
disconnects all tabs of every anonymous identity in that room with a tab on
the banned IP, including its tabs on other IPs. Accounts on that IP are
unaffected. The stored ban uses the target's anonymous ID and the IP of its
most recently joined live tab; a plain kick removes only the target identity.

## Admin global settings

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `PUT /api/admin/settings` | Admin | `{"message":"…","registration":"open","watchlog":false}`; full replacement (`watchlog` omitted = `false`) | 200 saved global settings; turning `watchlog` off makes rooms drop the episode they follow and any open suggestion at their next poll | 400 message over 4096 characters or registration other than `open` / `invite` |

## Admin VPNs

The WireGuard configs rooms can be switched to (`docs/architecture.md`, VPN).
A VPN is `{"id":1,"name":"Sweden","service":"proton","provider":"","server":"<host:port>","country":"SE","ping":31,"speed":60400000,"servers":1,"countries":1,"listedAt":0,"uses":[…]}`:
`country` is guessed from its name and then where its last test came out (`""`
if unknown), `ping` is in ms and `speed` in bit/s (`0` = not measured).
`service` is `"mullvad"`, `"proton"` or `"other"`, as its config looks.
`provider` is `"mullvad"` for a config that leads to all of Mullvad's servers;
then `server`, `country`, `ping` and `speed` are empty and `listedAt` is when
their list was loaded (unix seconds). `uses` are the rooms on it,
`{"room":"default","server":<server>,"state":"up","load":0}`: `state` is
`connecting`, `up` or `down`, `load` the bit/s coming in. The config itself,
which has a private key, is never returned.

A server is `{"id":"4/se-sto-wg-001","service":"mullvad","name":"se-sto-wg-001","country":"SE","city":"Stockholm","line":20,"ping":31,"speed":0}`;
`line` is the Gbit/s it is connected to the internet with, as its service says
(`0` = unknown). The id of a config's only server is the VPN's, as a string.

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `GET /api/admin/vpns` | Admin | None | 200 `{"vpns":[…],"rooms":["default"]}`; `rooms` are those that can use one | |
| `POST /api/admin/vpns` | Admin | `{"name":"…","config":"[Interface]…"}` | 201 VPN | 400 what is wrong with the config, the name (1 to 64 characters), a config or Mullvad key saved already, Mullvad's list not loading, or over 200 VPNs; 409 name taken |
| `POST /api/admin/vpns/zip` | Admin | A ZIP archive, at most 4 MiB | 200 `[{"name":"se-sto-wg-001","config":"…"}]`, its `.conf` files, or only one if all are Mullvad's with the same key; nothing is saved | 400 no ZIP, or no configs in it; 413 too large |
| `PATCH /api/admin/vpns/{id}` | Admin | `{"name":"…"}` | 200 VPN | 404 gone; 409 name taken |
| `DELETE /api/admin/vpns/{id}` | Admin | None | 204 | 404 gone; 409 a room is switched to it, or to a country or city only it leads to |
| `GET /api/admin/vpns/{id}/servers` | Admin | None | 200 `[<server>,…]`; empty if it is gone | |
| `POST /api/admin/vpns/ping` | Admin | None | 204 once the servers not in use were pinged, one of each city; takes about 2 seconds | |
| `POST /api/admin/vpns/test` | Admin | `{"server":"<server id>"}` | 200 `{"address":"…","country":"SE","ping":31,"speed":60400000}`: address and country as a website (Cloudflare's trace page) sees them; takes up to 20 seconds | 404 gone; 502 it does not connect, or no website loads |

## Admin diagnostics

What the server keeps for troubleshooting (`docs/architecture.md`,
Diagnostics). The admin check only reads the database, so these answer
while it is busy writing.

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `GET /api/admin/diagnostics` | Admin | None. Query, all optional: `kind` (comma-separated: `event`, `request`, `outbound`, `sample`, `stall`, `boot`, `shutdown`), `target` (comma-separated: `anilist`, `helper`; outbound entries to these only, other kinds unaffected), `level` (lowest: `debug`, `info`, `warn`, `error`), `room`, `since` and `until` (unix ms), `q` (text in the message or attributes), `before` (an entry id: the next page), `limit` (default 200, at most 1000) | 200 `{"enabled":true,"retentionDays":7,"sizeBytes":…,"dropped":…,"tlsHandshakeErrors":…,"entries":[{"id":…,"time":<unix ms>,"kind":"event","level":"WARN","room":"default","msg":"…","attrs":{…}}]}`, newest first; `enabled` is `false` and `entries` empty when diagnostics are off | 400 unknown level or a number that is not one |
| `GET /api/admin/diagnostics/summary` | Admin | None. Query: `hours` (1 to 168, default 24) | 200 `{"enabled":true,"retentionDays":7,"sampleDays":3,"sizeBytes":…,"dropped":…,"tlsHandshakeErrors":…,"since":<unix ms>,"until":<unix ms>,"bucketMs":600000,"counts":{"errors","warnings","stalls","requests","failedRequests","anilist","anilistFailed","anilistLimited","anilistPeak","anilistSentBytes","anilistReceivedBytes","boots","crashes"},"lastBoot":<entry>\|null,"boots":[<entry>],"anilist":[{"time","calls","failed","limited","peak","sentBytes","receivedBytes"}],"samples":[{"time","cpuPct","memoryMb","hostFreeMb","hostTotalMb","people","roomMemoryMb","roomLimitMb","roomSwapMb","roomStalledPct","lagMs","lockMs","dbMs","requestMs"}]}`: what happened in those hours, for the admin page. `errors` and `warnings` are log records, `requests` slow or failed ones; `crashes` are boots after a run that did not shut down; `anilistLimited` calls AniList answered 429, `anilistPeak` the most in one minute; `lastBoot` is the newest boot, also before, `boots` those in the hours; `anilist` and `samples` are per bucket of `bucketMs` (about 144 in all, whole minutes), only those with any: the highest of each health value, the lowest free memory of the machine, and `roomMemoryMb` with `roomLimitMb` the room that used the most and its cap, `roomSwapMb` its swap in use and `roomStalledPct` the percent of time its programs stood still for lack of memory (`null` where no sample had it) | 400 `"Invalid hours."` |
| `GET /api/admin/diagnostics/snapshot` | Admin | None | 200 `text/plain`: the server's state now, to paste into a message: the machine's memory (`/proc/meminfo`), the server process and its container, each room's memory with what makes it up and its programs (from the room's helper), roughly where the machine's memory goes, then the newest health sample, the last hour per 5 minutes and the last day per hour, the day's counts, its warnings and errors, and the week's stalls, starts and stops. Without diagnostics, only what is now | |
| `GET /api/admin/diagnostics/dumps/{name}` | Admin | None; `name` is a stall entry's `dump` (`stall-<unix ms>.txt.gz`) | 200 the dump as `text/plain` | 404 `"No such dump."` |
| `DELETE /api/admin/diagnostics` | Admin | None | 204; every entry and dump is removed | |

## Watchlog

How far each account has watched which anime (see
[architecture](architecture.md#watchlog)). Every endpoint needs an account
(401 `"Please log in."`), the `watchlog` setting on (404 `"The watchlog is
off."`), and that the account did not leave the watchlog (403 `"You left the
watchlog. Take part again in the settings."`). An account that left it is left
out of everything listed, and an admin's change to its progress is 404 `"Unknown user."`. Shows are `{"id":<AniList id>,"title":"…","titleEnglish":"…","episodes":28|null,"coverUrl":"…","addedAt":<unix s>,"watchUrl":"…","pageUrl":"…","pageEpisode":7,"nextEpisode":8|null,"nextAiringAt":<unix s>|null}`:
`watchUrl` is where it is watched, an episode's page with `{ep}` for its number (`""` if nobody knows), `pageUrl` the page the latest episode, `pageEpisode`, played on in a room (`""` and 0 if none has), and `nextEpisode` the next to air at `nextAiringAt`, as AniList says;
progress is `{"username":"…","animeId":…,"watched":[[1,4],[6,6]]}`: the episodes someone has watched of a show, as ranges in order.

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `GET /api/watchlog` | Account | None | 200 `{"anime":[…],"people":[{"username","nickname","nameColor","avatarUrl"}],"progress":[{"username","animeId","watched":[[1,4],[6,6]],"watchedAt":<unix s>}],"follows":[{"username","animeId","mode","changedAt","locked"}],"with":[{"username","animeId","mode"}],"aliases":[…]}`; shows by title; `watched` is the episodes as ranges, in order; `follows` is the shows on everyone's lists, and how (`planned`, `new`, `following`, `casual`, `dropped`, or `hold`, which can no longer be set); `locked`, on the caller's own, that who they watch it with is fixed; `with` is who the caller watches a show with (`auto`, `yes`), who joined for its last episode (`joined`) and who not by choice (`no`); `aliases` (`[{"alias","animeId"}]`) are the names of files and pages that count as a show; people are the enabled accounts with a list | |
| `GET /api/watchlog/search?q=<text>` | Account | None | 200 up to 10 shows from AniList, best match first, each with `year` (or `null`) | 400 `"Search for 2 to 100 characters."`; 429 `"Asking AniList too fast. Wait a moment."` (searches and added shows together: 10 in a burst, then one more every 2 seconds); 502 `"AniList did not answer. Try again."`; 503 AniList unavailable |
| `GET /api/watchlog/link?url=<address>` | Account | None | 200 `{"title":"…","episode":5,"results":[…]}`: what the address of an episode's page says (`episode` is 0 if it does not), and the shows it may be, as from the search; one the name is already linked to comes first | 400 `"Paste the address of an episode's page."`, or an address that does not say the show; 429, 502 and 503 as for search |
| `POST /api/watchlog/anime` | Account | `{"id":<AniList id>}` | 200 the show, added or refreshed from AniList | 404 `"AniList has no such anime."`; 429 as for search; 502 AniList unreachable |
| `PUT /api/watchlog/anime/{id}/address` | Account | `{"url":"…"}`: the page of an episode with `{ep}` where its number goes, or of any episode whose address says which (`…/show-episode-5`, `?ep=5`), or `""` for none; with `"episode":5` (optional) the page of that episode, whose address need not say which: it becomes `pageUrl` | 200 the show, its `watchUrl` with `{ep}`; the site becomes an anime site | 400 `"The show has no such episode."` (`episode` over 9999 or negative) or `"Give the address of an episode's page, with {ep} where its number goes."` (not an http(s) address, or no episode in it); 404 `"That show is not on the watchlog."` |
| `DELETE /api/watchlog/anime/{id}` | Admin | None | 204; removes the show from everyone's lists, with their progress in it and the file names matched to it | 403 `"Only admins can remove a show for everyone."`; 404 `"That show is not on the watchlog."` |
| `DELETE /api/watchlog/aliases/{alias}` | Admin | None | 204; the name no longer means a show, and what plays under it is matched anew | 403 `"Only admins can unlink a name."`; 404 `"That name is not linked to a show."` |
| `GET /api/watchlog/sites` | Admin | None | 200 `[{"host","anime","addedAt"}]` by host: the sites said to be anime sites (`anime`), whose pages in a room's Firefox are matched to shows, or said not to be; a room asks about others | 403 `"Only admins can change the anime sites."` |
| `POST /api/watchlog/sites` | Admin | `{"host":"site.example"}`, or the address of a page on it: it is an anime site | 200 all sites, as above | 400 `"Give a site, such as site.example, or the address of a page on it."`; 403 as above |
| `DELETE /api/watchlog/sites/{host}` | Admin | None | 204; rooms ask about the site again | 403 as above; 404 `"That site is not on the list."` |
| `PUT /api/watchlog/progress/{animeId}/{username}` | That account, or an admin | `{"from":3,"to":5,"watched":true}`: the episodes 3 to 5 are watched, or with `false` are not; `to` may be left out for one episode | 200 `{"username","animeId","watched":[[1,5]]}`: what is watched now | 400 `"The show has no such episode."` (below 1, `to` below `from`, over 9999, or ticking past the show's episode count); 403 `"You can only change your own progress."`; 404 unknown show or user |
| `PUT /api/watchlog/follow/{animeId}/{username}` | That account, or an admin | `{"mode":"planned"\|"following"\|"casual"\|"dropped"}`: puts the show on their list, or changes how it is on it | 204 | 400 `"The mode is planned, following, casual or dropped."`; 403 `"You can only change your own progress."`; 404 unknown show or user |
| `PUT /api/watchlog/with/{animeId}/{username}` | Account | `{"with":true}`: the caller watches the show with that account, and waits for it; `false`, not. Nothing changes for the other | 204 | 400 `"That is you."`; 404 unknown show or user |
| `PUT /api/watchlog/lock/{animeId}` | Account | `{"locked":true}`: who the caller watches the show with changes by hand only; `false`, by itself again | 204 | 404 `"That show is not on your list."` |
| `DELETE /api/watchlog/list/{animeId}` | Account | None | 204; the show is off the caller's list, with what they watched of it | |
| `GET /api/watchlog/history?before=<unix s>` | Account | None | 200 `{"entries":[{"animeId","from","to","count","watchedAt","inRoom","with":["username"]}],"more":false}`: what the caller watched, latest first, 100 at a time or a few more, so that no page ends between entries of one second (`before` optional: the last entry's `watchedAt` for the next page); `count` is less than `from` to `to` if some between are not part of it; `with`, who a room marked it for too | |

## Invites

| Method and path | Caller | Request body | Response | Notable errors |
|---|---|---|---|---|
| `POST /api/admin/invites` | Admin | `{"room":"default","temporary":false,"name":"friends","remote":true,"image":false,"upload":false,"maxUses":null,"expiresInMinutes":null}` | 201 invite view; expiry is current time plus minutes × 60 | 404 `"Unknown room."`; 400 name over 64 characters, maximum uses below 1, expiry minutes below 1 or out of range |
| `GET /api/admin/invites?room=<optional>` | Admin | None | 200 invite view array, including expired/exhausted invites; newest first, then code; all rooms if filter absent/empty | Common admin errors |
| `DELETE /api/admin/invites/{code}` | Admin | None | 204 | 404 `"This invite is invalid or has expired."` when missing |
| `GET /api/invites/{code}` | Anyone | None | 200 `{"room":"default","temporary":false,"used":false}`; does not consume a use. `used` is true when the caller's account redeemed this invite before and can still enter the room: then also for an expired or exhausted invite | 404 `"This invite is invalid or has expired."` when missing, expired or exhausted; 403 `"You can no longer enter this room with this invite. Ask an admin for access."` when the caller's account redeemed it before but cannot enter the room now |
| `POST /api/invites/{code}/redeem` | Account | None | 204; grants account invite rights and refreshes live permissions | 404 `"This invite is invalid or has expired."` for missing, temporary, expired or exhausted invites; 403 as for the check when the account cannot enter the room (rights taken away since, or banned) |

Redeeming an account invite sets `invited`, adds its remote/image/upload
grants, and preserves existing trust and bans. A non-empty invite name replaces
the permission's invite name. Each account redeems a code once: repeating it
grants and counts nothing, so it does not bring back what an admin took away,
and succeeds for as long as the account can enter the room, also when the
invite is exhausted or expired. Temporary invites are consumed only after a
successful room join, using the WebSocket `access` query parameter.

## Rooms, WebSocket and neko

| Method and path | Caller | Request | Response | Notable errors |
|---|---|---|---|---|
| `GET /api/rooms` | Anyone | No body | 200 array of `{"name":"default","access":"public","userCount":0,"open":true,"online":true}` ordered by name; `open` means caller may join; `online` that the room's desktop is connected; hidden rooms appear only if caller may join | 500 on storage failure |
| `GET /api/rooms/{room}/ws?access=<optional temporary invite>` | Anyone admitted by room access rules and bans | WebSocket upgrade with account/anonymous cookies; optional room-bound temporary invite | 101; JSON room protocol, starting with `welcome`; admission denial or an unknown room sends `kicked` and closes with code 4000 | unknown room (`not_found`); cross-origin upgrade rejected; banned/account/verified/invite admission denial |
| `POST /api/rooms/{room}/media` | Identity currently joined through the room WebSocket with image rights | Multipart form field `file`; PNG, JPEG, GIF, WebP, MP4 or WebM | 204; stores the file without its metadata (below) and broadcasts an image/video chat message | 404 `"Unknown room."`; 403 `"Join the room first."` / `"You are not allowed to post images."`; 415 `"Unsupported file type."`, or what to do about an image with too many pixels for its kind; 413 `"File is too large."`; 400 malformed multipart or missing/duplicate field; 429 `"You are sending messages too fast."` |
| `GET /neko/{room}/api/ws?token=<neko token>` | A tab currently in the room, with the neko token the room WebSocket issued to it | WebSocket upgrade; messages follow neko's protocol, except that requests for a capture pipeline (`signal/request`, `signal/video`) always get the room's stream, and the list of the desktop's Downloads folder (`filetransfer/update`) is only passed on, or asked for, with upload rights | neko's messages | 404 unknown room or disallowed path; 403 for a token the server did not issue or whose tab has left; 502 if neko is unavailable; closed when the tab leaves or is kicked |
| `GET /neko/{room}/api/filetransfer?token=<neko token>&filename=<name>` | Holder of a per-tab neko token with upload rights | A file in the desktop's Downloads folder | The file, always as a download (`Content-Disposition: attachment`, `application/octet-stream`, `nosniff`, `Content-Security-Policy: sandbox`): it is never displayed as a page of this site | 403 `"You are not allowed to download files from the room."` without upload rights; 403 for a token the server did not issue or whose tab has left; upstream errors; 502 if upstream unavailable |
| `POST /neko/{room}/api/filetransfer` | Holder of a per-tab neko token with upload rights | Query and body follow neko's file-transfer plugin (an upload); its `DELETE` and subpaths are not proxied (the server deletes for a tab, see `file_delete` below) | Upstream response | Upstream auth/permission errors; 404 unknown room or disallowed path; 403 for a token the server did not issue or whose tab has left; 502 if upstream unavailable |

The proxy accepts exactly these three requests and removes `Origin` before
forwarding. Other neko APIs are inaccessible, and so are neko members the
server did not create: their tokens are refused. No separate CozyCast JSON
schema applies to proxied requests or responses.

The room WebSocket carries presence, chat, typing, activity, mute and pause
status, rights, room settings, remote ownership, moderation and per-tab neko
tokens.
A tab sends a chat message as `{"type":"chat_send","body":"…","ref":7}`;
`ref` is its own number for it (optional). Once the message is in the chat
the tab gets `{"type":"chat_sent","ref":7}`. Any other message can have a
`ref` too: whatever is refused is answered with an `error` message that names
the `ref` it had. The web app sends one with `chat_edit`, `restart`, `vpn`,
`file_delete` and `file_play`, to say what went wrong where it was asked for.
A tab sends `{"type":"muted","muted":…,"paused":…,"listening":…}`:
`paused` (only with `muted`) means the stream is paused, `listening` (only
without `muted`) that the sound plays without the picture. A user is muted
and paused when all their tabs are, and listening when every tab that is not
muted is listening.
`welcome.windowTitle` is the title of the window in front on the room's
desktop (`""` if unknown); `{"type":"window_title","title":"…"}` follows when
it changes (see `docs/architecture.md`).
`welcome.restart` is a boolean indicating whether the room can be restarted.
Clients send `{"type":"restart"}` to restart the room's desktop; admins are
always allowed and trusted users are allowed once per hour per room. The
server broadcasts `{"type":"restarting","by":"<nickname>"}` to everyone
before restarting. Disabled, unauthorized and cooldown requests receive an
`error` message through the usual room protocol.
`welcome.vpn` is the VPN the room's browsing goes through and what it can be
switched to,
`{"choice":"mullvad:SE","state":"up","server":<server>,"services":[{"id":"mullvad","servers":524,"countries":[{"code":"SE","servers":31,"cities":["Gothenburg",…],"name":"","ping":9,"speed":0}],"unsorted":[]}]}`.
`choice` is a service's country (`"mullvad:SE"`) or city
(`"mullvad:SE/Gothenburg"`), where the server is picked, a server's id, or `""`
for no VPN. `state` is `connecting`, `up` or `down` (`""` without one) and
`server` the one the choice came to (`null` if there is none any more). A
country has its nearest `ping` and fastest `speed`, and its server's `name` if
it has only one; `unsorted` are servers whose country is not known. It is all
`null` if there are none or the room cannot use one.
`{"type":"vpn","vpn":…}` follows when it changes. Clients with the remote right
send `{"type":"vpn","choice":"mullvad:SE"}` to switch it for everyone; with
remote ownership nobody else may hold the remote. The same place again goes to
a server there that was tested to be nearer since, if there is one. The others
get `{"type":"vpn_switched","by":"<nickname>","country":"SE","name":""}`, with
the server's name if it was chosen itself (both `""` for no VPN).
`{"type":"vpn_servers","choice":"mullvad:SE"}` is answered with
`{"type":"vpn_servers","place":"mullvad:SE","servers":[<server>,…]}`.
`{"type":"vpn_test","choice":"mullvad:SE"}` pings the servers of a country, a
city or a whole service (`"mullvad:"`): `vpn` and `vpn_servers` messages with
the results come first, then `{"type":"vpn_tested","place":"mullvad:SE"}`.
`{"type":"vpn_check"}` sends 200 small packets through the VPN in use and is
answered about ten times a second with
`{"type":"vpn_check","server":"<server id>","packets":200,"lost":[0,0,1],"ping":0,"done":false}`:
`lost` has the packets lost in each fortieth that is over, and `ping` (ms) is
there when it is `done`. A room can be checked 3 times in a row and then every
20 seconds. All of these need the remote right.
Clients with the upload right send `{"type":"file_delete","name":"<file>"}`
to delete a file of the desktop's Downloads folder, and
`{"type":"file_play","name":"<file>"}` to play one on the desktop (in VLC,
fullscreen); playing also needs the remote right, and with remote ownership
nobody else may hold the remote. The tab that asked gets
`{"type":"file_result","action":"delete"|"play","name":"<file>","error":"…"}`,
with `error` `""` if it worked (see `docs/architecture.md`).
With the `watchlog` setting on, `welcome.playing` is the episode VLC or Firefox
plays on the desktop (`{"animeId":…,"title":"…","titleEnglish":"…","episode":5,"linked":false}`; `linked` when its name was
linked to the show before and the show is not AniList's guess; `animeId` `0` when the
show was not recognised; `null` when nothing is) and `welcome.watch` the open
suggestion to mark an episode watched (`null` when there is none);
`{"type":"playing","playing":…}` and `{"type":"watch","proposal":…}` follow
when they change, `proposal` `null` once it was saved, or for those it does
not ask. While an episode plays, `welcome.watchMine` and
`{"type":"watch_mine","mine":{"seen":0.12,"at":0.7,"length":1440,"mark":"auto"}}`
say where it stands for the one they are sent to, and nobody else: the share
of it they saw, from where on it is marked by itself, its seconds (`0`
unknown), and what they said ahead with
`{"type":"watch_mark","mark":"auto"|"yes"|"no"}` (`error` "No episode is
playing." without one). Yes and no are their answer when it ends: they are
not asked. An account that left the watchlog (`watchlogOff` on its user) gets
`playing` and `watch` as `null` always. A
suggestion is `{"id","animeId","title","titleEnglish","coverUrl","episodes","episode","file","applyAt","viewers":[{"key","nickname","coverage","checked","answered","earlier","earlierToo"}]}`,
and `viewers` is only the one it is sent to: nobody sees the others.
`coverage` is the share of the episode they saw (0 to 1); `checked`, their
answer if they do not give one (yes from 70%, no from 20%); `answered`
that they said themselves whether they watched it, `earlier` how many of
the show's episodes before this one they have not marked, `earlierToo`
that those are marked with their yes, `applyAt`
when it is saved by itself (unix ms; `0` while `animeId` is `0` or `episode`
is past the show's `episodes`). A tab sends `{"type":"watching","watching":true}` while the stream runs in it
with its picture and its sound (not paused, not sound only, not muted), and `false` when it stops:
only such tabs count as having seen an episode. Nobody else is told. Those
a suggestion asks send
`{"type":"watch_episode","id":…,"episode":6}`,
`{"type":"watch_earlier","id":…,"earlier":true}` (the episodes before it
they have not marked are marked too when it is saved with their yes;
`false` takes that back; neither answers nor delays it),
`{"type":"watch_anime","id":…,"animeId":<AniList id>}` and
`{"type":"watch_answer","id":…,"checked":true}` (whether they watched it
themselves; once everyone asked has answered it is saved; `error` "Pick the
show first." for yes without a show that has the episode); anyone else gets
`error` "You are not asked about that episode.". A change of the episode or
the show restarts the wait before it saves by itself. Accounts in the room
that take part in the watchlog send
`{"type":"watch_link","animeId":<AniList id>}` (the show of the episode that
plays, remembered for the name it goes by; `error` "No episode is playing."
without one); others get `error` "You are not allowed to do that.". Those
of them with the remote right (and the remote, where the room respects who
holds it) send `{"type":"watch_open","animeId":…,"episode":8}`: the
episode opens in the desktop's Firefox, at the show's `watchUrl`: in
the tab that has it or another of the show's episodes, else in a new tab (`error` for a show without one, or a desktop that cannot). A
suggestion that is gone is `error` "That suggestion is gone.".
An unknown room upgrades successfully, sends
`{"type":"kicked","reason":"not_found"}`, then closes with code 4000.
Other `kicked.reason` values are `banned`, `account`, `verified`, `invite`,
`kicked`, `deleted`, `session` and `room_changed`.

On join or a `{"type":"neko_token"}` request, failure to issue a token
because neko failed sends `{"type":"neko_unavailable","message":"..."}`
with a user-facing explanation. Clients can retry the token request while
keeping the chat connection. A successful request sends the usual `neko`
message with `token` and `path`.

Clients send `{"type":"preview"}` for a small still of the desktop, without
receiving the WebRTC stream. Only the asking tab receives
`{"type":"preview","image":"data:image/jpeg;base64,...","time":<unix ms>}`.
The JPEG fits inside 320×180, preserves the desktop's aspect ratio and is
never upscaled. `time` is when the shot was taken; all tabs share a shot for
1.5 seconds and simultaneous requests share one capture. A tab has one
preview request at a time; extra requests while it waits are dropped. The
same room admission rules as watching the stream apply. An offline desktop
or a failed capture answers `{"type":"preview","image":""}` (no `time`).
Preview requests run independently of the tab's later messages.

`welcome.desktop` is `"online"` or `"offline"`. When the room's neko has been
unreachable for 5 seconds the server broadcasts
`{"type":"desktop","state":"offline"}`, and `{"type":"desktop","state":"online"}`
as soon as it is back. While offline, token requests get the `offline` message
again instead of `neko_unavailable`; clients wait for `online` and then ask
for a token. During those 5 seconds a token request is not passed to neko: it
is answered when neko is back (`neko`) or declared offline. Chat and
everything else keep working: what asks the desktop (token requests, file
actions, `remote_reset`) is answered when the desktop answers, and later
messages of the tab do not wait for it. A tab has one token request at a
time; another one sent meanwhile is dropped, the pending answer covers it.

See [the protocol definitions](../server/internal/hub/protocol.go) for message
fields and types. Admission and effective rights are described in
[architecture](architecture.md#permissions).

Chat media files are limited to `COZYCAST_MAX_UPLOAD_MB` MiB (default 10;
positive integer). Uploads stream to temporary files; request bodies allow
an additional 64 KiB of multipart overhead, with the file limit checked
separately. Permission is checked before reading and again before posting.
Content determines the type and extension; the supplied filename and MIME
type do not. Chat images undergo a dimension check with the same limits as
avatars and a full decode (all GIF frames, together at most 100 megapixels;
GIFs with plain text extensions are refused). JPEG, PNG and WebP images are then
stored without their metadata (place, time, camera, comments); only the
orientation and the colour profile are kept, and the picture is not compressed
again. In MP4, QuickTime and WebM videos the metadata, and in the first two any
track that is neither picture nor sound, is overwritten in place. GIFs are
stored unchanged. MP4 requires an ISO BMFF `ftyp` signature at offset 4;
WebM requires an EBML header. Media files are deleted when their chat messages
are removed or pruned.

## Uploaded files

| Method and path | Caller | Response | Notable errors |
|---|---|---|---|
| `GET /media/avatars/{file}` / `HEAD /media/avatars/{file}` | Anyone | File with `Cache-Control: public, max-age=31536000, immutable` | 404 missing file or invalid filename/path |
| `GET /media/chat/{file}` / `HEAD /media/chat/{file}` | Anyone | File with `Cache-Control: private, max-age=3600`; supports byte ranges (206), including video seeking | 404 missing file or invalid filename/path; 416 unsatisfiable range |

Filenames must match `^[0-9a-f]{32,64}\.(png|jpg|jpeg|gif|webp|mp4|webm)$`;
new uploads use 32 random hex characters and imported avatars may use 64.
Content types are fixed by the extension (`jpg`/`jpeg` → `image/jpeg`, other
image extensions → their `image/*` type, videos → `video/mp4`/`video/webm`),
never sniffed. Responses set `X-Content-Type-Options: nosniff` and
`Content-Security-Policy: default-src 'none'; sandbox`.

## Web UI

| Method and path | Caller | Request | Response | Notable errors |
|---|---|---|---|---|
| `GET /{path...}` / `HEAD /{path...}` | Anyone | No body | Embedded static file; missing paths fall back to `index.html` for client-side routing | Static file server errors; not a JSON API |
