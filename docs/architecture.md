# Architecture

How the server is put together and why. The old CozyCast behaviour this
replaces is documented in the inventory used for the rewrite; deviations from
it are deliberate and listed under [Changes from CozyCast](#changes-from-cozycast).

## Processes

- **server** (Go, `server/`): accounts, sessions, rooms, chat, permissions,
  uploads, the web UI, and the admin of every neko instance.
- **room-<name>** (neko, `worker/`): one per room. Desktop, capture, encoding,
  WebRTC, input. Configured by environment; never patched.

## Identity

Every connection has an **identity key**, which groups all tabs of one person:

| Who | Key | Display |
|---|---|---|
| Account | `u:<user id>` | nickname, colour, avatar from the account |
| Anonymous | `a:<anon id>` | "Anonymous", colour derived from the anon id, default avatar |

The anon id is a hash of the random value in the `cozy_anon` cookie (HttpOnly,
1 year), so an anonymous user keeps their identity across reloads and
reconnects (and can still edit their own messages). Everyone in the room sees
the anon id; the cookie value itself is never sent to other users, so knowing
an anon id is not enough to act as that person. Bans on anonymous users apply
to the anon id **and** the IP address.

Each browser tab is additionally a **client** with its own id, which is also
its neko member id. Its IP is recorded at join. An anonymous ban stores the
target's anon id and the IP of its most recently joined live tab, and removes
all tabs of every anonymous identity in that room with a tab on that IP.
Accounts on the IP are unaffected; an ordinary kick removes only its target.

Account ids are never reused after deletion. Chat retains an account's
identity key after its user reference is cleared, so a new account cannot
inherit that account's message edit rights.

## The neko admin token

neko runs as the desktop's user, so whoever holds the remote can read the
admin token of their room's neko (the desktop has a terminal) and use neko's
admin API from inside the room. Hiding the token would mean running neko
under another user than the desktop, which needs a patched image. So the
person holding the remote is treated as in control of their room's neko, and
that is kept from reaching further:

- Configured rooms derive their token from one secret and the room's name
  (`config.NekoToken`, `worker/entrypoint.sh`), unchanged. Registered rooms get
  32 random bytes encoded as URL-safe base64, stored as-is in SQLite. The
  admin API returns a token only at registration or rotation, never in lists.
  Their worker receives `COZYCAST_NEKO_TOKEN`, which takes precedence over
  derivation. Neither that variable nor `COZYCAST_NEKO_SECRET` reaches the
  desktop's processes; only the resulting `NEKO_SESSION_API_TOKEN` does.
- Every room is on its own Docker network, shared with the server only and
  with no route out. The server forwards the room's media port and is its
  proxy to public internet addresses
  ([what a room can reach](guide.md#what-a-room-can-reach)).
- The proxy only lets through neko tokens the server issued to a tab still
  in the room, so a member created with the admin token is no use from
  outside.
- The room containers run with `no-new-privileges` (`compose.yaml`): neko's
  image gives the desktop user passwordless sudo, and this turns it off. The
  remote holder is an ordinary user in the container, not root.

Every 30 seconds the server compares neko's members with the tabs in the
room, deletes members that belong to no tab and sets profiles that differ
from the tab's rights again (`Room.checkMembers`). This repairs what a failed
call to neko left behind (a rights change that did not reach neko). It also
undoes changes made with the admin token, but it is not a defence against
them: someone on the desktop can repeat a change faster than it is undone.
What ends that is taking away their remote right and restarting the room.

## Auth

- Passwords: bcrypt (cost 10). Hashes imported from CozyCast (`$2a$10$…`)
  verify unchanged.
- Sessions: opaque random token in the `cozy_session` cookie (HttpOnly,
  SameSite=Lax, Secure when served over HTTPS). The database stores only its
  SHA-256. Sessions expire after 30 days without use; use slides the expiry
  at most once an hour and renews the cookie with the same 30-day lifetime
  when the database expiry is extended. Invalid sessions are never renewed.
  Logout deletes the session and closes its live room tabs. Password change
  deletes every other session and closes their tabs, keeping the current
  session's tabs. An admin password reset deletes all of the user's sessions
  and closes all of their tabs. Disabling or deleting an account deletes its
  sessions and closes its sockets.
- The room WebSocket authenticates with the same cookie during the upgrade;
  same-origin is enforced on upgrade, so other sites cannot open it.
  Account identities carry the stored session hash internally, and each tab
  retains it; it is never sent to clients. After deleting session rows, the
  HTTP layer tells the hub to remove matching tabs across all rooms with
  kick reason `session` and close code 4000, using the ordinary kick cleanup
  for neko members and proxy connections. A join reads session, account and
  rights again itself, and once more if something was revoked meanwhile, so
  a tab that authenticated just before a revocation is not let in after it.
- Login and registration are rate limited per IP (for IPv6, here and for
  bans, per /64 network: a home or phone has a whole one). With
  `COZYCAST_TRUST_PROXY=true`, the client IP is the last entry of the last
  `X-Forwarded-For` header, validated as an IP (IPv4-mapped addresses are
  unmapped); an invalid entry falls back to the peer address. Use exactly
  one proxy in front: it must append to `X-Forwarded-For`, and the server
  must not be reachable around it.

`cozycast reset-admin` reads the usual configuration and applies database
migrations, then resets or creates `admin` using
`COZYCAST_INIT_ADMIN_PASSWORD`. It validates and hashes the password before
opening the database, then restores admin rights, enables the account and
deletes its sessions in one short transaction. Existing profile and
verification fields are preserved; a newly created admin is verified. It
exits without starting listeners, rooms or the legacy import. It does not
notify a separately running server's hub, so its session deletion cannot
close room sockets already open in that process. See the
[recovery instructions](guide.md#reset-the-admin-password).

`cozycast export` and `cozycast import` move a server's data directory to
another server (`server/internal/transfer`, [Moving the server](guide.md#moving-the-server)).
The export is a gzipped tar: a manifest first, then the database
as `VACUUM INTO` copied it, so it is consistent while the server runs, then
the other files (uploaded pictures, the tunnel's key, certificates). The
import unpacks into a folder inside the data directory, checks the archive
to its end, opens the database (which migrates an older one) and only then
replaces what was there. It needs the server stopped.

## Data (SQLite)

One file, `data/cozycast.db` (and one for the watchlog, below), WAL mode, foreign keys on. Schema migrations are
embedded SQL files applied in order at startup (`server/internal/store/migrations`).
The migration runner uses one connection with foreign keys disabled outside
the migration transactions, checks `PRAGMA foreign_key_check` before each
commit and restores enforcement afterward. A failed check rolls the migration
back. The users rebuild preserves ids and seeds its AUTOINCREMENT sequence
from both existing users and numeric account identity keys retained in chat.

- `users`: id, username (lowercase, unique), password_hash, nickname,
  name_color, avatar (file name or empty), admin, verified, disabled,
  created_at, watchlog_off (left the watchlog, below).
- `sessions`: token_hash, user_id, created_at, expires_at, last_seen_at.
- `settings`: key/value. `message` (front page text), `registration`
  (`open` | `invite`).
- `registered_rooms`: name (primary key), neko_url, neko_token, created_by
  (user ID, SET NULL on account deletion), created_at (unix seconds).
  Registrations are independent of settings and have no owning node yet.
  Configured rooms take precedence over registrations with the same name,
  with a startup warning; the shadowed registration is retained.
- `rooms`: name, access (`public` | `account` | `verified` | `invite`),
  hidden, remote_ownership, default_remote, default_image,
  default_upload, screen (desktop size, e.g. `1280x720@30`, applied through
  neko's API), stream (which capture pipeline viewers watch, e.g.
  `b2500-s100-veryfast` = 2.5 Mbit/s at full size, x264 preset veryfast).
  The worker generates one pipeline per bitrate, stream size and preset
  (`worker/entrypoint.sh`, configurable via
  `STREAM_BITRATES`/`STREAM_SCALES`/`X264_PRESETS`); neko only runs those
  being watched, and the server learns the list from neko when it connects.
  Everyone in a room watches the same pipeline, so a room encodes once.
  The server enforces this: it carries each tab's neko WebSocket itself,
  rewrites requests for a pipeline to the room's stream, and moves
  connected viewers when the setting changes. Rooms themselves come from configuration (`COZYCAST_ROOMS`); a row
  holds their settings. Clearing a room's screen applies
  `COZYCAST_DEFAULT_SCREEN`, one container default for the rooms on the
  server (a room on another computer keeps the size that computer set),
  parsed and validated at startup. Compose sets it from the same `SCREEN` value as
  `NEKO_DESKTOP_SCREEN`; when unset, clearing leaves the desktop size alone.
- `room_permissions`: (room, user_id) unique; remote, image, upload, trusted,
  invited, invite_name, banned, banned_until.
- `anon_bans`: room, anon_id, ip, banned_until.
- `invites`: code, room, temporary, name, remote, image, upload, uses,
  max_uses, expires_at, created_at.
- `chat_messages`: id, room, identity key, user_id, nickname/colour snapshot,
  anonymous, type (`text` | `image` | `video`), body, media, edited,
  created_at. Kept for 1 hour, at most 1000 per room; media files are deleted
  with their message.
- `vpns`: id, name (unique), config (the WireGuard file as imported, with its
  private key), country (guessed from its name, then where its last test came
  out), provider (`mullvad` if it leads to all of its servers), created_at.
- `room_vpns`: room (primary key), choice. What a room is switched to: a
  country, a city or a server (`docs/api.md`); no row = no VPN.
- `vpn_lists`: provider (primary key), servers (JSON), fetched_at.
- `vpn_measured`: server (primary key), ping (ms), speed (bit/s), measured_at.

### The watchlog's database

The watchlog has its own file, `data/watchlog.db`, with its own migrations
(`server/internal/store/migrations/watchlog`), so that the main database is
the same with and without it: a server from before the watchlog runs on the
main one as it is, and deleting `watchlog.db` (with the server stopped)
empties the watchlog and nothing else. Only the setting `watchlog` and who
left the watchlog (`users.watchlog_off`) are in the main database: leaving
is a choice about the account, and emptying the watchlog must not take
anyone back in. Accounts are known here by their id; nothing checks it
against `users`, so the server removes an account's rows when the account is
deleted, and shows nothing of ids it does not know. Exports carry the file
along.

- `anime`: id (the AniList id), title, title_english, episodes (NULL while
  unknown), cover_url, added_at. Shows on the watchlog.
- `anime_aliases`: alias (a file name's title, normalised), anime_id. File
  names matched to a show before.
- `watch_sites`: host (lower case, without `www.`), anime, added_at (when
  it was said): sites said to be anime sites or not, below.
- `watched_episodes`: (user_id, anime_id, episode) primary key, source
  (`manual` | `auto`), watched_at: one row for each episode someone has
  watched. Deleted with the show.
- `watch_list`: (user_id, anime_id) primary key, mode (`planned` | `new` |
  `following` | `casual` | `hold` | `dropped`), changed_at, with_locked: a
  show on someone's list. Deleted with the show.
- `watch_with`: (user_id, anime_id, other_id) primary key, mode (`auto` |
  `yes` | `no`), hits, missed: who someone watches a show with, below.
  Deleted with the show.

### Diagnostics

What the server keeps for troubleshooting is in `data/diagnostics.db`
(`server/internal/diag`), shown to admins under Admin > Diagnostics
(`docs/frontend.md`): one table, `entries` (ts in unix ms, kind, level,
room, msg, attrs as JSON). Kinds:

- `event`: log records from Info up.
- `boot`, `shutdown`: a boot after a run without a shutdown (a crash, a
  kill for running out of memory) says so, with when that run was last seen.
  Go writes how it ended the server (an unrecovered panic, a fatal error)
  to `data/diagnostics/crash.txt` (`debug.SetCrashOutput`); the next boot
  keeps it as a dump (`crash-<unix ms>.txt.gz`, public IP addresses
  masked) and its first line as `crash`. A boot after a run without one
  was ended from outside: running out of memory, power, a kill.
- `request`: requests that failed (5xx) or took over a second, by route;
  WebSockets, the neko proxy and uploads only when they fail.
- `outbound`: each request to AniList (what for: `caller` = `http_search`,
  `http_add`, `room_detect`, `room_pick`, `airing`; `op`; status, duration,
  bytes sent and received (unpacked), AniList's `X-RateLimit-Remaining`
  and `Retry-After`, how it failed; kept once the answer has been read), and
  the rooms' play helper (`worker/play.py`): opening and playing one entry
  each, the 5-second status polls one per minute, room and operation with
  count, errors, average and longest duration. Rooms log `anime detection`
  events with how a file's show was found (`alias`, `search`,
  `search_words`, `miss`), never which show: what a room watched is left
  out.
- `sample`: every 10 seconds, the watchdog's health sample (Debug level):
  goroutines, memory, scheduling latency, mutex waits, GC and process CPU,
  open files, load, the container's CPU/memory/IO pressure and CPU
  throttling, the machine's free and total memory, people in the rooms
  (counted without waiting for a room's lock), the memory of the room that
  uses the most and its cap (each room's helper, `worker/window-title.py`,
  is asked every 10 seconds; a program the kernel ended there for lack of
  memory is a warning, `out of memory: programs ended`, with whether it was
  the browser itself; tabs unloaded and a browser that started again are
  `room memory: …` events, with how many and the memory, swap and stalls,
  never which pages; an admin's snapshot
  asks it `GET /memory/detail` for what makes that memory up: anon, file
  cache, shared memory, `/dev/shm`, times at the cap, and the programs by
  name with their resident memory, never their arguments or windows),
  connections, requests
  under way and the oldest of them, the
  longest-held lock, how long the databases' write locks took, TLS
  handshake failures and dropped entries.
- `stall`: the watchdog (`diag.Watchdog`, every 5 seconds) found the server
  stuck, and later well again with how long it was: the hub's lock, a
  room's or a room's chat lock (chat is written to the database under
  its own lock, so a busy database holds up the chat, not the room) held
  over 5 s (`diag.Mutex` and `diag.RWMutex` know since when they
  are held, so nothing has to take them to find out), a database's write
  lock (`BEGIN IMMEDIATE`, one try at a time) taking over 3 s or failing, a
  request other than the long-lived ones running over 15 s, or the
  watchdog itself running 2 s late. The first entry of a stall names a
  dump in `data/diagnostics/` (at most one per 10 minutes): locks,
  requests under way, the probes, the last samples, and the goroutine and
  mutex profiles, with public IP addresses masked. `SIGUSR1` keeps a dump
  at any time (`docker compose kill -s USR1 server`), for when nothing
  answers; the dump can be read once the server does again, and the
  container's log says it was made. Entries are kept 7 days (health samples 3), at
most 200,000, removed hourly. The file is not exported, nothing in it
refers to an account, and deleting it and `data/diagnostics/` (or
`DELETE /api/admin/diagnostics`) loses nothing but history; a file it cannot read is replaced at startup.
`COZYCAST_DIAGNOSTICS=false` (`DIAGNOSTICS=false` in `.env`) turns it off. It is written by one goroutine
in batches; when that falls behind, entries are dropped and counted, never
waited for.

Nothing in it, or on stderr, says who: the log handler (`diag.Handler`)
keeps only the attributes on its allowed list (rooms, errors, statuses,
ports, counts; never accounts, usernames,
nicknames, identity keys, client or member ids, file names, shows or
episodes, addresses of
pages, search text) and scrubs messages and values: public IP addresses
become `<ip>` (private, loopback and link-local ones stay: they are the
server's, its rooms' and the tunnel's), URLs keep only scheme and host,
e-mail addresses and token-like strings are masked, and text is cut to 500
bytes. Requests are named by their route pattern
(`PUT /api/watchlog/progress/{anime}/{username}`), never their path. The
HTTP servers' own errors go through it too, except failed TLS handshakes,
which are only counted. Compose limits Docker's container logs to 3 files
of 10 MB per container, written without blocking (`x-logging`).

## Permissions

Per room, an identity's effective rights are computed in one place
(`room.Rights`) and pushed everywhere they matter (the browser, neko's member
profile, upload endpoints) whenever any input changes:

- **remote**: trusted ∨ permission.remote ∨ room.default_remote ∨ temporary invite grant ∨ given
- **image** (chat images/videos): account ∧ (trusted ∨ permission.image ∨ room.default_image ∨ grant)
- **upload** (files into the desktop): trusted ∨ permission.upload ∨ room.default_upload ∨ grant ∨ given
- **admin**: global account flag; admins are also trusted everywhere.

"given" is what an admin gave one anonymous user in the room (remote,
upload). There is no account to store it on: it lasts while that user is in
the room, and is gone once their last tab leaves, which a page reload does
too. Unlike an invite it lets nobody into a room.

Admission to a room:

| access | who may join |
|---|---|
| public | everyone not banned |
| account | accounts, invited, admins |
| verified | verified accounts, invited, admins |
| invite | invited or trusted accounts, temporary-invite holders, admins |

Bans are checked first and apply to admins too, except that an admin can
always unban through the admin pages.

Remote control is neko's "host". `remote_ownership` maps to neko's
`implicit_hosting = false`: an occupied remote cannot be taken, only released
or reset by an admin. The server follows neko's host changes over an admin
WebSocket and broadcasts who holds the remote. Containers boot with implicit
hosting off so ownership remains enforced until the server explicitly sets
the room's value during preparation and after every observer reconnect,
including turning it on for rooms without remote ownership. The observer
has a 10-second dial deadline, requires `system/init` within 10 seconds,
and pings every 20 seconds with a 10-second deadline. Failed connections
reconnect with backoff (1 s doubling to 10 s); healthy quiet connections have
no read deadline.

When the observer has been gone for 5 seconds (or the room never reached neko
within 5 seconds of starting), the room tells every tab the desktop is offline
(`desktop` message, `welcome.desktop`) and stops issuing neko tokens; shorter
drops stay silent. The observer's next successful connect announces it online
again, and tabs ask for a token at once instead of waiting for their backoff.
An offline neko is not sent changed rights and settings; it gets them when
the observer is back.
Admins see the time it went offline in the Rooms tab.

## Tunnel

With `COZYCAST_TUNNEL_PORT` set, the server runs one end of a WireGuard
tunnel in the process (`internal/tunnel`: wireguard-go on gVisor's network
stack, no root or kernel module). Paired rooms, on other computers, are
peers; their neko URL is an address inside `COZYCAST_TUNNEL_NET`, and every
connection to such a room (API, observer, proxied WebSockets, file
transfers, title and play helpers) is dialed through the tunnel instead of
the network. The server's private key is `wireguard.key` in the data
directory. See [home-hosting.md](home-hosting.md).

## VPN

Rooms reach the internet only through the server's proxy
(`internal/egress`), so the proxy decides where their connections go out.
`internal/vpn` gives it WireGuard tunnels to choose from, in the process like
the one above.

- **The room's exit.** The proxy knows a client by its address: the room whose
  neko is there (`exits.go`; host names are looked up at most every 5
  seconds). Each room has one `egress.Exit`, which holds all its open
  connections. A switch closes every one of them, including plain HTTP's kept
  for the next request, and drops those still being made: nothing goes out the
  old way afterwards. A client that is none of the rooms goes out directly
  only while no room has a VPN.
- **Names** are looked up through the VPN, at the config's `DNS`, or 1.1.1.1
  and 9.9.9.9 if it has none. What the proxy refuses (private addresses, port
  25) it refuses there too, so a room cannot reach the VPN's own network.
- **It fails closed.** While the VPN does not answer, requests get a 502. The
  choices are loaded before the proxy starts, so a restart opens no gap.
- **Mullvad.** One key works at all of Mullvad's servers, and Mullvad publishes
  their list with addresses and public keys
  (`api.mullvad.net/www/relays/wireguard/`). So one config is enough: if it is
  Mullvad's, the others are made from it. The list is saved and loaded again
  daily. Proton has a key per server, and so a config per server.
- **Which server.** A country or city stands for the nearest of its servers
  that were tested, or any of them if none was. If it stops answering, the room
  goes through another one there, and that one is left out for 10 minutes. A
  server chosen for itself is never replaced.
- **Pings** are WireGuard handshakes, one small packet each way. They are only
  sent when someone presses Test: to one server in each city, or up to 30 in
  one city. Services do not publish how busy their servers are.
- **The check** counts what a connection in use loses, which makes a video
  stutter and which no ping shows: 200 questions in 4 seconds to the VPN's own
  name server. An answer after more than a second counts as lost. Pings would
  not do: Proton lets about 5 a second through, whoever they are for.
- **The time zone.** Websites compare the browser's with where its address is;
  YouTube does not play if they do not match. So the server works out the one
  of the room's exit (`zone.go`: by country, and by city or US state where a
  country has several) and tells the room's play helper (`POST
  /timezone?zone=<name>`, `hub/zone.go`) at every change, when the room
  connects or wakes, and every 30 seconds. Firefox waits for it at the helper
  (`GET /timezone`) and sets `timezoneOverride` on its tabs
  (`worker/firefox/mozilla.cfg`), which pages, their frames and workers see at
  once, without loading again. It is kept in the profile for the tabs Firefox
  opens as it starts. Service workers and other programs keep the desktop's.
  Without a VPN it is this server's own country, which it asks
  `www.cloudflare.com/cdn-cgi/trace` once, when the first room needs it.
- **Connections.** A server is connected while a room is switched to it or an
  admin tests it. Rooms on the same one share the connection: a second with the
  same key would end the first. It counts as down after 25 seconds of sending
  without an answer, or 3 minutes after its last handshake, and the rooms'
  connections through it are closed then, as nothing else would end them.
  wireguard-go keeps trying, so it comes back by itself.
- **Configs** are `wg-quick` files with one `[Peer]`. Commands in them
  (`PostUp`) are ignored, `AllowedIPs` is respected.
- **Who.** Admins manage the VPNs. Switching needs the remote right and
  respects who owns the remote, like playing a file. Rooms whose traffic does
  not pass the proxy are not offered any (`proxied` in `exits.go`): only paired
  rooms and, with `COZYCAST_ROOM_PROXY` set, those in `COZYCAST_ROOM_MEDIA`.

Measured on a 2-core VPS: a 14 Mbit/s video takes 4 % of a
core, and the most one core carries is about 1 Gbit/s. The distance to the VPN
limits a single download: 169 Mbit/s at 30 ms, 52 Mbit/s at 120 ms.

## Room registration and runtime lifetime

At startup the server loads configured rooms and SQLite registrations through
one runtime config builder (neko client, default screen, title and play helpers,
play token). Admin registrations immediately enter the hub's synchronized room
map and start the same settings load, readiness retry, observer, member check
and title polling as startup rooms. Connection status means the authenticated
neko observer has received its initial state and remains connected.

Removing a room unpublishes it, rejects joins through stale references, sends a
terminal `not_found` kick, closes proxied neko sockets and HTTP transfers, and
cancels and waits for its background work. URL/token changes replace the runtime
and send `room_changed`, telling viewers to reopen the room. Neither operation
removes settings, permissions or chat history; normal chat retention still runs.
Registered rooms have no Docker restart hook. Container creation, owning nodes
and tunnels remain future work. `COZYCAST_ROOMS` must name at least one room or be
`none`.

## Room WebSocket

`GET /api/rooms/{room}/ws[?access=<temporary invite>]`, JSON messages
`{"type": ..., ...}`. The temporary invite, if any, is checked against this
room and only counted once the join succeeds. Message types are defined in
`server/internal/hub/protocol.go` and mirrored in `web/src/room/protocol.ts`.

Admin actions that change stored state (registrations, permissions, bans, room settings)
are REST endpoints; they notify the hub, which applies the change to live
connections immediately.

Room restarts are disabled by default. With `COZYCAST_ROOM_RESTART=true`
(`ROOM_RESTART` in `.env`), the server asks the room's helper
(`worker/hibernate.py`, `POST /restart`, with the room's own token): it tells
supervisord to shut down, the container ends, and Docker starts it again
(`restart: unless-stopped`). The server needs no access to Docker, and a
restart can only reach that one room, also one on another computer. Whoever
holds the remote could end their own room before, too: the desktop's user
may talk to supervisord. It does not help when the room is so stuck that the
helper does not answer (logged as `restart room`).

A server that controls Docker (`COZYCAST_DOCKER=true`, as in
`compose.room-on-demand.yaml`) restarts its own rooms through it instead,
with the Docker Engine Unix socket (`COZYCAST_DOCKER_SOCKET`, default
`/var/run/docker.sock`) or a proxy to it. It inspects its own container using
its hostname to find the Compose project, falling back to
`COZYCAST_DOCKER_PROJECT` if that fails. Without either project it logs a
warning and matches by service name only; ambiguous matches are rejected. A
room's neko URL hostname is its Compose service name (e.g. `room-default`).
Each restart looks up the running container again by Compose labels, then
restarts it with a 10-second stop timeout.

`welcome.restart` advertises availability. Admins may restart at any time;
trusted users may restart once per hour per room, shared across users and
tabs. Every accepted restart, including an admin restart, starts that
cooldown. It is held in memory and resets when the server restarts. The
server broadcasts `restarting` with the requester's nickname before issuing
the restart asynchronously; failures are logged. Browsers reconnect
their desktop streams and obtain fresh neko tokens. The desktop restarts for
everyone; Firefox restores the previous tabs from its saved session after
both clean shutdowns and crashes, without a recovery prompt.

Mounting the Docker socket itself would grant the server control over Docker
on the host: a compromised server could control other containers and the
host. So no compose file here does; `compose.room-on-demand.yaml` uses a
proxy that only lists containers and starts, stops or restarts one.

## The room's memory

A room's container has a memory cap (`ROOM_MEMORY`, `mem_limit` in
`compose.yaml`): `./cozycast.sh start` gives the rooms all but 1200 MB of
the machine (an eighth on a big one), split evenly, as the system and
Docker alone use about 650 MB. At the cap the kernel ends a program of the
room: Firefox marks those of its tabs to go first (`oom_score_adj`), those
of tabs nobody looks at before the one in front, as otherwise it would be
the largest, Firefox itself. The room does not swap unless
`ROOM_SWAP` is set (`memswap_limit` is the two together).

So that tabs left open do not reach the cap, the room's Firefox unloads
tabs nobody looks at (`worker/firefox/mozilla.cfg`, which may run code in
Firefox as `worker/firefox/autoconfig.js` turns off AutoConfig's sandbox;
only root can change either). Firefox's own unloading goes by the whole
machine's memory, which in a container says nothing of the cap. An unloaded
tab stays in the tab bar and loads again when clicked; as a video takes
long to, tabs go no sooner than needed. The room's helper (`GET /memory`)
reports what the kernel cannot drop (without file cache) and the swap in
use; Firefox compares the sum with the cap and the swap allowed:

- Above 85 % (`cozycast.tabs.unload_above_percent`; 0 = never unload): one
  tab every 30 seconds, not one looked at in the last 10 minutes
  (`cozycast.tabs.keep_minutes`).
- Above 92 % (`cozycast.tabs.unload_urgent_percent`), or when all of the
  room's programs stood still for lack of memory for 10 % of the last 10
  seconds (`memory.pressure`): one every 10 seconds, whenever looked at.

The least recently looked at goes first, one whose page has played sound (a
paused video) after the others. The tab in front, one playing sound and one
that asks before it is left are kept.

### Swap for the room

Swap holds what nobody uses, like idle tabs, so that fewer are unloaded: a
parked YouTube tab was back in 0.1 s, a reloaded page in 4 to 5 s (4 GB
server, 5 tabs). On plain disk swap, memory in use that does not fit slows
the disk, and the server with it: with 2 GB of it, 33 % of the time was
lost. So `ROOM_SWAP` (in `.env`) comes with zswap, which compresses into
memory (about 3 to 1, counted towards the room's cap on Linux 5.19 and
newer) and only needs the disk for what does not compress.
`./cozycast.sh start` turns it on, as a setting of the machine
(`/etc/tmpfiles.d/cozycast-zswap.conf`, so that it stays on after a
reboot; asks for root through sudo), and gives a room no swap on a machine
without zswap or without a swap file. Removing `ROOM_SWAP` takes the swap
from the rooms; zswap stays until that file is deleted and the machine
restarted. Keep it small: a page that takes ever more memory has to reach
the end of it before the kernel ends it.

## Window title

The browser tab is named after the window in front on the room's desktop,
as in CozyCast. The room image runs a small helper next to neko
(`worker/window-title.py`, port 8081) that answers `GET /title` with
`xdotool getactivewindow getwindowname`. While someone is in the room, the
server asks every two seconds and sends changes to the room
(`welcome.windowTitle`, then `window_title`). The port is not published:
only the server, on the room's network, and the desktop itself reach it.

The helper runs as `nobody`, not as the desktop's user, so whoever holds
the remote cannot stop or replace it. They do choose the title, by naming a
window or opening a page; the server cuts it to one line of 200 characters
and browsers show it as text. A neko without the helper has no title, and
the tab shows the room's name.

## Stream preview

The chat view (below) shows a small still of the desktop instead of the
stream. A tab sends `preview`; the server asks neko for a screenshot
(`GET /api/room/screen/shot.jpg`, admin only, quality 80), shrinks it to fit
320×180 and answers that tab with a JPEG data URL of about 5 kB
(`hub/preview.go`). One shot is shared by every tab of the room for 1.5
seconds, and requests that arrive meanwhile wait for the same capture, so
the desktop is asked at most about once a second however many people look.
Tabs ask only while they show the preview (every 2, 5 or 10 seconds, and not
while hidden): nothing runs for a room nobody previews. An offline desktop
or a failed shot answers an empty image.

## Deleting and playing files

The Files window lists, uploads and downloads through neko's file transfer,
which browsers reach with their own neko token. Deleting and playing are
asked of the server over the room WebSocket (`file_delete`, `file_play`,
answered with `file_result`), so that the server decides who may:

- **Delete** needs the upload right. The server uses neko's own
  `DELETE /api/filetransfer` as neko's admin; browsers cannot reach it.
- **Play** needs the upload and the remote right, and with remote ownership
  nobody else may hold the remote: it changes what everyone watches. The
  room image runs a second helper (`worker/play.py`, port 8082) that
  answers `POST /play?name=<file>` by opening the file in VLC, fullscreen,
  and closing the VLC it started before. Opening pages in Firefox (Watchlog)
  and its time zone (VPN) go through this helper too.

A third helper pauses the desktop's programs while nobody is in the room
(`worker/hibernate.py`, port 8083; `server/internal/hub/hibernate.go`).
When the last person leaves, the room waits `COZYCAST_HIBERNATE_AFTER`
(a minute) and, if still empty, sends `POST /freeze`: the helper stops
(SIGSTOP) every process of the desktop's user except neko, the X server and
PulseAudio. A join sends `POST /thaw` (SIGCONT) unless the server knows the
programs to be running; it does not know after its own start, so the first
join after one always does. A freeze that failed is tried again after another
wait. A desktop that connects (again) is treated the
same: continued for the people in the room, or the wait starts. Requests
are serialized per room, and a join during a freeze is continued after it.
neko is never paused, so nothing in the join itself waits for this. The
helper runs as the desktop's user (that is enough to signal its programs)
and takes the same token as the play helper.

The play helper runs as the desktop's user, because VLC opens on their
desktop; whoever holds the remote can start VLC by hand anyway. Its port is
not published either, but pages open in the room's browser reach it, so
every request must carry the room's neko admin token, which the server and
the desktop's user know. It only plays plain files directly in Downloads. A
room image from before the helper answers nothing, and the person is told.

## Watchlog

Off by default (global setting `watchlog`). It keeps which episodes of
which show each account has watched. Shows come from AniList
(`internal/anilist`, `https://graphql.anilist.co`, no account needed), which
the server must be able to reach; the web UI never talks to AniList itself,
but shows its cover images.

Everyone has a list of their own (`watch_list`): nobody else's doing puts a
show on it or takes one off. A show is on it as `planned` (want to watch),
`following`, `casual` (along when they are there), `dropped`, or
`new`: an episode of it was marked for them in a room, and they have not said
whether they keep it; a second episode keeps it. Watching a planned show
follows it. `hold` can no longer be chosen; a show stored so counts as left
alone, and watching it follows it again. Removing a show from one's list removes what one
watched of it too; only admins remove a show for everyone.

The list (`WatchList`, sorted by `list.ts`) has what can be watched now, what
waits, what one wants to watch and what is new from a room; casual shows
with nobody here who watches them, ones left alone, finished and dropped ones
are put away under it. Left alone is a show not watched for two months that
could be watched on; one that waits to air is not. The episode
to go on with is the one after the last one watched; episodes left out before
it are not gone back to.

A show waits only for who one watches it with (`watch_with`), which is one's
own choice and changes nothing for them, and only while they are not in the
room, have not seen the next episode, and watch the show themselves: not if
they dropped, finished or left it alone, or watch casually. Who was
picked by hand is waited for before they start it too, whether they have it
on their list or not. Outside a
room nobody is there. Who is there and behind sets the next episode. It is
found out by itself when a room marks an episode: starting the show together
makes company (`auto`), and so do two in a row later on; one is joining in (`joined`, shown, not waited for, and
forgotten with the next episode without them); three in a row without
someone, who has not seen them either, end it. An episode seen again does
not count. Picked or taken out by hand (`yes`, `no`), it stays. Locked
(`watch_list.with_locked`), it changes by hand only, for whoever locked it:
with nobody picked they watch it on their own. Migration
0005 filled both tables from who was waited for before.

"Just watched" is what one watched, by day, with who was along, to take
back. One search finds shows on the list, wherever they are on it, and shows
to add: the server's, then AniList's. Admins also have "All shows", a table
of everyone's progress. A click on a show opens it (`ShowDialog`): everyone's
progress, how it is on their list (one's own to change, admins anyone's),
where it is watched, and its episodes. Its cover there is AniList's larger
one, its address made from the small one's (`Cover`); not every show has the
largest, so the next smaller is tried. Shows go by their English title where
they have one, or by the original one (Settings, Watchlog; per browser).

In a room the same view opens as a window over the stream
(`WatchlogWindow`, from the toolbar or the sheet of the "Watching" bar at the
top of the chat): it knows who is there, and the show that plays comes first. Rooms also notice episodes (`hub/watch.go`):

- The play helper starts VLC with its web interface on `127.0.0.1:8084`,
  with a password made up for each VLC, and answers `GET /status` (same
  token as `/play`) with VLC's state, time, length and file name. Only the
  VLC the helper started is followed, not one opened by hand.
- While that VLC plays nothing, `/status` says what Firefox plays, as
  Firefox tells the desktop's media keys (MPRIS on the session bus, read
  with `dbus-send`): state, time, length, and the page's title and address
  (`source: "firefox"`). The show and the episode come from those
  (`episode.ParsePage`): a title like `Watch Show Episode 5 English Sub -
  Site`, or an address like `/watch/<id>/show-name?ep=5` or
  `/show-name-episode-5`. Only a spelled-out episode counts. A page counts
  only on an anime site (`watch_sites`, or a subdomain of one; the most
  specific entry decides). On a site nobody said anything about (a history
  channel's "Lenin Episode 3") no show is looked for and nothing is
  suggested; instead of the bar, accounts see one quiet line, "Is
  history.example an anime site? Yes No" (`watch_site`). Yes looks for the
  page's show; no leaves that site's pages alone from then on, for
  everyone. Linking a page to a show, or setting a show's address, makes
  its site an anime site too. Admins see the answers (Admin, Server
  settings), add sites, and remove one to have rooms ask again. The list
  started with the sites of the addresses known then. The show is the one the
  name was linked to before (`anime_aliases`), or AniList's match for it: a
  search for the name and, if that finds nothing (an address has `jojos`
  for "JoJo's"), for a few of its words, taking only a show whose title
  is the same letters. A page whose show nobody knows is shown as not
  recognised and suggests nothing, as other videos have episodes too; an
  account in the room can say which show it is (`watch_link`, "Link show"
  on the bar, or "Wrong show?" for one got wrong), and the name is that
  show's from then on, in every room and without AniList.
  A site that names the episode in neither (only an id of its own) is not
  followed. The texts may change while the video plays; the episode is the
  same while they name the same one.
- While the setting is on and someone is in the room, the server asks every
  5 seconds. A file name with an episode number (`internal/episode`:
  `[Group] Show - 05 (1080p).mkv`, `Show.S01E05…`, `Show Episode 5`) is an
  episode; its show is the one the name was matched to before, or AniList's
  best match for it.
- The episode is split into 10-second parts. At each answer while VLC plays,
  every account with a tab where the stream runs is noted as having seen
  the current part. The tab says so itself (`watching`, told to nobody
  else): the stream is connected, not paused, has its picture and its sound
  (not muted, the volume not at zero). Being in the
  room with the stream paused or muted is not watching. A
  tab hidden for five minutes does not count either. Anonymous people are
  not followed.
- The episode ends when VLC stops, plays another file, or the helper does not
  answer three times; in Firefox when the tab closes or plays another
  episode, or is paused in the last tenth of the video (a page keeps a
  video that is over, paused). Something else that is paused ends it too:
  with the tab closed, Firefox says what another tab has. Everyone who saw at least 20% of it is asked
  whether they watched it, and sees only their own share: from 70% the
  answer is yes unless they say no (skipping the opening and the ending
  must not cost the tick), below it no unless they say yes. Admins are
  asked like everyone else and see nobody else's. Those asked may change
  the episode or pick another show. An answer (`watch_answer`) closes it
  for them alone, and saves it once all have answered; yes needs a show
  with that episode. Left
  alone it is saved a minute after the last correction,
  and adds that one episode for those ticked: nothing else they have
  watched changes. Without a recognised show it
  waits for one to be picked, and with an episode past the show's last one
  (a season matched by mistake) for it to be corrected. Saving also remembers the file name's title
  for that show, so the next episode is matched without asking AniList.
- While it plays, everyone followed is told how much they saw (`watch_mine`,
  nobody else's), and may say ahead whether it is marked (`watch_mark`): yes
  is their answer, whatever they see of it, and no leaves them out; they are
  not asked, and need not be there when it ends. If the same episode starts
  again within ten minutes (the player was away for a moment) a no still
  holds. The bar's sheet has this, and the show on one's list.
- Someone asked about episode 9 who has not marked 1 to 8 (seen elsewhere,
  before the watchlog) is told so (`earlier`), and may tick "Also mark
  eps 1–8" (`watch_earlier`), and untick it. Ticking marks nothing: they
  are marked when the episode is saved with their yes, given or by the
  wait.
- A page's address is remembered for its show (`anime.watch_url`), with
  `{ep}` where the episode's number goes (`episode.Template`: `?ep=5`, or
  `…/show-episode-5`): when a suggestion for it is saved, or someone links
  the page to the show, or at once for a page whose name was linked before.
  Anyone on the watchlog can also set it in the show's window, or paste an
  episode's address into the watchlog's search (`GET /api/watchlog/link`:
  the show it names, and AniList's shows for it) and add the show with it;
  an address that does not say the episode is kept as episode 1's page.
  Putting a show AniList guessed on one's list from the bar's sheet
  ("This show": Want to watch, Watching, Casually) links the page to it
  as well, so a show can be prepared by opening its first episode. The list
  then has "Open ep N": in a room, for who may use the remote, the play
  helper opens it in the desktop's Firefox (`POST /open?url=&same=`;
  `watch_open`, the address made by the server, `same` the show's address
  and page); on the Watchlog page in a tab of one's own browser. Firefox's
  startup script (`worker/firefox/mozilla.cfg`) asks the helper for pages
  (`GET /opening`, with the room's token) and shows one in the tab that has
  it, or in a tab with another episode of the show instead of that, or in a
  new tab. A Firefox that does not ask gets it the old way: Firefox runs
  without `--no-remote`, and a second `firefox -P default --new-tab` hands
  the page to it. The helper starts none while that Firefox is down, as it
  would keep the profile.
- AniList's next episode to air and its time are kept with each show
  (`next_episode`, `next_airing_at`). The server asks AniList again about
  the shows that still air (length unknown, or an episode announced) every
  six hours, a quarter of an hour after one of their episodes airs, when the
  watchlog is turned on, and ten minutes after AniList did not answer. A
  show whose next episode is not out yet is under "Waiting", with when it
  airs, soonest first.
- A new suggestion saves the previous one first. Turning the setting off
  drops the open suggestion unsaved.
- An account can leave the watchlog (Settings, Watchlog, "Take part in the
  watchlog"; `users.watchlog_off`). Then it is as if it were not there:
  rooms do not note what it sees, do not tell it what plays or ask it
  anything, and it has no watchlog button or page; the watchlog leaves it
  out of its people and progress for everyone, also in a room's window.
  Leaving drops its part of an open suggestion. What it watched is kept,
  and is back when it takes part again.

## Changes from CozyCast

- Sessions expire and can be revoked; logout works.
- Anonymous identities survive reconnects; anonymous bans are enforced on the
  server (cookie + IP); chat rate limits apply to everyone.
- Temporary invites are bound to their room and consumed only on success.
  Re-redeeming a permanent invite on the same account neither uses it up nor
  grants anything again.
- Permission, role, ban and account changes reach connected users at once.
- Global settings (front page message, registration mode) are persisted.
- Shared imported avatar files are deleted only after their last user
  reference is removed. Avatars are decoded, center-cropped, resized and re-encoded; chat images are fully decoded to validate them and served with a locked-down content type.
- New: desktop upload permission, change own password.
- Stream settings (desktop size, frame rate, quality preset) are changed live
  through neko's API, without restarting anything. Restarting a room from the
  UI uses opt-in Docker socket access, with the security trade-off above.
