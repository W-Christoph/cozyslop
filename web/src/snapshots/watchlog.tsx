import { useEffect, useRef } from 'preact/hooks'
import { watchlog, type Me, type WatchAnime, type WatchEntry, type WatchLink, type WatchMode, type WatchRange, type Watchlog, type WatchWith } from '../api'
import { me, serverSettings } from '../app/state'
import type { WatchMine, WatchPlaying, WatchProposal, WatchViewer } from '../room/protocol'
import { RoomContext } from '../components/room/RoomContext'
import { WatchPanel } from '../components/room/WatchPanel'
import { WatchList } from '../components/watchlog/WatchList'
import type { ListActions } from '../components/watchlog/WatchListLine'
import { ShowDialog } from '../components/watchlog/ShowDialog'
import { WatchOthers } from '../components/watchlog/WatchOthers'
import { HistoryDays } from '../components/watchlog/WatchHistory'
import { LinkView, ResultsView } from '../components/watchlog/WatchResults'
import { AnimeSection } from '../components/settings/AnimeSection'
import { AnimeSites } from '../components/admin/AnimeSites'
import { fakeRoom, Variants, type Scene } from './scene'
import styles from './Snapshots.module.css'

// The watchlog: the bar of what plays and the sheet it opens, the question
// whether you watched an episode, and your list.

const now = Date.now()
const day = 86400

// A made-up cover: a gradient in the hue given.
const cover = (hue: number) => `data:image/svg+xml,${encodeURIComponent(
  `<svg xmlns="http://www.w3.org/2000/svg" width="70" height="100"><defs><linearGradient id="g" x2="0" y2="1">` +
  `<stop offset="0" stop-color="hsl(${hue} 55% 55%)"/><stop offset="1" stop-color="hsl(${hue + 40} 45% 25%)"/></linearGradient></defs>` +
  `<rect width="70" height="100" fill="url(#g)"/></svg>`)}`

// The top of the chat, as one in the room sees it; open has the sheet opened.
function Chat({ playing = null, proposal = null, mine = null, open }: { playing?: WatchPlaying | null; proposal?: WatchProposal | null; mine?: WatchMine | null; open?: boolean }) {
  const room = fakeRoom({ self: { key: 'u:1', anonymous: false }, watchPlaying: playing, watchProposal: proposal, watchMine: mine })
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { if (open) box.current?.querySelector('button')?.click() }, [])
  return <div ref={box} class={styles.chat}><RoomContext.Provider value={room}><WatchPanel bar /></RoomContext.Provider></div>
}
const frieren: WatchPlaying = { animeId: 1, title: 'Sousou no Frieren', episode: 9, linked: true }
// A video on a site that is not an anime site.
const lenin: WatchPlaying = { animeId: 0, title: 'Lenin', episode: 3, linked: false, site: 'history.example' }
const mine = (seen: number, mark: WatchMine['mark'] = 'auto'): WatchMine => ({ seen, at: 0.7, length: 24 * 60, mark })

const episode: WatchProposal = {
  id: 1, animeId: 154587, title: 'Sousou no Frieren', coverUrl: cover(160), episodes: 28, episode: 9,
  file: '[SubsPlease] Sousou no Frieren - 09 (1080p).mkv', applyAt: now + 47000, viewers: [],
}
const asking = (viewer: Partial<WatchViewer>, change: Partial<WatchProposal> = {}): WatchProposal => ({
  ...episode, ...change,
  viewers: [{ key: 'u:1', nickname: 'You', coverage: 0.94, checked: true, answered: false, earlier: 0, earlierToo: false, ...viewer }],
})

const show = (id: number, title: string, change: Partial<WatchAnime>): WatchAnime => ({
  id, title, titleEnglish: '', episodes: null, coverUrl: cover(id * 70), addedAt: id, nextEpisode: null, nextAiringAt: null, watchUrl: '', ...change,
})
const people = [
  { username: 'me', nickname: 'Me', nameColor: '#7cf', avatarUrl: '' },
  { username: 'mika', nickname: 'Mika', nameColor: '#fc7', avatarUrl: '' },
  { username: 'tobi', nickname: 'Tobi', nameColor: '#f9b', avatarUrl: '' },
]

