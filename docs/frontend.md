# Frontend

Preact + TypeScript + Vite in `web/`. The room (stream, controls, user list,
chat) is a port of CozyCast's
(`cozycast-server/npm-website/src/private/js/` in the old repository): same
layout, same behaviour, and by default the same look. Everything around it
(rooms page, login, admin area, and the windows opened from a room: personal
settings, room settings, files) has its own design, built from the shared
parts in `components/ui/`.

## Layout

```
web/src/
  main.tsx            entry
  app/App.tsx         router (preact-iso) and page shell
  app/state.ts        session (me), server settings, preferences, page title
  api.ts              fetch wrapper (api.get/post/...), shared response types
  room/protocol.ts    room WebSocket messages (mirror of server/internal/hub/protocol.go)
  room/store.ts       RoomStore: one joined room as signals + actions
  room/useRoom.ts     hook that owns a RoomStore for a component's lifetime
  room/people.ts      what the room says about a person: picture, sound state, mention name
  room/network.ts     StreamNetwork: goes to TCP or buffers more on a bad network
  neko/               neko protocol client (video, input); do not use from pages
  pages/              one component per route; pages/admin/ for the admin area
  components/         everything else, grouped in folders by area (room/, chat/, admin/, ...)
  components/ui/      shared parts of pages and windows: Icon, Dialog, SettingsLayout
                      (navigation left, section right), Section/SettingRow/ToggleRow,
                      Field/Input/Select/Checkbox, Switch, RadioCards, Slider, Badge,
                      Notice, Avatar, EmptyState, CopyField, NewPasswordFields
  components/settings/ the personal settings window, a component per page, and its search
                      (`settingsIndex.ts`); opened through `settingsOpen` in app/state.ts
  styles/tokens.css   design tokens (themes, accent colours)
  styles/base.css     element defaults only
web/public/           static files served at / (svg/, png/, audio/), same paths as CozyCast
```

## Conventions

- Function components, TypeScript strict. One component per file, file named
  after the component (`ChatInput.tsx`).
- **Styles**: every component that needs styling has a sibling CSS module
  (`ChatInput.module.css`) imported as `styles`. Class names camelCase. Only
  `tokens.css` and `base.css` are global. Shared style modules live in
  `components/ui/`; only `settings/ChatPreview` borrows component modules.
  Use tokens (below) instead of raw colours; spacing via `--space-*` where it fits. When porting, copy the
  relevant rules from the old `styles.css` into the module, drop dead rules,
  and keep the visual result identical.
- **Two sets of tokens**: the room uses the `--color-*` tokens carried over
  from CozyCast and the font `--font-sans`; pages and windows use the
  semantic ones (`--bg-*`, `--text*`, `--border*`, `--accent*`, `--danger*`,
  `--success*`) and `--font-ui`. A theme (`<html data-theme>`) defines both
  sets; the accent (`<html data-accent>`) is also the room's highlight
  colour (`--color-orange`).
- **Menus are windows**: anything with more than a couple of controls opens
  as a `Modal` (sizes `sm`, `md`, `lg`, `xl`) or, with several sections, a
  `SettingsWindow`, not in the chat sidebar. Buttons are `Button` (`variant="primary"` for the one main action,
  `ghost`/`danger`/`danger-outline`/`danger-ghost` otherwise); messages are `Notice`.
  Personal preferences apply as they are changed; forms that write to the
  server have a save button.
- **Chat display**: `preferences.chatStyle` (`classic`, `modern`, `compact`)
  is set as `data-chat-style` on the chat panel and styled in the chat's own
  modules; `settings/ChatPreview` draws with those same modules.
  Chat input and inline editing share mention suggestions: `@` at the start
  or after whitespace lists up to eight other room users, filtered by nickname
  (case-insensitive prefixes first, then substrings). Arrows select, Tab/Enter
  or a tap completes, and Escape dismisses. Mentions use nicknames with
  whitespace removed (`A Friend` becomes `@AFriend`), as the existing parser
  and notification sound expect. Nicknames the parser cannot mention (such as
  names containing `@` or parsed as links) are omitted. The accessible listbox
  appears above the textarea, inside the fullscreen element when present.
