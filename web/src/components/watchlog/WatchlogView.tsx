import { useMemo, useState } from 'preact/hooks'
import type { Me, WatchAnime, WatchEntry, WatchPerson } from '../../api'
import { Avatar } from '../ui/Avatar'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Field'
import { EmptyState } from '../ui/EmptyState'
import { Notice } from '../ui/Notice'
import { Spinner } from '../ui/Spinner'
import { LoadError } from './LoadError'
import { escapeClears } from './searchKeys'
import { useWatchlog } from './useWatchlog'
import { WatchList } from './WatchList'
import type { ListActions } from './WatchListLine'
import { WatchHistory } from './WatchHistory'
import { useWindows, WatchlogWindows } from './WatchlogWindows'
import { WatchOthers } from './WatchOthers'
import { isAddress, LinkResults, linkEpisode, WatchResults } from './WatchResults'
import { WatchTable } from './WatchTable'
import styles from './WatchlogView.module.css'

const TAB_KEY = 'cozycast-watchlog-tab'

// The watchlog's views: my list, what I watched, what the others want to
// watch, and for admins every show with everyone's progress.
type Tab = 'list' | 'history' | 'others' | 'all'
const tabs: { id: Tab; icon: IconName; label: string }[] = [
  { id: 'list', icon: 'play', label: 'My list' },
  { id: 'history', icon: 'clock', label: 'Just watched' },
  { id: 'others', icon: 'users', label: 'Others' },
  { id: 'all', icon: 'shield', label: 'All shows' },
]

function loadTab(): Tab {
  try {
    const stored = localStorage.getItem(TAB_KEY)
    return tabs.find((t) => t.id === stored)?.id ?? 'list'
  } catch {
    return 'list'
  }
}