// My list, as the server tells it. rows: username -> [mode, episodes watched, days ago]
type Row = [WatchMode, WatchRange[], number?]
function entry(log: Watchlog, anime: WatchAnime, rows: Record<string, Row>, company: Record<string, WatchWith['mode']> = {}) {
  log.anime.push(anime)
  for (const [username, [mode, seen, ago = 1]] of Object.entries(rows)) {
    const at = now / 1000 - ago * day
    log.follows.push({ username, animeId: anime.id, mode, changedAt: at, locked: anime.id === 3 && username === 'me' })
    if (seen.length) log.progress.push({ username, animeId: anime.id, watched: seen, watchedAt: at })
  }
  for (const [username, mode] of Object.entries(company)) log.with.push({ username, animeId: anime.id, mode })
}
const log: Watchlog = { anime: [], people, progress: [], follows: [], with: [], aliases: [] }
const site = (name: string) => ({ watchUrl: `https://site.example/${name}-episode-{ep}` })
entry(log, show(1, 'Sousou no Frieren', { titleEnglish: 'Frieren: Beyond Journey’s End', episodes: 28, ...site('frieren') }), { me: ['following', [[1, 8]]], mika: ['following', [[1, 8]]] }, { mika: 'auto' })
entry(log, show(2, 'Spy x Family', { episodes: 25, ...site('spy') }), { me: ['following', [[1, 5]], 2], mika: ['following', [[1, 5]], 2], tobi: ['new', [[5, 5]], 2] }, { mika: 'auto', tobi: 'joined' })
entry(log, show(3, 'One Piece', site('one-piece')), { me: ['following', [[1, 1100]], 4] })
entry(log, show(4, 'Kusuriya no Hitorigoto', { titleEnglish: 'The Apothecary Diaries', episodes: 24, pageUrl: 'https://stream.example/watch/GX9Q2', pageEpisode: 3 }), { me: ['following', [[1, 3]], 5], tobi: ['following', [[1, 14]]] })
entry(log, show(5, 'Dandadan', { episodes: 12, ...site('dandadan') }), { me: ['following', [[1, 7]], 3], tobi: ['following', [[1, 5]], 6] }, { tobi: 'auto' })
entry(log, show(6, 'Kaiju No. 8', { nextEpisode: 5, nextAiringAt: now / 1000 + 2 * day, ...site('kaiju') }), { me: ['following', [[1, 4]], 6], mika: ['following', [[1, 4]], 6] }, { mika: 'auto' })
entry(log, show(7, 'Vinland Saga', { episodes: 24 }), { me: ['planned', [], 9], mika: ['planned', []] })
entry(log, show(8, 'Pluto', { episodes: 8, ...site('pluto') }), { me: ['planned', [], 8] })
entry(log, show(9, 'Sakamoto Days', { episodes: 22 }), { me: ['new', [[1, 1]]] })
entry(log, show(10, 'Dungeon Meshi', { episodes: 24 }), { me: ['following', [[1, 24]], 30] })
entry(log, show(11, 'Vivy', { episodes: 13 }), { me: ['following', [[9, 13]], 40] })
entry(log, show(12, 'Bleach', { episodes: 366 }), { me: ['following', [[1, 20]], 90] })
entry(log, show(13, 'Naruto', { episodes: 220 }), { me: ['dropped', [[1, 3]], 90] })
entry(log, show(14, 'Dungeon no Naka no Hito', { episodes: 12 }), { tobi: ['following', [[1, 2]]] })
// Just added, and to be watched with someone who has it nowhere yet.
entry(log, show(15, 'Chi.', { titleEnglish: 'Orb: On the Movements of the Earth', episodes: 25 }), { me: ['following', [], 1] }, { tobi: 'yes' })
entry(log, show(16, 'Mushishi', { episodes: 26, ...site('mushishi') }), { me: ['following', [[1, 7]], 12], mika: ['following', [[1, 5]], 12], tobi: ['following', [[1, 7]], 12] }, { mika: 'auto', tobi: 'auto' })
const actions: ListActions = { onShow: () => {}, onEpisodes: () => {}, onMode: () => {}, onWith: () => {}, onLock: () => {}, onRemove: () => {}, onPlay: () => {} }