- **Chat view**: with no picture to show (paused, or sound only) and
  `preferences.chatViewOnPause`, or while the desktop is offline, chat takes
  the stream's place. The chat is one element for all of this
  (`room/Sidebar`: beside the stream, over it in fullscreen, or in its
  place), so that what is written, read or edited stays when it moves; do not
  mount a second one. On wide screens it fills the video slot and its own
  column under `ChatViewBar`, with `ChatPanel` as `wide`, and
  `room/PeoplePanel` (preview, people by watching, listening, sound off,
  paused, away) comes in on its left; the room page becomes a grid so that
  the toolbar keeps its place sideways (the user strip under it goes), and
  the buttons on (`ChatViewActions`) sit beside it under the chat's column. The stream's
  last frame (`store.screen.grabPicture`, kept in `store.lastPicture`) flies into the
  preview and stands in for it until the server's first still. On
  phones, upright or sideways, the chat is the whole screen: one bar
  (`room/PhoneChatBar`: preview, what is on, who is here, listen, watch, More) in place of
  the toolbar and the people, and `ChatPanel` with `wide` and `phone`
  (`data-chat-phone`: rounded text box with a send button). The `wide` chat always has
  the modern look with pictures, a full-width text box, a line where each
  day starts, one where this visit started (`store.joined`) and one in the accent where the tab was
  last left for another tab or window, once someone else wrote meanwhile
  (`store.away`, from `useAwayLine`).
- **Playback**: `store.listen()` is sound only for now (`listening`),
  `watch()` the stream as `preferences.audioOnly` has it, `togglePlayback()`
  (button, shortcut) never resumes into listening. `store.blocked` is set
  while the browser refuses to play sound until someone clicks: such a tab
  counts as sound off, and every view offers `store.screen.play()`.
- **Room events**: the store emits `welcome`, `message`, `joined` and `left`
  (`store.on`), for what happens once: sounds, join and leave lines, unread
  counts, scrolling. Do not work out what is new by comparing `store.chat`.
- **What went wrong in a room** is said where it was asked for. `store.error`
  is only why there is no stream. A refusal goes to whoever sent the message
  with a `ref` (an edit keeps its text in `store.chatEdit`, a restart, a
  file); one without shows for five seconds under the chat (`store.notice`).
  What belongs to no window (network, upload to the desktop, fullscreen)
  sits in the room page's `notices`, over the stream or the chat view.
- **State**: app-wide state from `app/state.ts`; room state and actions from
  the `RoomStore` (pass the store down as a prop or via a context created in
  the room page). Local UI state with hooks. Signals are read with `.value`
  in render.
- **Preferences** change only through `updatePreferences`, which stores the
  change alone, so that two tabs do not undo each other's.
- **Server calls**: only through `api.ts`. `ApiError.message` is meant for
  users; show it as-is (`errorText`). Endpoints are documented in `docs/api.md`.
- **Pages that stay open** ask again with `useRefresh` (every 30 s, and when
  the tab is looked at again). A refresh that fails changes nothing on
  screen, and no answer replaces something newer.
- **Back** closes the window or menu on top instead of leaving the page
  (`ui/backCloses`, a history entry per open one; `useDialogFocus` calls it).
- **No `alert()`/`confirm()` for normal flow**: inline messages or the shared
  modal. A confirm step stays where CozyCast had one (deleting accounts,
  restarting).
- Links are plain `<a href>`; preact-iso handles navigation. Use
  `useLocation().route(path)` for programmatic navigation.
- Accessibility basics: buttons are `<button>`, inputs have labels, modals
  close on Escape and on backdrop click.
- Keep components small; split when a file passes ~200 lines.

- Room keyboard shortcuts are defined in `components/room/shortcuts.ts`;
  `useRoomShortcuts` matches keys and pauses them while typing, holding the
  remote or opening a window. Personal settings has a Shortcuts page.
  `room/RoomTooltip` supplies toolbar and upload tooltips, sharing the room
  surface and arrow styles with `UserCard` in `ui/RoomTooltipSurface.module.css`.

- Stream states share a picture, sentence-case title and optional detail on
  black. Connection loss stays inside the stream; chat is readable with sending
  disabled until reconnecting. Fullscreen errors clear after five seconds.
- Room URLs render the layout immediately, with the stream's loading state
  covering the session lookup, server connection and desktop connection.
  Joining waits for `/api/me` and any legacy login to finish; other pages keep
  the whole-page session loading screen.
- Fullscreen on a phone held upright keeps the toolbar and the chat under the
  stream. The people move to the strip beside the camera, left and right of
  it; the stream starts below (`useCameraStrip`, `safe-area-inset-top`).
- A phone's keyboard lies over the page; while it is open the room keeps to
  the visible part (`useScreenKeyboard`, from `visualViewport`), so that the
  stream stays in sight. Writing in the chat hides the toolbar meanwhile, and
  swipes with nothing to scroll are held, or they would move the visible part
  over the page and the text box out of it.
