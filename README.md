<h1 align="center">
  <img src="web/public/png/favicon.png" alt="" width="68"><br>
  CozyCast
</h1>

<p align="center">
  <strong>A self-hosted watch party with one screen and a remote you can pass around.</strong><br>
  Open a video in Firefox or play a file in VLC. Your friends join from their browsers.
</p>

<p align="center">
  <a href="#host-your-first-room"><strong>Get started with Docker</strong></a> &nbsp;·&nbsp;
  <a href="https://github.com/W-Christoph/cozyslop/archive/refs/heads/main.zip">Download source ZIP</a> &nbsp;·&nbsp;
  <a href="docs/guide.md">Hosting guide</a>
</p>

![Four friends watching a show in CozyCast. Tobi has the remote, with chat and episode progress beside the video.](docs/images/room.jpg)

## Movie night without the countdown

The room has its own Linux desktop. Everyone watches the same player, so when
you rewind to catch a line, everyone sees it again. Your own desktop stays private.

- **Pass the remote.** Take turns browsing in Firefox. On a phone, use the screen as a trackpad and bring up the keyboard to search.
- **Bring your own videos.** Drag a file onto the stream, then open it in VLC from **Files**. Friends can join halfway through without downloading a copy.
- **Pick up tomorrow.** An empty room goes to sleep after a minute. The next person wakes it with the windows and tabs still open. Files and the Firefox profile survive server restarts, too.

## Fullscreen with friends

Press <kbd>F</kbd> to fill the screen. With see-through chat on, messages
float over the video and fade after ten seconds. Press <kbd>T</kbd> to reply,
<kbd>C</kbd> to toggle chat or <kbd>U</kbd> to toggle the viewer list.
Shortcuts pause while you're typing or holding the remote.

![Fullscreen playback with the remote holder on the left and friends’ messages floating over the video on the right.](docs/images/fullscreen.jpg)

## Chat, screenshots and personal settings

**Capture a frame right from the stream.** Crop it down to the detail everyone
missed, preview it and post it in chat. You can also paste an image from your
clipboard, upload a GIF or share an MP4 or WebM clip.

| Chat view | Personal settings |
| --- | --- |
| ![June posts a still from an earlier episode while the current show stays visible in a small preview.](docs/images/chat.jpg) | ![Appearance settings with four theme previews and seven accent colours.](docs/images/appearance.png) |
| Pause your own stream to make room for chat. A small preview keeps you in the loop. Choose **Listen** for audio only or **Watch** to jump back in. | Pick a theme and accent colour, move the viewer list, and try **Classic**, **Modern** or **Compact** chat with a live preview. |

- **Make it yours.** Set an avatar, nickname and name colour. Adjust chat width, text size and how much space pictures take up.
- **Practise a language.** Blur or cover [subtitles](docs/subtitle-detection.md) on your screen while everyone else keeps reading.
- **On a slow connection?** Load chat media only when you click it, or add a little [playback buffering](docs/guide.md#local-stream-buffering) on supported browsers.

## Where did we leave off?

The optional **anime watchlog** tracks episodes for each person. See what you
both want to watch, who needs to catch up and which shows you're saving for
someone else.

![The watchlog suggests episode 4 because Mika is one episode behind and puts Moonrise Radio on hold for Tobi.](docs/images/watchlog.png)

Turn on **Admin → Server settings → Track anime** to get episode suggestions
from Firefox and VLC. Each member can opt out in **Settings → Watchlog**.

## Run a film club or invite a friend

Give Tobi the remote, let June upload tonight's movie and let both post
images in chat. Set defaults for the whole room, then grant extra permissions
to individuals while they're watching.

![Room settings showing separate permissions for remote control, chat images and desktop uploads for each viewer.](docs/images/permissions.png)

- **Choose who gets in.** Open a room to everyone, require an account, limit it to verified members or make it invite-only.
- **Invite guests without accounts.** Send a temporary link for one visit, or give a member lasting access. Set an expiry, cap the number of uses and choose which permissions come with the link.
- **Manage accounts.** Search by nickname or username, verify members, appoint admins and create password reset links.
- **Moderate each room.** Kick a guest, set a timed or permanent ban, or disable an account across the server.
- **Tune a room live.** Change resolution, frame rate and bitrate while everyone stays connected. You can even [run the desktop on a home PC](docs/guide.md#a-room-on-someone-elses-computer) without opening ports at home.

## Host your first room

You'll need a Linux server with a public IP, Docker Compose, Git, Bash and
OpenSSL. **No GPU required.** Clone the repository to use prebuilt images
for amd64 and arm64. The source ZIP builds locally.

```bash
git clone https://github.com/W-Christoph/cozyslop.git cozycast
cd cozycast
./cozycast.sh setup
./cozycast.sh start
```

1. **During setup**, enter the public IP and a domain for automatic HTTPS. Keep the defaults for one always-on room. Save the admin password the script prints.
2. **Open the ports** shown by setup. For the default room with HTTPS, allow TCP on 80 and 443, plus both TCP and UDP on 52000.
3. **Sign in** as `admin` at `https://<your-domain>/login` and open `/room/default`. The room starts public. For a private watch party, choose **Room settings → Access → Invited users**, then create a link under **Invites**.

[No domain yet?](docs/guide.md#install) · [Check hardware measurements](docs/guide.md#measurements) · [Run a room on a home PC without port forwarding](docs/guide.md#a-room-on-someone-elses-computer)

## Documentation

| I want to… | Start here |
| --- | --- |
| Manage a room | [Invites, permissions and files](docs/guide.md#using-a-room) · [Watchlog](docs/architecture.md#watchlog) |
| Run a server | [Hosting guide](docs/guide.md) · [Configuration](docs/guide.md#configuration) · [Admin password recovery](docs/guide.md#reset-the-admin-password) |
| Tune playback | [Stream settings](docs/guide.md#stream-settings) · [Buffering](docs/guide.md#local-stream-buffering) |
| Move an installation | [Server data](docs/guide.md#moving-the-server) · [Room desktop](docs/guide.md#moving-a-rooms-desktop) · [Legacy CozyCast import](docs/migration.md) |
| Work on CozyCast | [Development](docs/guide.md#development) · [Architecture](docs/architecture.md) · [Frontend](docs/frontend.md) · [API](docs/api.md) |

CozyCast uses [neko](https://github.com/m1k1o/neko) to stream each room's desktop over WebRTC.
Licensed under [AGPL-3.0-or-later](LICENSE) · [Third-party notices](NOTICE)