// My list, with a show's menu or a section that is put away opened.
function List({ here, click, log: shown = log }: { here: string[]; click?: string; log?: Watchlog }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { if (click) box.current?.querySelector<HTMLElement>(click)?.click() }, [])
  return <div ref={box}><WatchList log={shown} people={shown.people} self="me" here={new Set(here)} {...actions} /></div>
}

// With ten others: a show watched with two of them, and one with most.
const many = [...people, ...['Johanna', 'Alex', 'xXDragonSlayerXx', 'Ben', 'Lu', 'Katharina M.', 'Sam', 'Noah'].map((nickname, i) => ({ username: `p${i}`, nickname, nameColor: '#9df', avatarUrl: '' }))]
const manyLog: Watchlog = { ...log, people: many, anime: [], progress: [], follows: [], with: [] }
const others = (seen: (i: number) => number) => Object.fromEntries(many.slice(1).map((p, i): [string, [WatchMode, WatchRange[]]] => [p.username, ['following', [[1, seen(i)]]]]))
entry(manyLog, show(1, 'Sousou no Frieren', { titleEnglish: 'Frieren: Beyond Journey’s End', episodes: 28, ...site('frieren') }), { me: ['following', [[1, 8]]], ...others((i) => (i < 2 ? 8 : 3)) }, { mika: 'auto', tobi: 'auto' })
entry(manyLog, show(2, 'Spy x Family', { episodes: 25, ...site('spy') }), { me: ['following', [[1, 5]]], ...others((i) => 4 + (i % 4)) }, Object.fromEntries(many.slice(1, 9).map((p): [string, 'auto'] => [p.username, 'auto'])))

// What the others want to watch, beside my list: added to my list's shows.
const crossLog: Watchlog = { ...log, anime: [...log.anime], progress: [...log.progress], follows: [...log.follows], with: [...log.with] }
entry(crossLog, show(17, 'Monster', { episodes: 74 }), { me: ['planned', [], 20], tobi: ['following', [[1, 30]], 2] })
entry(crossLog, show(18, 'Cowboy Bebop', { episodes: 26 }), { me: ['following', [[1, 26]], 200], mika: ['planned', [], 3] })
entry(crossLog, show(19, 'Mob Psycho 100', { episodes: 12 }), { mika: ['following', [[1, 6]], 1], tobi: ['planned', [], 4] })
entry(crossLog, show(20, 'Ping Pong the Animation', { episodes: 11 }), { tobi: ['planned', [], 5], mika: ['planned', [], 6] })
entry(crossLog, show(23, 'Kimi no Na wa.', { titleEnglish: 'Your Name.', episodes: 1 }), { me: ['planned', [], 9], mika: ['planned', [], 9] })
entry(crossLog, show(24, 'Sousou no Frieren 2nd Season', { nextEpisode: 4, nextAiringAt: now / 1000 + 2 * day }), { tobi: ['planned', [], 1] })
entry(crossLog, show(21, 'Hunter x Hunter (2011)', { episodes: 148 }), { tobi: ['following', [[1, 148]], 50] })
entry(crossLog, show(22, 'Odd Taxi', { episodes: 13 }), { mika: ['following', [[1, 13]], 30] })
crossLog.follows.push({ username: 'tobi', animeId: 7, mode: 'planned', changedAt: now / 1000 - 3 * day, locked: false })

// What the others want to watch, with a person picked by a click.
function Others({ here, click }: { here: string[]; click?: string }) {
  const box = useRef<HTMLDivElement>(null)
  useEffect(() => { if (click) box.current?.querySelector<HTMLElement>(click)?.click() }, [])
  return <div ref={box}><WatchOthers log={crossLog} people={people} self="me" here={new Set(here)} room={here.length > 0}
    onShow={() => {}} onWant={() => {}} /></div>
}