- Portrait phones use one playback/chat toolbar row and a keyboard-accessible
  More menu for secondary actions. The stream follows the desktop aspect ratio,
  capped at 55% of the viewport; remote controls keep their own row. Touch message
  actions appear on tap and dismiss outside, reserving space only when visible.
  Personal settings carries the license footer, including on phones.
- The room sidebar contains only chat; its toolbar button shows unread messages
  while closed. Avatar cards show identity, remote and sound state
  on hover, focus or tap. The volume track shows its current level.

## Personal settings

Pages go by what a setting is about, not by where it was built: General (My
account, Appearance, Watchlog while the server keeps one) and In a room
(Stream, Chat, People, Subtitle cover, Controls). `settingsIndex.ts` lists
the pages and, for the search, every setting with other words people use for
it ("lag", "font", "notification"). A new setting needs three things: its row
on a page with a `name` (or `data-setting` around a group without a row), an
entry of that name in the index, and good tags. `npm run test:settings` fails
when one is missing.

The search takes the place of the page while there is something in its field.
All words have to fit a setting's title, tags or page; if none has them all,
those with the most come up. A result opens its page, brings the setting into
view and lights it up (`useFoundSetting`). The page under the search is only
hidden, so that a profile being edited is not lost. On a touch screen the
window opens with the focus on the current page, not in the field, which
would bring up the keyboard.

## A bad network

`room/network.ts` looks every 2 seconds at what the browser counts about the
stream (`neko/streamStats.ts`) and, over the last 30 seconds:

- **goes to TCP** when 5 samples lost 3 % or more. Only the sound's packets
  are counted: the picture's are sent again and then count as received, so
  Chrome reports no loss for it even at 8 %. TCP comes with a buffer of 1 s.
- **buffers more** (0.5, 1, 2 s) when 4 samples stuttered: sound made up
  because it came late, or a picture standing still while packets were
  missing. Three calm minutes take a step back; each time that was too early,
  the wait doubles.
- **goes back to UDP** when TCP does not connect within 10 seconds (blocked),
  or stutters (4 samples, after 10 seconds to settle) and is no better than
  UDP was: the share of the sound made up, plus 1 for a picture that stands
  still. It does not try again on this visit. TCP that stutters less than UDP
  did is kept, with a buffer of 2 s.

`room/NetworkNotice` says what was changed, in a few words in the corner of
the stream for 5 seconds; clicks go through it. Only when TCP does not help
enough does it have a button, Sound only, and stays for 10. TCP that is
blocked is not mentioned. Settings › Stream shows the state, with Undo, which
turns all of it off for the visit, and has a switch for each (`autoTcp`,
`autoBuffer`). TCP or a buffer chosen by hand is left alone.

Why TCP is only a try, measured on 2026-12-24 (Chrome on Android, 46 ms away,
about 1 Mbit/s, loss made with netem; "made up" is the share of the sound the
browser had to invent):

| Network | UDP | TCP |
|---|---|---|
| 2 % loss | 1–2.5 % made up, picture fine | one interruption, then clean |
| 5 % loss | 1–4 % made up all the time, picture fine | with 1 s of buffer clean after about 10 s, 1–2 s behind |
| 8 % loss | 4–12 % made up, picture fine | rough for 10 s, then clean and 2 s behind; when lost in bundles 30–40 % made up, 3 s behind and growing |
| 700 kbit/s, too slow | no picture, half the sound made up | about 20 frames a second, sound still broken, 1–6 s behind |

BBR instead of cubic on the server made no clear difference.

## Snapshots

Parts of the UI drawn from made-up data, to look at a state that is hard to
reach for real (a suggestion needs an episode to end). `web/snapshots.html`
shows every scene of `src/snapshots/` under `npm run dev`
(`/snapshots.html`, `?scene=<name>`, `?theme=light`); it is not part of the
build. `npm run snapshots` makes a PNG of each in `snapshots/` (ignored by
git), `npm run snapshots -- watch-ask --theme=light` of some. It uses an
installed Chrome or Edge, or the browser `CHROME_PATH` names (for example
one from `npx @puppeteer/browsers install chrome-headless-shell@stable`); the
pictures use the fonts the computer has.

A scene (`Scene` in `src/snapshots/scene.tsx`) has a name, which is its
file's, a width and a `render` function; `Variants` puts several states side by side, and `fakeRoom`
stands in for a `RoomStore` with the signals given. Add a file of scenes
per area and list it in `src/snapshots/main.tsx`.

## Admin diagnostics

Admin > Diagnostics (`/admin/diagnostics`, `pages/admin/DiagnosticsTab.tsx`)
reads `GET /api/admin/diagnostics/summary` for the time chosen (6 hours to
7 days) and the entries themselves. From the top:

- since when the server runs; when the run before did not shut down, how
  it ended (Go's crash message, or "from outside" with where to look);
- counts, each leading to its entries: starts (after going down), stalls,
  errors, slow or failed requests, AniList's busiest minute against its
  limit of about 90 (calls, data, failures); only starts after going down
  and stalls are marked as needing a look. Delete all is beside the size;
- What went wrong: each time the server was stuck (for how long, why, in
  plain words, its dump) or down (from when it was last seen until it
  started again, how it ended, Go's crash dump), newest first. "Show what
  happened around then" narrows the list below to ±10 minutes;
- Health, two charts a row, all the same size so their times line up: how
  close to stuck (the worst of the four checks against where
  each counts as stuck), CPU, the server's memory, the machine's free
  memory (the rooms' browsers use most), the fullest room's memory against
  its cap and people in the rooms; a limit line (stuck, the cap, AniList's
  limit) shows once the values come within half of it;
- AniList: the busiest minute per bucket against the limit (red where
  calls failed), and the data sent and received;
- everything kept, under a heading per day, by kind (room helpers' polls
  only when asked for), level, room and text, 100 at a time.

Export, beside Refresh, saves the page as text for sending to whoever
helps (`components/admin/diagExport.ts`): the counts, what went wrong in
the page's words, every chart's values per bucket as tables, and every log
entry the filters select (up to 10,000, not only those loaded), one line
each with its attributes as kept. Times are the browser's, its offset in
the first line.

Snapshot, beside Refresh (also with diagnostics off), shows the server's
state now as text (`GET /api/admin/diagnostics/snapshot`: memory above
all), with Copy and Download, for sending to whoever helps. Without HTTPS
the browser keeps the clipboard from the page; Copy then selects the text.

The charts (`components/admin/TimeChart.tsx`) are plain SVG: a line in the
accent, or columns stacked bottom first with a neutral for what went well
and `--danger` for failures (the accent may be red), so failures stand out
whatever the accent. Columns that would be thinner than 3px are merged.
Hover or focus and the arrow keys show a bucket's values; "Table" lists
them. The scenes (`src/snapshots/diagnostics.tsx`) draw the whole page from
a made-up source.

## Admin rooms

The Rooms tab at `/admin/rooms` lists room sources, connection state (Online,
Connecting, or Offline since a time) and people counts, refreshed every 10
seconds. Neko addresses are never shown: Change address starts empty. Admins can register a room, change its address, rotate
its token or remove it; configured rooms are read-only and refer to
`COZYCAST_ROOMS`. Add and New token show the secret only in the issuing modal,
with copy buttons for the token and the container's `COZYCAST_ROOM` /
`COZYCAST_NEKO_TOKEN` environment. Rotation requires restarting the container.
Removal confirms that viewers are disconnected and saved chat, settings and
permissions return when the name is registered again.

## VPN

`/admin/vpn` saves the WireGuard configs: dropped or chosen `.conf` files, a ZIP
(the admin picks from its configs) or pasted text. Nothing is tested unless the
admin presses Test (a server's address, ping and speed) or Measure pings.
Mullvad is one row; `VpnServers` lists its servers, to test them one by one.

In the room, people with the remote right get the shield in the toolbar (on a
phone under More), which opens `VpnWindow`: how it is now, the VPN services if
there is more than one, and the service's countries. A click on a country goes
there, its arrow opens its cities and servers, each with its best one. Test
pings what is listed. Check connection counts the packets the VPN in use loses
(`vpn_check`); admins can measure its speed after that, with the request of the
admin area. `checkVerdict` says what is good. The window is as tall whatever it
shows, and its scroll bar has a lane of its own next to the list. From 9
countries on there is a search, and the last 4 used in this browser come first
(`src/room/vpn.ts`). Flags (`Flag`) come from `country-flag-icons`, as Windows
has none among its emoji; each is a file of its own, loaded when it is shown.

## Password reset links

Accounts in the admin area keep the direct password reset and add a Reset
link action. Its modal generates a link, allows copying it for private
out-of-band delivery, and explains the 24-hour lifetime, single use and
replacement of earlier links. It uses the same global admin right as direct
reset; room trust does not grant account management.

`/reset/:token` is public, even for an already logged-in visitor. It checks
the link, shows the account username and new/repeat password inputs, and uses
the shared form fields and notices. Invalid or expired links show an
InfoScreen asking for a new link from a moderator. Successful redemption
replaces the URL with `/login?passwordReset=1`, reloads cached account state,
and shows a short login confirmation. It does not create a session.

Tokens stay in component state and API POST bodies, with no local storage or
third-party requests. The HTML sets a no-referrer meta policy for SPA
navigation; the server also sends no-referrer, no-store and a same-origin
Content Security Policy on reset page loads.

## Old -> new names

### CSS variables (old `styles.css` -> `tokens.css`)

| old | new |
|---|---|
| `--cozyColor` | `--color-bg` |
| `--cozyColorMenu` | `--color-menu` |
| `--cozyColorAccent` | `--color-accent` |
| `--cozyButton` | `--color-button` |
| `--cozyButtonAccent` | `--color-button-accent` |
| `--cozyScrollbar` / `--cozyScrollThumb` | `--color-scrollbar` / `--color-scroll-thumb` |
| `--cozyHighContrast` | `--color-high-contrast` |
| `--cozyOrange` | `--color-orange` |
| `--cozyTextColor` / `--cozyTextColor70` / `--cozyTextMisc` | `--color-text` / `--color-text-muted` / `--color-text-misc` |
| `--cozyMessageBackground` / `--cozyMessageShadow` / `--cozyMessageHover` | `--color-message-bg` / `--shadow-message` / `--color-message-hover` |
| `--cozySvgFilter` / `--cozyIconChange` | `--icon-filter` / `--icon-invert` |
| `--cozycast-noise` | `--noise` |
| theme classes `defaultDesign` / `legacyDesign` / `lightDesign` | `<html data-theme="default|legacy|light">` (shown as Midnight, Onyx, Light; `dark` = Graphite is new) |

### Old server API -> new

| old | new |
|---|---|
| JWT in localStorage, `authFetch` | session cookie; plain `api.*` calls |
| `GET /api/profile` | `GET /api/me` (`{user: Me | null}`) |
| `POST /api/profile` | `PATCH /api/me` |
| `POST /login`, refresh tokens | `POST /api/auth/login`, `POST /api/auth/logout` |
| `POST /register` | `POST /api/auth/register` (logs in on success) |
| `GET /api/misc`, `POST /api/misc/*` | `GET /api/settings`, `PUT /api/admin/settings` |
| `GET /api/profile/all`, `POST/DELETE /api/profile/{u}` | `/api/admin/users...` |
| `/api/permission/...` | `/api/admin/permissions...` |
| `/api/invite/new|all|{code}` | `/api/admin/invites...` |
| `/api/invite/check/{c}`, `/api/invite/access/{c}`, `/api/invite/use/{c}` | `GET /api/invites/{c}`, `POST /api/invites/{c}/redeem` |
| `GET /api/room` | `GET /api/rooms` |
| `DELETE /api/room/{name}` | removed: rooms come from server configuration |
| room WebSocket `/player/{room}` + `join` message | `/api/rooms/{room}/ws[?access=code]`, see `room/protocol.ts` |
| `localStorage` keys `userSettings`, `design`, `volume`, `muted` | one `preferences` object in `app/state.ts` |
| `banned-<room>` localStorage key | gone: bans are enforced by the server |

### Behaviour changes to reflect in the UI

- Registering logs you in. Invite links remember the code across the
  login/register detour.
- Admins register and manage room connections in the Rooms tab; container
  creation and startup remain separate.
- Bans and kicks arrive as a `kicked` message with a reason; show the reason.
- When the server says the desktop is offline, the video area says so ("It
  reconnects by itself when it is back. Chat still works.") and the store
  stops its token retries; `online` brings an immediate token request.
  Removing a room uses `not_found`; changing a registered room's connection
  uses `room_changed`, with a message to reopen the room. Both are terminal.
- Uploading files into the desktop is a separate permission (`rights.upload`);
  chat images need `rights.image`.
- Clipboard, for whoever holds the remote: Ctrl/Cmd+V pastes the local
  clipboard into the desktop (`control/paste`). A hidden textarea receives
  the browser's native paste event, including in Firefox; the paste chord
  bypasses Guacamole and resets held keys before sending the text. Clipboard
  pastes on desktop and mobile ask for confirmation by default, showing a
  whitespace-preserving preview (at most 2000 Unicode characters, with a
  count of the remainder); accepting sends the full text. Enter accepts,
  Escape/Cancel dismisses, and focus returns to the remote input. Keys do
  not reach the desktop while a dialog is open. Ordinary mobile typing
  remains immediate. "Don't ask again" disables `askBeforePaste`, also
  available as "Ask before pasting into the desktop" in Settings › Controls.
  Like the other personal preferences, it persists in this browser's
  `localStorage`, without account sync. Anything copied on the
  desktop is written to the local clipboard (`clipboard/updated`). Copying
  out needs a focused tab and HTTPS or localhost; browsers refuse it
  otherwise and it silently does nothing.