// The watchlog itself: my list (WatchList), what I watched (WatchHistory),
// what the others want to watch (WatchOthers) and every show (WatchTable),
// under one search for finding a show and adding one (WatchResults), or one
// from an episode's address pasted there (LinkResults). A show opens with
// everything to do about it (WatchlogWindows). In a room (present is given)
// the list knows who is there, and the show that plays comes first; it asks
// again when version changes. A show's next episode opens in the room's
// Firefox (onPlay), or outside a room in a tab.
export function WatchlogView({ user, present, playing, version, onPlay }: {
  user: Me
  present?: WatchPerson[] // the accounts in the room
  playing?: number // the anime the room is watching
  version?: unknown
  onPlay?: (anime: WatchAnime, episode: number) => void // in a room, for who may use the remote
}) {
  const log = useWatchlog(user, present, version)
  const { data, people, error } = log
  const windows = useWindows(log.clearError)
  const [chosen, setChosen] = useState<Tab>(() => (present ? 'list' : loadTab()))
  const tab = chosen === 'all' && !user.admin ? 'list' : chosen
  const [search, setSearch] = useState('')
  const text = search.trim()
  const here = useMemo(() => new Set((present ?? []).map((p) => p.username).filter((u) => u !== user.username)), [present, user.username])

  function open(next: Tab) {
    setChosen(next)
    setSearch('')
    if (present) return
    try {
      localStorage.setItem(TAB_KEY, next)
    } catch {
      // Not remembered, then.
    }
  }

  // Once a show found is added or its address saved, the search is done,
  // unless something else was typed meanwhile.
  async function finish(work: Promise<boolean>) {
    if (await work) setSearch((now) => (now === search ? '' : now))
  }

  const actions: ListActions = {
    onShow: (anime) => windows.set({ show: anime.id }), onEpisodes: (anime) => windows.set({ episodes: { animeId: anime.id, username: user.username } }),
    onMode: (anime, mode) => { void log.setFollow(anime.id, user.username, mode) }, onWith: (anime, username, on) => { void log.setWith(anime.id, username, on) },
    onLock: (anime, locked) => { void log.setLocked(anime.id, locked) }, onRemove: (anime) => windows.set({ removing: { anime, everyone: false } }), onPlay, links: !present,
  }
  const heading = present ? 'h3' : 'h2' // in a window, whose title is h2
  const mine = data?.follows.some((f) => f.username === user.username)
  const shownTabs = tabs.filter((t) => t.id !== 'all' || user.admin)
  return <>
    <div class={styles.top}>
      <label class={styles.search}>
        <Icon name="search" size={16} />
        <Input type="search" value={search} placeholder="Find a show, add one, or paste a link…" aria-label="Find a show, add one, or paste an episode’s address"
          onInput={(e) => setSearch(e.currentTarget.value)} onKeyDown={(e) => escapeClears(e, search, () => setSearch(''))} />
      </label>
      {present && (
        <span class={styles.here}>Here: You{people.filter((p) => here.has(p.username)).map((p) => (
          <span key={p.username} class={styles.person}><Avatar src={p.avatarUrl} size={20} />{p.nickname}</span>
        ))}</span>
      )}
    </div>
    <div class={styles.tabs} role="tablist" aria-label="Watchlog">
      {shownTabs.map((t) => (
        <button key={t.id} type="button" role="tab" id={`watchlog-tab-${t.id}`} class={styles.tab} aria-selected={tab === t.id} aria-controls="watchlog-panel"
          tabIndex={tab === t.id ? 0 : -1} onClick={() => open(t.id)} onKeyDown={(e) => {
            // Arrow keys move between the tabs (the ARIA tabs pattern).
            if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return
            e.preventDefault()
            const to = shownTabs[(shownTabs.findIndex((x) => x.id === t.id) + (e.key === 'ArrowRight' ? 1 : shownTabs.length - 1)) % shownTabs.length].id
            open(to)
            document.getElementById(`watchlog-tab-${to}`)?.focus()
          }}>
          <Icon name={t.icon} size={16} />{t.label}
        </button>
      ))}
    </div>
    {error && !windows.any && <Notice tone="error" class={styles.notice}>{error}</Notice>}
    {!data && (log.loadError ? <LoadError error={log.loadError} onRetry={log.reload} /> : <Spinner label="Loading the watchlog…" />)}
    {data && (
      <div id="watchlog-panel" class={styles.panel} role="tabpanel" aria-labelledby={`watchlog-tab-${tab}`}>
        {isAddress(text) ? (
          <LinkResults url={text} log={data} self={user.username} busy={log.busy} heading={heading}
            onAdd={(anime, mode, link) => { void finish(log.add(anime, mode, { url: text, episode: linkEpisode(link) })) }}
            onSave={(anime, link) => { void finish(log.saveAddress(anime.id, text, linkEpisode(link))) }} />
        ) : text ? (
          <WatchResults text={text} log={data} people={people} self={user.username} here={here} busy={log.busy} heading={heading}
            onAdd={(anime, mode) => { void finish(log.add(anime, mode)) }} {...actions} />
        ) : tab === 'list' ? (mine ? (
          <WatchList log={data} people={people} self={user.username} here={here} playing={playing} heading={heading} {...actions} />
        ) : (
          <EmptyState icon="monitor" title="Your list is empty">
            <p class={styles.confirm}>Find a show above to add it, or paste the address of an episode’s page. What you watch in a room comes here by itself.</p>
          </EmptyState>
        )) : tab === 'history' ? (
          <WatchHistory anime={data.anime} people={people} version={`${String(version)} ${log.changes}`} heading={heading} onShow={actions.onShow}
            onUndo={(e: WatchEntry) => log.setWatched(e.animeId, user.username, e.from, e.to, false)} />
        ) : tab === 'others' ? (
          <WatchOthers log={data} people={people} self={user.username} here={here} room={!!present} heading={heading}
            onShow={actions.onShow} onWant={(anime) => { void log.setFollow(anime.id, user.username, 'planned') }} />
        ) : (
          <WatchTable anime={data.anime} people={people} self={user.username} playing={playing}
            watchedOf={log.watchedOf} watchedAt={log.watchedAt} modeOf={log.modeOf}
            onOpen={(anime, person) => windows.set({ episodes: { animeId: anime.id, username: person.username } })} onShow={actions.onShow} />
        )}
      </div>
    )}
    <WatchlogWindows log={log} windows={windows} user={user} playing={playing} links={!present} onPlay={onPlay} />
  </>
}