const entries: WatchEntry[] = [
  { animeId: 1, from: 8, to: 8, count: 1, watchedAt: now / 1000 - 3600, inRoom: true, with: ['mika'] },
  { animeId: 1, from: 7, to: 7, count: 1, watchedAt: now / 1000 - 5200, inRoom: true, with: ['mika'] },
  { animeId: 9, from: 1, to: 1, count: 1, watchedAt: now / 1000 - day, inRoom: true, with: [] },
  { animeId: 2, from: 5, to: 5, count: 1, watchedAt: now / 1000 - 2 * day, inRoom: true, with: ['mika', 'tobi'] },
  { animeId: 3, from: 1, to: 1100, count: 1100, watchedAt: now / 1000 - 40 * day, inRoom: false, with: [] },
]

// For the sheet, which asks the server itself.
me.value = { username: 'me', nickname: 'Me' } as Me
serverSettings.value = { ...serverSettings.value, watchlog: true }
Object.assign(watchlog, {
  get: async () => log,
  sites: async () => ['site.example', 'stream.example', 'eu.mirror.example', 'history.example'].sort()
    .map((host, i) => ({ host, anime: host !== 'history.example', addedAt: now / 1000 - (i + 1) * 30 * day })),
})

// A pasted address of an episode's page, and the shows it may be: Frieren
// is on my list already.
const pasted = (change: Partial<WatchLink>): WatchLink => ({
  title: 'sousou no frieren', episode: 1,
  results: [
    { ...show(1, 'Sousou no Frieren', { titleEnglish: 'Frieren: Beyond Journey’s End', episodes: 28 }), year: 2023 },
    { ...show(21, 'Sousou no Frieren 2nd Season', { titleEnglish: 'Frieren: Beyond Journey’s End Season 2', nextEpisode: 4, nextAiringAt: now / 1000 + 2 * day }), year: 2026 },
    { ...show(22, 'Sousou no Frieren: ●● no Mahou', { episodes: 10 }), year: 2024 },
  ],
  ...change,
})
const linkView = (link: WatchLink | null, error = '') => (
  <LinkView link={link} searching={false} error={error} log={log} self="me" busy={false} onAdd={() => {}} onSave={() => {}} />
)

