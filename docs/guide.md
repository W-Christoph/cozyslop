# Running CozyCast

[Back to CozyCast](../README.md) · [Install](#install) · [Configuration](#configuration) · [Stream settings](#stream-settings) · [Measurements](#measurements) · [Development](#development)

For more than one machine, see [pairing a room](#a-room-on-someone-elses-computer),
[moving a desktop](#moving-a-rooms-desktop) and [moving the server](#moving-the-server).
To regain admin access, see [password recovery](#reset-the-admin-password).

## Install

On a Linux server with Git, Bash, OpenSSL and Docker with the Compose plugin, run

```bash
git clone https://github.com/W-Christoph/cozyslop.git cozycast
cd cozycast
./cozycast.sh setup
./cozycast.sh start
```

`setup` asks for the server's public IP address, a domain name, whether
rooms run on other computers, whether the server has a room of its own, and
what that room starts with (desktop size, bitrate, stream size, encoder
speed).
It makes the secrets and prints the admin password and the ports to open.
It only writes a new `.env`: a copy of `.env.example` with the answers
filled in, so every other setting is there too, commented out with its
default. Later changes are edits to that file followed by
`./cozycast.sh start`.

Without a domain of your own, a name from [sslip.io](https://sslip.io) works
for HTTPS: for the address 203.0.113.10, answer the domain question with
`203-0-113-10.sslip.io` (or set `DOMAIN` to it in `.env`). The certificate
is fetched on the first HTTPS request.

Open ports
`80/tcp` (web), `443/tcp` (with `DOMAIN` set, for HTTPS) and `52000/udp` +
`52000/tcp` (media; one port per room). With rooms on other computers, also
`51820/udp` (the tunnel) and `52099/udp` + `52099/tcp` (their media).
Copying out of the room into your clipboard needs HTTPS: browsers only
allow it on secure pages.

Sign in as `admin` at `https://<domain>/login` (or `http://<server>/login`
without a domain). Open `/room/default` for the server's own room.
Under **Room settings → Access**, choose who can join and who may control
the desktop, post images and upload files. New rooms are public by default.

### Images and updates

[GitHub Actions](../.github/workflows/images.yml) builds amd64 and arm64
images for each commit on `main`. The start script pulls the images for
your checkout. If an image is unavailable or you have local changes to
its sources, the script builds that image locally.

Firefox does not update itself in a room. GitHub Actions builds the room
image anew every Monday with the current Firefox; `./cozycast.sh update`
fetches it and restarts the room, also when there is no new commit.

With a Git checkout, run `./cozycast.sh update` to pull the latest changes
and start the services. A source ZIP has no Git history, so it builds
locally and you need to download updates yourself.

### Swap

A local build on a server with 1 GB of memory needs swap. To create a
2 GB swap file on a fresh machine, run as root

```bash
fallocate -l 2G /swapfile && chmod 600 /swapfile && mkswap /swapfile && swapon /swapfile
echo "/swapfile none swap sw 0 0" >> /etc/fstab
```

### Manual setup

To skip the setup script, run `cp .env.example .env`, set `PUBLIC_IP`, `NEKO_API_TOKEN` and
`ADMIN_PASSWORD`, then `docker compose up -d --build`. `./cozycast.sh` without
arguments lists its other commands (stop, update, status, logs).

### Room layouts

For a second room, follow the `room-second` example in [compose.yaml](../compose.yaml).
Add it to `COZYCAST_ROOMS` and the server's networks and declare its network
and home volume at the bottom. Open its media port for both UDP and TCP.

No room on the server itself, for a small server whose rooms all run
[on other computers](#a-room-on-someone-elses-computer): put
`COMPOSE_FILE=compose.yaml:compose.no-room.yaml` in `.env`. The room image
is then neither built nor run; a room is what needs CPU and memory (see the
notes in that file when a room is already running).

In between: with `compose.room-on-demand.yaml` the server's room stays
stopped until an admin starts it under Admin > Rooms, where it can be
stopped again. `./cozycast.sh start` and `update` leave that room alone while
it runs: for a new image or settings, stop it first. The server then reaches Docker through a proxy that only
lets it list containers and start, stop or restart one; the steps are in
that file, and `./cozycast.sh setup` offers all three.

## Using a room

**Invites and accounts.** Choose who can register under **Admin → Server settings**.
Room access is separate. A room can be public, open to accounts, limited to
verified users or invite-only. Use **Room settings → Invites** to create a
link with a use limit. An invite gives its permissions to an account once:
opening it again does not bring back what an admin took away. Another invite,
or a new account, does; a ban keeps the account out. Admins can also grant individual permissions, kick
people or ban them.

**The remote.** Whoever holds it controls the desktop with their mouse and
keyboard. Copy and paste work in both directions over HTTPS. The browser
tab shows the title of the active window on the shared desktop.

**Files.** Drag files onto the stream or open **Files** to upload them.
Anyone with upload permission can also download and delete files in the
desktop's Downloads folder. Playing a file in VLC requires remote permission
as well. The room keeps its files and Firefox profile, including logins and
tabs, in a Docker volume across restarts and image updates.

**Chat.** Members can set avatars and name colours, edit messages and share
images and clips. The room keeps up to 1,000 messages for an hour. Chat and
the people list still work when the desktop goes offline.

**Anime.** Turn on **Track anime** under **Admin → Server settings** to
enable the [watchlog](architecture.md#watchlog). It uses AniList to look up
shows. Members can opt out under **Settings → Watchlog**.

## Reset the admin password

`COZYCAST_INIT_ADMIN_PASSWORD` creates `admin` only when the account is
missing during normal startup. To recover a lost password, set it to the new
password and run `cozycast reset-admin` with the usual server environment.
With Compose, set `ADMIN_PASSWORD` in `.env`, then run:

```bash
docker compose run --rm server reset-admin
```

The command resets or creates `admin`, restores admin rights, enables the
account and deletes all its sessions. It prints one line and exits without
starting HTTP listeners or rooms. It is safe to run while the server is
running. An empty or invalid password is rejected without changes; passwords
must have at least 8 characters and at most 72 bytes. Later normal starts
leave an existing account's password unchanged.

## Configuration

See [.env.example](../.env.example) for the corresponding Docker Compose settings, including room memory and swap limits.

| Server variable | Default | Purpose |
|---|---|---|
| `COZYCAST_NEKO_SECRET` | required | configured rooms derive their neko admin token from it and their name; configured room containers use the same secret and `COZYCAST_ROOM`; registered room containers receive only their own token |
| `COZYCAST_NEKO_API_TOKEN` | | instead of the secret: one token used as-is for every room, for a neko you run yourself with `NEKO_SESSION_API_TOKEN` |
| `COZYCAST_ROOMS` | `default=http://room-default:8080` | `name=url,name2=url2`; configured rooms alongside database registrations; `none` for no configured room (empty uses the default) |
| `COZYCAST_NEKO_TOKEN` | | worker only: ready neko admin token for a registered room; takes precedence over `COZYCAST_NEKO_SECRET`; both variables are removed before starting desktop processes |
| `COZYCAST_DEFAULT_SCREEN` | | container default screen for the rooms on the server (`1280x720@30`); Compose sets it from `SCREEN`; empty leaves the desktop size alone when clearing the room setting, as it is for rooms on other computers |
| `COZYCAST_HIBERNATE_AFTER` | `60` | seconds a room stays empty before the programs on its desktop are paused ([hibernation](#hibernation)); `0` = never; Compose sets it from `HIBERNATE_AFTER` |
| `COZYCAST_DATA_DIR` | `data` | database, uploaded chat media and the tunnel's key (`wireguard.key`) |
| `COZYCAST_INIT_ADMIN_PASSWORD` | | creates the `admin` account on first start; sets its password with `reset-admin` |
| `COZYCAST_LISTEN` | `:8080` | HTTP; with a domain set it only redirects and answers Let's Encrypt |
| `COZYCAST_TLS_LISTEN` | `:8443` | HTTPS, used when a domain is set |
| `COZYCAST_DOMAIN` | | host names for automatic HTTPS, comma separated |
| `COZYCAST_ACME_EMAIL` | | optional contact address for Let's Encrypt |
| `COZYCAST_TRUST_PROXY` | `false` | take client IP from the last entry of the last `X-Forwarded-For` header, and scheme from `X-Forwarded-Proto` |
| `COZYCAST_IMPORT` | | archive exported from the old CozyCast, imported into an empty database ([what happens with one](migration.md)) |
| `COZYCAST_MAX_UPLOAD_MB` | `10` | maximum chat image/video size |
| `COZYCAST_DIAGNOSTICS` | `true` | collect diagnostics for admins |
| `COZYCAST_DOCKER` | `false` | opt in to controlling the server's rooms through Docker: starting and stopping them under Admin > Rooms, and restarting them |
| `COZYCAST_ROOM_RESTART` | `false` | opt in to restarting rooms from the UI without access to Docker |
| `COZYCAST_DOCKER_SOCKET` | `/var/run/docker.sock` | Unix socket path or `tcp://host:port` for a Docker socket proxy (plain HTTP) |
| `COZYCAST_DOCKER_PROJECT` | | compose project name, if it cannot be detected |
| `COZYCAST_SOURCE_URL` | this repository | source code link shown to users (AGPL) |
| `COZYCAST_WEB_DIR` | | serve the UI from this directory instead of the embedded build |
| `COZYCAST_ROOM_PROXY` | | listen address of the proxy that is the way to the internet for the server's own rooms (Compose: `:3128`); off when empty. It asks for no password: never publish its port |
| `COZYCAST_ROOM_MEDIA` | | media ports the server forwards to its own rooms, `room-default:52000,room-second:52001`; not for rooms that publish theirs |
| `COZYCAST_TUNNEL_PORT` | | UDP port of the WireGuard tunnel to rooms on other computers ([home hosting](home-hosting.md)); off when empty |
| `COZYCAST_TUNNEL_NET` | `10.77.0.0/24` | tunnel addresses; the server takes the first, each paired room gets one |
| `COZYCAST_PUBLIC_IP` | | the server's address, announced to viewers of paired rooms; Compose sets it from `PUBLIC_IP` |
| `COZYCAST_RELAY_PORT` | `52099` | the media relay's port for the viewers of all paired rooms, UDP and TCP; `0` turns the relay off |
| `COZYCAST_MEDIA_PORTS` | `52100-52109` | one media port per paired room, UDP and TCP; used inside the server only, unless the relay is off |

With `COZYCAST_TRUST_PROXY=true`, use exactly one proxy in front. It must
append the client IP to `X-Forwarded-For`, and the server must not be reachable
around it. Invalid forwarded IPs fall back to the peer address.

Room restarts from the UI are [opt-in](architecture.md#room-websocket): set `ROOM_RESTART=true` in `.env`.

## Adding a room without a restart

An admin can register an existing neko through
`POST /api/admin/rooms` with `{"name":"extra","nekoUrl":"http://room-extra:8080"}`.
Names use letters, digits, underscores and hyphens. The URL must be absolute
HTTP/HTTPS without credentials, query or fragment. The response includes
`nekoToken` once; save it for the room's container. The desktop may come up
later: the server retries its connection.

Start the room container yourself with `COZYCAST_ROOM=extra` and
`COZYCAST_NEKO_TOKEN=<returned token>`, plus its usual neko/media configuration.
Either it is set up like the rooms in `compose.yaml` (an internal network, its
port in `COZYCAST_ROOM_MEDIA` and published by the server, the proxy
variables), or it has a network of its own and publishes its port itself; then
its desktop reaches whatever that network does.
Do **not** give a registered room container `COZYCAST_NEKO_SECRET`.
Registration does not create or manage containers. The admin API can change
`nekoUrl`, rotate the token, or delete the registration (see [API](api.md)).
After rotation, set the container's token to the new value and restart that
container yourself. URL/token changes disconnect viewers with a message to
reopen the room; removal shows “Room not found”.

Removing a registration preserves chat history (subject to normal retention),
settings and permissions. Registering the same name restores them.
`COZYCAST_ROOMS` names are managed in configuration; they cannot be registered
or changed through this API. If configuration later takes a registered name,
it wins at startup with a warning; the registration stays in the database.
The existing configured-room requirement remains: an empty environment value
uses the default room, and a list containing no entries is rejected.

## What a room can reach

Whoever holds the remote has a browser and a terminal in the room. Its network
leads to the server only, which passes on two things: viewers' video, and
connections to public internet addresses. The machine itself, its private
network, a cloud provider's metadata address and other rooms are out of reach.

- Programs reach the internet through the server's proxy (the `http_proxy`
  variables). Firefox and most others follow them; what ignores them, and
  anything but TCP (calls in the room's browser), does not work.
- While the server restarts, the room has no internet and viewers no picture.
- Docker before version 28 cannot close the network to the machine itself:
  `./cozycast.sh start` says so. With plain `docker compose`, set
  `ROOM_GATEWAY=nat` in `.env` there, or the network is refused.
- A room added in a `compose.override.yaml` before December 2026 keeps working
  as it was, open to its network. The second room in `compose.yaml` shows what
  to change.

## VPN

A room can browse through a VPN instead of the server's own address, and be
switched between countries. It works with any service that offers WireGuard
configs, such as Mullvad or Proton, and needs nothing installed: no root, no
container, no change to `.env`.

1. Download a config from the VPN service, for the platform Linux. Mullvad:
   **WireGuard configuration** on the account page; one file of any server is
   enough for all of its countries. Proton: **Downloads → WireGuard
   configuration**, one file per server.
2. Drop the files, or a ZIP of them, on **Admin → VPN**. **Test** shows whether
   one works, its country, ping and speed.
3. In the room, whoever may use the remote clicks the shield in the toolbar,
   picks the VPN service and then a country. The arrow next to a country opens
   its cities and servers, to pick one of them, or **Best** for the best one in
   a city. **Turn off** goes back to no VPN. It applies to everyone in the room
   and is kept until someone changes it.

- Switching ends what is loading or playing in the room. Reload the page if a
  video stops. Websites may ask you to log in again from another country.
- Websites see the time zone of the VPN's country, as YouTube does not play if
  the two do not match; without a VPN, that of the server's country. Nothing
  needs to be set, and the desktop's clock stays as it is. A config whose
  country is not known yet gets it with the first **Test**.
- If the VPN's server stops answering, the room moves on to another in the same
  country or city, if there is one. Otherwise, or if that server was picked
  itself, the room has no internet until it is back or someone switches. It
  never falls back to the server's address by itself.
- If a video stutters, **Check connection** shows whether the VPN is why: it
  sends 200 small packets and counts the lost ones, in 4 seconds. Up to 1 is
  good, 5 or more are weak: try another server or city. Admins can also test the
  speed there, which loads up to 40 MB. Neither says anything about a viewer's
  own internet.
- Servers are only tested when you ask for it. **Test** in the room measures how
  far they are, and a country then uses its nearest one. **Test** in the admin
  area also measures the speed, as the best second of a download. Services do
  not say how busy their servers are.
- Viewers' video does not go through the VPN, nor does anything else of the
  server's.
- A config is one connection at the VPN service, whichever rooms share it. Do
  not use the same one on your own computer as well: the two would cut each
  other off.
- The configs are kept in `data/cozycast.db` with their private keys, and so
  are in an export. The website never shows them again.
- Rooms that go online by themselves (added by their address, or open to their
  network) have no shield: a VPN chosen here would not be used.

## A room on someone else's computer

Someone can lend a computer to run a room while the server stays the only
thing the internet sees ([home hosting](home-hosting.md)). The server
needs `COZYCAST_TUNNEL_PORT` and `PUBLIC_IP`, with the tunnel's UDP port and
the media relay's port (`COZYCAST_RELAY_PORT`, UDP and TCP) open:
`compose.tunnel.yaml` does that (`./cozycast.sh setup` asks). On the other
computer, in a checkout of this repository:

```bash
./cozycast.sh connect cozy.example.com
```

That is `COZYCAST_HUB=cozy.example.com docker compose -f compose.node.yaml up -d --build`
followed by the agent's log; afterwards `./cozycast.sh stop`, `start` and
`status` work there too. The log shows a code. An admin compares it under
Admin > Rooms > Requests and accepts; nothing else is copied. A server
without HTTPS needs its address with `http://` in front, and `connect` then
also asks for the code the admin sees, as someone on the way could pose as
the server ([why](home-hosting.md#the-code)). The computer reconnects by itself after
restarts on either side. The room cannot reach that computer or its home
network: it browses through the server, so websites see the server's address.

The first `connect` asks what the room starts with there (desktop size,
bitrate, stream size, encoder speed) and writes `.env.node`, a copy of
`.env.node.example`: a weak computer picks a smaller desktop or stream and
a faster encoder. That holds until an admin picks something else in the
room's settings; the stream choices offered there are that computer's too
(`STREAM_BITRATES`, `STREAM_SCALES`, `X264_PRESETS`). The server's `SCREEN`
does not apply to such a room.

`./cozycast.sh connect <another server>` moves the computer to another
server: it asks before deleting the pairing, and then, as a question of its
own, whether the room's files go too. `./cozycast.sh forget` asks the same
two questions and connects to nothing.

## Moving a room's desktop

A room's home folder (its files and the Firefox profile with logins and
open tabs) moves between any two checkouts: from the server's own room to a
computer at home, back, or from one home computer to the next.

```bash
./cozycast.sh export-room                        # where the room runs now
scp cozycast-room.tar.gz other-computer:cozycast/
./cozycast.sh import-room cozycast-room.tar.gz   # where it runs next
```

`export-room` stops the room while it copies (it asks first) and starts it
again. `import-room` makes the room's home folder from the file; if the
room has one already it asks before replacing it. On a computer that is to
run a room for a server elsewhere it works before `connect`, so the room
starts with the desktop it is given. Caches are left out. The file holds
the room browser's logins: delete it on both sides afterwards. Accounts,
chat and room settings live on the server and do not move with it.

## Moving the server

Everything the server knows (accounts, logins, chat, room settings,
permissions, invites, pairings, uploaded pictures, and its keys) moves to
another server of this project in one file:

```bash
./cozycast.sh export-server                          # on the old server
scp cozycast-server.tar.gz new-server:cozycast/
./cozycast.sh setup                                  # on the new one, if it has no .env yet
./cozycast.sh import-server cozycast-server.tar.gz
./cozycast.sh start
```

`export-server` does not stop the server: the database goes into the file as
it was at one moment. Stop the old server afterwards, so that nothing is
said there that the new one never hears of. `import-server` replaces what
the new server has (it asks first, and stops the server while it does); a
file that is cut off, damaged or from a newer version is refused and
changes nothing. Both servers need a version that has these commands
(`./cozycast.sh update`). The file holds the accounts' password hashes and
the server's keys: delete it on both sides afterwards.

What does not move with it:

- `.env`. The new server keeps its own address and secrets. Everyone logs
  in with the accounts of the old server; `ADMIN_PASSWORD` no longer
  applies, since `admin` exists.
- The desktop of the server's own room: that is `export-room` and
  `import-room` above, a file of its own.
- Rooms on other computers stay where they are, and their pairings are in
  the file. Answer "y" to home hosting in the new server's `setup`. They
  find it by themselves if it answers at the old one's domain name; at a
  new address each one is paired again (`./cozycast.sh connect <server>`
  there, then accept it under Admin > Rooms).

Browsers stay logged in if the new server runs at the same address.

The script runs the server program's own commands, which also work without
Compose, with the usual server environment: `cozycast export` writes the
file to its standard output, and `cozycast import` reads one from its
standard input (with the server stopped).

## Stream settings

`SCREEN` in `.env` sets the default of the rooms on the server; clearing a
room's screen setting restores it. `STREAM_BITRATE`, `STREAM_SCALE` and
`X264_PRESET` are the stream of a room that never picked one. A room on
another computer takes all four from that computer's `.env.node`; clearing
its screen setting leaves the desktop as it is until the room restarts.

Admins change these in the room settings; viewers switch over within
seconds without reconnecting:

| Setting | Effect |
|---|---|
| Resolution, frame rate | Size of the room's desktop. |
| Bitrate | The most bandwidth a viewer needs, and with it the picture quality. A still page takes far less. |
| Stream size | Encode at 75/67/50% of the desktop size: less CPU and bandwidth, softer picture. |
| Encoder | x264 speed preset. Faster presets save CPU but look blockier at the same bitrate, and smear pages that are scrolled fast (below 6 Mbit/s). |

Everyone in a room watches the same stream, so a room is encoded once no
matter how many people watch. The choices offered come from the room
container's environment (`STREAM_BITRATES`, `STREAM_SCALES`, `X264_PRESETS`
in `.env`); changing those lists needs `docker compose up -d` to recreate the
room, but no rebuild. The room desktop's files survive that.

### On a bad network

The room looks after itself: when a viewer's network keeps losing data, their
stream reconnects over TCP, and when it stutters, it is held back by up to 2
seconds. A short note in the corner of the stream says so. If TCP does not get
through or does not help, the stream returns to the usual connection. This
only affects the viewer it happens to. Both can be undone or turned off under
**Settings → Stream**, which also shows what is in use right now. TCP needs
the room's media port open for TCP as well as UDP.

### Local stream buffering

Settings → Stream → Stream buffer offers Auto (the default), 0.5, 1, 2, or 4
seconds. On Auto the room may add a buffer by itself, as above; a fixed choice
is left alone. The preference is saved per browser and applies to both audio
and video, including sound-only playback and reconnects. Changes apply
gradually without restarting the stream.

Extra buffering can smooth short network interruptions, but puts your playback
behind live: desktop controls feel delayed and chat reactions may arrive ahead
of the picture. This uses WebRTC's `jitterBufferTarget`, a browser-managed
target, not a guaranteed reserve or protection against long outages. Browsers
without support use automatic buffering and show the setting disabled.

## Hibernation

A room nobody is in still runs whatever was left on its desktop; a playing
video alone can take a whole core. So once a room has been empty for a
minute (`HIBERNATE_AFTER` in `.env`, in seconds; `0` turns it off), the
server has the programs on its desktop paused: Firefox, VLC, the desktop
itself. They are stopped where they are, not closed: every window, tab and
video position is kept in memory. neko, the X server and sound keep running,
so the room stays reachable.

"Empty" means that no browser has the room's page open; a forgotten tab
keeps it awake. The first person to open the room wakes it: the server has
the programs continued while it lets them in, which takes a moment, and
they get their picture as in any room. Admin > Rooms shows a hibernating
room as such.

What a pause cannot keep is the outside world: a video may have to buffer
again, a download waits and can fail if the site gave up on it, a site may
have logged the room's browser out. Memory is not freed. A room on another
computer hibernates the same way, once its image and agent are from this
version (`./cozycast.sh update` there); an older one just keeps running.

Measured in the sandbox, with a program on the desktop using a full core:
100% of a core before, 0.04% hibernating, and running again within the
second someone joined.

## Measurements

These are results from small test deployments. Long-term community use
and large groups of viewers remain untested.

A room, tested end to end with headless Chromium against the compose stack
(AMD Ryzen 7 5800X, no GPU):

- 1280×720 at a steady 30 fps, no dropped frames, audio negotiated.
- YouTube (Big Buck Bunny) playing in the room's Firefox, normal player size:
  **~70% of one core for the whole room**, roughly 40% Firefox decoding and
  30% neko encoding (x264 `veryfast`, 2.5 Mbit/s).
- Encoder presets, same video at 2.5 Mbit/s, neko's share of one core:
  ultrafast ~21%, superfast ~25%, veryfast ~30%.
- First picture ~1 s after connecting.

The server without a room of its own, on the smallest cloud server tried
(1 vCPU, 1 GB, with 2 GB of swap):

- Built in 1 min 50 s the first time and about 10 s after a change to the
  Go code. The image is 37 MB; the web bundle is 296 KB of JavaScript
  (102 KB gzipped).
- 5 MB of memory with no room, 20 MB with one paired room.
- On a 2 vCPU server: about 100 MB and 6% of a core while a paired room was
  being watched.

A room on a 2 vCPU ARM cloud server took 57% of one core while its idle
desktop was watched, and stuttered with a video playing in it; the details
are in [home hosting](home-hosting.md#hardware-node).

Still to measure: fullscreen playback, many viewers over the internet, and
a room on a real home computer over a long evening.

## Built on neko

Each room is a [neko](https://github.com/m1k1o/neko) container: it captures
the desktop, encodes it once and takes mouse and keyboard input (keysyms,
keyboard layouts, clipboard, uploads). CozyCast runs it **unmodified** and
controls it from outside through its API, so upgrading neko means changing
a tag. neko is maintained, has years of edge cases fixed and ships prebuilt
images, for ARM too.

Everything around the desktop is CozyCast's own: accounts, chat, room
permissions and invites in one Go binary with the UI embedded and SQLite
for storage. neko has no drop-in client library yet, so `web/` contains a
small dependency-free client for its protocol.

## How it fits together

```
browser ──HTTP/WebSocket──▶ server (Go) ──REST API──▶ room-default (neko)
   │                          │  accounts, chat,          XFCE + Firefox + VLC,
   │                          │  permissions, UI          capture, H.264 encode
   │                          └─ proxies /neko/<room>/api/ws ──┘
   └── WebRTC media (UDP/TCP 52000), forwarded by the server ──┘
```

- **worker/**: the room image. neko's XFCE image plus Firefox (uBlock Origin,
  set to prefer H.264 so YouTube is cheap to decode in software) and VLC.
- **server/**: for every browser tab it creates a neko member whose
  permissions match the user's (remote control, upload) and hands the tab a
  neko session token. Permission changes apply to the live session. Browsers
  reach only an allowlist of neko endpoints through the server.
- **web/**: Preact + TypeScript + Vite. `src/neko/` speaks the neko v3
  protocol (signalling, WebRTC, binary input over a data channel).
- **node/**: the agent for a room on another computer. It dials out to the
  server over WireGuard; the server then relays that room's media to its
  viewers, so the picture above gains one hop
  ([home hosting](home-hosting.md)).

## Development

From the repository root, build the embedded web UI before testing the Go server.

```bash
(cd web && npm ci && npm run build)
(cd server && go vet ./... && go test ./...)
```

Run the server with `COZYCAST_WEB_DIR=server/webui/dist` to serve the UI from
disk, or use `npm run dev` (Vite proxies `/api` and `/neko` to
`COZYCAST_SERVER`, default `http://localhost:8080`).

## neko gotchas

- Omitted member profile fields default to *allowed*; the server always sends
  the full profile.
- With custom `NEKO_CAPTURE_VIDEO_PIPELINES`, `NEKO_CAPTURE_VIDEO_IDS` must
  list the pipeline ids, or neko panics when a viewer connects.
- Scroll deltas are inverted relative to the browser (positive = up).
- neko's on-demand keyframe for new viewers did not take effect with x264, so
  the encoder emits a keyframe every 2 s; with a 10 s interval new viewers
  waited ~9 s for a picture.
- neko does not send a new keyframe when a browser asks for one either, so a
  keyframe with a part lost for good would spoil the picture for up to 2 s. It
  sends each as one burst of packets, which whatever forwards them must have
  room for (`readBuffer` in `server/internal/fwd`; `./cozycast.sh start` raises
  `net.core.rmem_max` where it is below 2 MB).
- x264 smears a page that is scrolled fast unless told where to look: text is
  drawn over the old text for as long as the scroll lasts. No packet or frame
  is lost then, so the viewer's statistics look clean. The settings against it
  are explained in `worker/entrypoint.sh`. Measured with a page of comments at
  720p and 2.5 Mbit/s: 18% of the picture's blocks wrong during a scroll
  before, 0% with them, at the same CPU load for a film. At 1 to 1.5 Mbit/s it
  still smears, about half as much.
- Since 3.2 neko lets one frame wait for the encoder and drops the others. The
  pipelines in `worker/entrypoint.sh` add a queue of 4 frames: 1080p at
  8 Mbit/s on 2 cores went from 28 to 30 fps with it.
- X11 keysyms for capital letters only type uppercase when Shift is also
  held. Real keyboards are fine; text from mobile keyboards should go through
  neko's paste path.

## Ideas

Unused neko features (per-viewer quality, RTMP broadcast, hardware
encoding, ...) are collected in [ideas.md](ideas.md). How a room on a home computer behind the
server works, what it needs and what is still open is in
[home-hosting.md](home-hosting.md).