export const watchlogScenes: Scene[] = [
  {
    name: 'watch-ask',
    about: 'Whether you watched the episode that ended, in its states.',
    width: 1100,
    surface: 'room',
    render: () => (
      <Variants columns={3} items={[
        ['Saw most of ep 9, marked nothing before', <Chat proposal={asking({ earlier: 8 })} />],
        ['Ticked: also mark 1–8', <Chat proposal={asking({ earlier: 8, earlierToo: true })} />],
        ['Some earlier ones not marked', <Chat proposal={asking({ earlier: 3 })} />],
        ['Saw 35%: no unless you say yes', <Chat proposal={asking({ coverage: 0.35, checked: false, earlier: 8 })} />],
        ['Everything before marked', <Chat proposal={asking({})} />],
        ['Episode 2, episode 1 not marked', <Chat proposal={asking({ earlier: 1 }, { episode: 2 })} />],
        ['Show not recognised', <Chat proposal={asking({}, { animeId: 0, title: 'Some Show', episodes: null, applyAt: 0 })} />],
      ]} />
    ),
  },
  {
    name: 'watch-bar',
    about: 'What plays, at the top of the chat, with how much of it you saw.',
    width: 1100,
    surface: 'room',
    render: () => (
      <Variants columns={3} items={[
        ['12% seen', <Chat playing={frieren} mine={mine(0.12)} />],
        ['Past 70%: will be marked', <Chat playing={frieren} mine={mine(0.74)} />],
        ['Said no', <Chat playing={frieren} mine={mine(0.74, 'no')} />],
        ['Not recognised', <Chat playing={{ animeId: 0, title: 'Some Show', episode: 3, linked: false }} mine={mine(0.3)} />],
        ['A long title', <Chat playing={{ ...frieren, title: 'Dungeon ni Deai wo Motomeru no wa Machigatteiru Darou ka', episode: 112 }} mine={mine(0.74)} />],
        ['Site not known yet: is it an anime site?', <Chat playing={lenin} />],
        ['Nothing known about you yet', <Chat playing={frieren} />],
      ]} />
    ),
  },
  {
    name: 'watch-sheet',
    about: 'What the bar opens: whether the episode will be marked, to say so ahead, and the show on your list.',
    width: 1100,
    surface: 'room',
    render: () => (
      <Variants columns={3} items={[
        ['12% seen', <Chat playing={frieren} mine={mine(0.12)} open />],
        ['Past 70%', <Chat playing={frieren} mine={mine(0.74)} open />],
        ['Said no at 74%', <Chat playing={frieren} mine={mine(0.74, 'no')} open />],
        ['Said yes at 12%', <Chat playing={frieren} mine={mine(0.12, 'yes')} open />],
        ['AniList’s guess', <Chat playing={{ ...frieren, linked: false }} mine={mine(0.3)} open />],
        ['Not recognised', <Chat playing={{ animeId: 0, title: 'Some Show', episode: 3, linked: false }} mine={mine(0.3)} open />],
        ['AniList’s guess, not on your list', <Chat playing={{ ...frieren, animeId: 30, title: 'Kowloon Generic Romance', episode: 1, linked: false }} mine={mine(0.02)} open />],
      ]} />
    ),
  },
  ...[
    { name: 'my-list-room', about: 'Your list in a room with Mika. Tobi joined for one episode of Spy x Family.', here: ['mika'], width: 900 },
    { name: 'my-list-alone', about: 'Your list, with nobody else here.', here: [], width: 900 },
    { name: 'my-list-menu', about: 'A show’s menu: who you watch it with, and how it is on your list.', here: ['mika'], width: 900, click: 'button[aria-label="More about Frieren: Beyond Journey’s End"]' },
    { name: 'my-list-many', about: 'A show’s menu, with ten others: watched with two of them.', here: ['mika', 'p0'], width: 900, log: manyLog, click: 'button[aria-label="More about Frieren: Beyond Journey’s End"]' },
    { name: 'my-list-many-phone', about: 'The same on a phone.', here: ['mika', 'p0'], width: 390, log: manyLog, click: 'button[aria-label="More about Frieren: Beyond Journey’s End"]' },
    { name: 'my-list-finished', about: 'What is put away, opened: the second to last button.', here: [], width: 900, click: 'button[aria-expanded="false"]:nth-last-child(2):not([aria-label])' },
    { name: 'my-list-phone', about: 'Your list on a phone.', here: ['mika'], width: 390, click: 'button[aria-label="More about One Piece"]' },
    { name: 'my-list-wide', about: 'Your list on its page.', here: ['mika'], width: 1180 },
  ].map(({ name, about, here, width, click, log }: { name: string; about: string; here: string[]; width: number; click?: string; log?: Watchlog }): Scene => ({ name, about, width, surface: 'page', render: () => <List here={here} click={click} log={log} /> })),
  ...[
    { name: 'watch-others', about: 'What the others want to watch: what you want to as well first.', here: [], width: 900 },
    { name: 'watch-others-person', about: 'Only what Tobi wants to watch.', here: [], width: 900, click: 'button[aria-pressed="false"]:nth-child(3)' },
    { name: 'watch-others-room', about: 'In a room with Mika: she and her shows come first.', here: ['mika'], width: 900 },
    { name: 'watch-others-phone', about: 'What the others want to watch, on a phone.', here: [], width: 390 },
  ].map(({ name, about, here, width, click }): Scene => ({ name, about, width, surface: 'page', render: () => <Others here={here} click={click} /> })),
  {
    name: 'watch-history', about: 'What you watched, by day.', width: 900, surface: 'page',
    render: () => <HistoryDays entries={entries} anime={log.anime} people={people} onShow={() => {}} onUndo={() => {}} onMore={() => {}} />,
  },
  {
    name: 'watch-search', about: 'What the search finds: on your list, and to add.', width: 900, surface: 'page',
    render: () => (
      <ResultsView text="dungeon" log={log} people={people} self="me" here={new Set()} busy={false} searching={false} error="" onAdd={() => {}} {...actions}
        found={[{ ...show(20, 'Dungeon ni Deai wo Motomeru no wa Machigatteiru Darou ka', { episodes: 13 }), titleEnglish: 'Is It Wrong to Try to Pick Up Girls in a Dungeon?', year: 2015 }]} />
    ),
  },
  {
    name: 'watch-link', about: 'An episode’s address pasted into the search: the shows it may be, to add with the address. Frieren is on your list.', width: 900, surface: 'page',
    render: () => linkView(pasted({})),
  },
  {
    name: 'watch-link-states', about: 'The same for an address without the episode, one AniList finds nothing for, and one that names no show.', width: 900, surface: 'page',
    render: () => (
      <Variants columns={1} items={[
        ['No episode in the address', linkView(pasted({ title: 'the journeys end', episode: 0, results: pasted({}).results.slice(0, 1) }))],
        ['Nothing found', linkView(pasted({ title: 'some podcast', results: [] }))],
        ['No show in the address', linkView(null, 'The address does not say the show. Search for it by name, and set the address in its window.')],
      ]} />
    ),
  },
  {
    name: 'watch-site-ask', about: 'A video with an episode number on a site nobody said is an anime site or not: the question, quietly, over the chat.', width: 340, surface: 'room',
    render: () => <Chat playing={lenin} />,
  },
  { name: 'watch-link-phone', about: 'A pasted address on a phone.', width: 390, surface: 'page', render: () => linkView(pasted({})) },
  { name: 'settings-anime', about: 'Settings, Anime.', width: 760, surface: 'page', render: () => <AnimeSection /> },
  { name: 'admin-anime-sites', about: 'Admin, server settings: the sites anime are watched on.', width: 760, surface: 'page', render: () => <AnimeSites /> },
  ...[
    { name: 'show-window', about: 'A show’s window, where it is watched learned from the room’s Firefox: the address can be changed here.', address: 'https://site.example/sousou-no-frieren-episode-{ep}' },
    { name: 'show-window-no-address', about: 'A show’s window before anyone watched it in Firefox: an episode’s page is pasted here.', address: '' },
    { name: 'show-window-admin', about: 'A show’s window for an admin: everyone’s progress to change, names to unlink, the show to remove.', address: 'https://site.example/sousou-no-frieren-episode-{ep}', admin: true },
    { name: 'show-window-alone', about: 'A show’s window with only you on it.', address: 'https://site.example/sousou-no-frieren-episode-{ep}', alone: true },
    { name: 'show-window-phone', about: 'A show’s window on a phone, for an admin.', address: 'https://site.example/sousou-no-frieren-episode-{ep}', admin: true, width: 390 },
    { name: 'show-window-page', about: 'A show’s window for a site whose addresses do not say the episode: only the latest episode’s page, to open again.', address: '', page: 'https://stream.example/watch/G4VUQ1/the-journeys-end' },
  ].map(({ name, about, address, page, admin = false, alone = false, width = 900 }): Scene => ({
    name, about, width, surface: 'page', window: { height: 1150 },
    render: () => (
      <ShowDialog self="me" playing={false} busy={false} mayRemove={admin} mayChange={(u) => admin || u === 'me'} onUnlink={admin ? () => {} : undefined}
        anime={show(2, 'Sousou no Frieren', { titleEnglish: 'Frieren: Beyond Journey’s End', nextEpisode: 10, nextAiringAt: now / 1000 + 86400 * 3 + 3600 * 4, watchUrl: address, pageUrl: page ?? '', pageEpisode: page ? 9 : 0 })}
        people={alone ? people.filter((p) => p.username === 'me') : people} watchedOf={(u) => (u === 'me' ? [[1, 8]] : [[1, 9]])} modeOf={() => 'following'}
        names={admin ? ['sousou no frieren', 'frieren beyond journeys end', '[SubsPlease] Sousou no Frieren'] : address ? ['sousou no frieren'] : []} onEpisodes={() => {}} onSet={() => {}} onFollow={() => {}}
        onAddress={async () => {}} onPlay={() => {}} onRefresh={() => {}} onRemove={() => {}} onClose={() => {}} />
    ),
  })),
]
