import { useEffect, useMemo, useState } from 'preact/hooks'
import { watchlog, type Me, type WatchAnime, type WatchEntry, type WatchLink, type WatchMode, type WatchPerson, type WatchRange, type Watchlog } from '../../api'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { Avatar } from '../ui/Avatar'
import { Icon, type IconName } from '../ui/Icon'
import { Input } from '../ui/Field'
import { EmptyState } from '../ui/EmptyState'
import { Notice } from '../ui/Notice'
import { Spinner } from '../ui/Spinner'
import { EpisodesDialog } from './EpisodesDialog'
import { withRange } from './episodes'
import { WatchList } from './WatchList'
import type { ListActions } from './WatchListLine'
import { ShowDialog } from './ShowDialog'
import { WatchHistory } from './WatchHistory'
import { WatchOthers } from './WatchOthers'
import { isAddress, LinkResults, linkEpisode, WatchResults } from './WatchResults'
import { WatchTable } from './WatchTable'
import { titleOf } from './titles'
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

const none: readonly WatchRange[] = []
const key = (animeId: number, username: string) => `${animeId}:${username}`

// The watchlog itself: my list (WatchList), what I watched (WatchHistory),
// what the others want to watch (WatchOthers) and every show (WatchTable), under one search for finding a show and adding
// one (WatchResults), or one from an episode's address pasted there
// (LinkResults). A show opens with everything to do about it
// (ShowDialog). In a room (present is given) the list knows who is there,
// and the show that plays comes first; it asks again when version changes. A
// show's next episode opens in the room's Firefox (onPlay), or outside a
// room in a tab. With a focus only that show's window is shown, and closing
// it closes the view (onClose).
export function WatchlogView({ user, present, playing, version, onPlay, focus, onClose }: {
  user: Me
  present?: WatchPerson[] // the accounts in the room
  playing?: number // the anime the room is watching
  version?: unknown
  onPlay?: (anime: WatchAnime, episode: number) => void // in a room, for who may use the remote
  focus?: { animeId: number }
  onClose?: () => void
}) {
  const [data, setData] = useState<Watchlog | null>(null)
  const [error, setError] = useState('')
  const [chosen, setChosen] = useState<Tab>(() => (present ? 'list' : loadTab()))
  const tab = chosen === 'all' && !user.admin ? 'list' : chosen
  const [search, setSearch] = useState('')
  const text = search.trim()
  const [show, setShow] = useState<number | null>(focus?.animeId ?? null) // the show that is open
  const [refreshing, setRefreshing] = useState(false)
  const [removing, setRemoving] = useState<{ anime: WatchAnime; everyone: boolean } | null>(null)
  // Whose episodes of which show are open.
  const [detail, setDetail] = useState<{ animeId: number; username: string } | null>(null)
  // Bumped when what I watched has changed here (WatchHistory).
  const [changes, setChanges] = useState(0)
  const fail = (e: unknown) => setError(e instanceof Error ? e.message : 'Something went wrong.')
  useEffect(() => {
    let current = true
    watchlog.get().then((d) => { if (current) setData(d) }).catch((e) => { if (current) fail(e) })
    return () => { current = false }
  }, [user.username, version])

  // A show nobody has watched yet is not on the server until it is saved:
  // its window needs it.
  const missing = !!focus && !!data && !data.anime.some((a) => a.id === focus.animeId)
  useEffect(() => {
    if (missing) fetchShow(focus!.animeId).catch(fail)
  }, [missing])
  // Its window closed, so does the view.
  useEffect(() => {
    if (focus && show === null && detail === null && removing === null) onClose?.()
  }, [show, detail, removing])

  // Everyone with a list or in the room, and me; me first.
  const people = useMemo(() => {
    const self: WatchPerson = { username: user.username, nickname: user.nickname, nameColor: user.nameColor, avatarUrl: user.avatarUrl }
    const others = new Map([...(data?.people ?? []), ...(present ?? [])].map((p) => [p.username, p]))
    others.delete(self.username)
    return [self, ...others.values()]
  }, [data, user, present])
  const here = useMemo(() => new Set((present ?? []).map((p) => p.username).filter((u) => u !== user.username)), [present, user.username])
  const progress = useMemo(() => new Map(data?.progress.map((p) => [key(p.animeId, p.username), p.watched])), [data])
  const watchedOf = (animeId: number, username: string) => progress.get(key(animeId, username)) ?? none
  const times = useMemo(() => new Map(data?.progress.map((p) => [key(p.animeId, p.username), p.watched.length > 0 ? p.watchedAt : 0])), [data])
  const watchedAt = (animeId: number, username: string) => times.get(key(animeId, username)) ?? 0
  const follows = useMemo(() => new Map(data?.follows.map((f) => [key(f.animeId, f.username), f.mode])), [data])
  const modeOf = (animeId: number, username: string): WatchMode | null => follows.get(key(animeId, username)) ?? null
  const mayChange = (username: string) => user.admin || username === user.username
  // Something did not go through: what the server has is shown again.
  const undone = (e: unknown) => {
    fail(e)
    watchlog.get().then(setData).catch(() => {})
  }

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

  // Adds a show to the server, or brings one up to date from AniList.
  async function fetchShow(id: number) {
    const added = await watchlog.add(id)
    setData((d) => d && {
      ...d,
      anime: [...d.anime.filter((a) => a.id !== added.id), added].sort((a, b) => a.title.localeCompare(b.title)),
    })
  }

  async function refresh(id: number) {
    setError('')
    setRefreshing(true)
    try {
      await fetchShow(id)
    } catch (e) {
      fail(e)
    } finally {
      setRefreshing(false)
    }
  }

  // Puts a show the search found on my list; with the address pasted, where
  // it is watched too.
  async function add(anime: WatchAnime, mode: 'planned' | 'following', link?: WatchLink) {
    setError('')
    setRefreshing(true)
    try {
      if (!data?.anime.some((a) => a.id === anime.id)) await fetchShow(anime.id)
      await setFollow(anime.id, user.username, mode)
      if (link) await setAddress(anime.id, text, linkEpisode(link))
      setSearch('')
    } catch (e) {
      fail(e)
    } finally {
      setRefreshing(false)
    }
  }

  // Shown at once; asked again if the server says no. A show one has
  // watched some of is on one's list.
  async function setWatched(animeId: number, username: string, from: number, to: number, watched: boolean) {
    const now = Date.now() / 1000
    setData((d) => {
      const before = d?.progress.find((p) => p.animeId === animeId && p.username === username)
      const listed = d?.follows.find((f) => f.animeId === animeId && f.username === username)
      const follow = watched && (!listed || listed.mode === 'planned' || listed.mode === 'new' || listed.mode === 'hold')
      return d && {
        ...d,
        progress: [...d.progress.filter((p) => p !== before),
          { animeId, username, watchedAt: watched ? now : before?.watchedAt ?? 0, watched: withRange(before?.watched ?? [], from, to, watched) }],
        follows: follow ? [...d.follows.filter((f) => f !== listed), { animeId, username, mode: 'following', changedAt: now, locked: !!listed?.locked }] : d.follows,
      }
    })
    setError('')
    try {
      await watchlog.setWatched(animeId, username, from, to, watched)
      if (username === user.username) setChanges((n) => n + 1)
      return true
    } catch (e) {
      undone(e)
      return false
    }
  }

  async function setFollow(animeId: number, username: string, mode: WatchMode) {
    setData((d) => d && {
      ...d,
      follows: [...d.follows.filter((f) => f.animeId !== animeId || f.username !== username),
        { animeId, username, mode, changedAt: Date.now() / 1000, locked: d.follows.some((f) => f.animeId === animeId && f.username === username && f.locked) }],
    })
    setError('')
    try {
      await watchlog.setFollow(animeId, username, mode)
    } catch (e) {
      undone(e)
    }
  }

  async function setWith(animeId: number, username: string, on: boolean) {
    setData((d) => d && {
      ...d, with: [...d.with.filter((w) => w.animeId !== animeId || w.username !== username), { animeId, username, mode: on ? 'yes' : 'no' }],
    })
    setError('')
    try {
      await watchlog.setWith(animeId, username, on)
    } catch (e) {
      undone(e)
    }
  }

  // Fixed, who only joined for an episode is forgotten.
  async function setLocked(animeId: number, locked: boolean) {
    setData((d) => d && {
      ...d, follows: d.follows.map((f) => (f.animeId === animeId && f.username === user.username ? { ...f, locked } : f)),
      with: locked ? d.with.filter((w) => w.animeId !== animeId || w.mode !== 'joined') : d.with,
    })
    setError('')
    try {
      await watchlog.setWithLocked(animeId, locked)
    } catch (e) {
      undone(e)
    }
  }

  // Where a show is watched; what is wrong with it is the dialog's to say.
  async function setAddress(animeId: number, url: string, episode?: number) {
    const changed = await watchlog.setAddress(animeId, url, episode)
    setData((d) => d && { ...d, anime: d.anime.map((a) => (a.id === animeId ? changed : a)) })
  }

  // The address pasted, for a show already on my list.
  async function saveLink(anime: WatchAnime, link: WatchLink) {
    setError('')
    setRefreshing(true)
    try {
      await setAddress(anime.id, text, linkEpisode(link))
      setSearch('')
    } catch (e) {
      fail(e)
    } finally {
      setRefreshing(false)
    }
  }

  async function unlink(alias: string) {
    setError('')
    try {
      await watchlog.unlink(alias)
      setData((d) => d && { ...d, aliases: d.aliases.filter((l) => l.alias !== alias) })
    } catch (e) {
      fail(e)
    }
  }

  // Off my list, with what I watched of it; or an admin for everyone.
  async function remove(anime: WatchAnime, everyone: boolean) {
    setRemoving(null)
    setShow(null)
    setError('')
    const gone = (o: { animeId: number; username: string }) => o.animeId === anime.id && (everyone || o.username === user.username)
    try {
      await (everyone ? watchlog.remove(anime.id) : watchlog.removeFromList(anime.id))
      setData((d) => d && {
        ...d, progress: d.progress.filter((p) => !gone(p)), follows: d.follows.filter((f) => !gone(f)), with: d.with.filter((w) => w.animeId !== anime.id),
        ...(everyone && { anime: d.anime.filter((a) => a.id !== anime.id), aliases: d.aliases.filter((l) => l.animeId !== anime.id) }),
      })
      setChanges((n) => n + 1)
    } catch (e) {
      fail(e)
    }
  }

  const detailAnime = detail && data?.anime.find((a) => a.id === detail.animeId)
  const detailPerson = detail && people.find((p) => p.username === detail.username)
  const shown = show !== null && data?.anime.find((a) => a.id === show)
  const episodesOf = (anime: WatchAnime, person: WatchPerson) => setDetail({ animeId: anime.id, username: person.username })
  const actions: ListActions = {
    onShow: (anime) => setShow(anime.id), onEpisodes: (anime) => setDetail({ animeId: anime.id, username: user.username }),
    onMode: (anime, mode) => { void setFollow(anime.id, user.username, mode) }, onWith: (anime, username, on) => { void setWith(anime.id, username, on) },
    onLock: (anime, locked) => { void setLocked(anime.id, locked) }, onRemove: (anime) => setRemoving({ anime, everyone: false }), onPlay, links: !present,
  }
  const heading = present ? 'h3' : 'h2' // in a window, whose title is h2
  const mine = data?.follows.some((f) => f.username === user.username)
  const shownTabs = tabs.filter((t) => t.id !== 'all' || user.admin)
  const dialogs = <>
    {shown && data && (
      <ShowDialog anime={shown} self={user.username} playing={shown.id === playing} busy={refreshing}
        people={people.filter((p) => p.username === user.username || modeOf(shown.id, p.username) !== null)}
        watchedOf={(u) => watchedOf(shown.id, u)} modeOf={(u) => modeOf(shown.id, u)} mayChange={mayChange}
        mayRemove={user.admin}
        names={data.aliases.filter((l) => l.animeId === shown.id).map((l) => l.alias)} onUnlink={user.admin ? (alias) => { void unlink(alias) } : undefined}
        onEpisodes={(person) => episodesOf(shown, person)} onSet={(u, episode) => { void setWatched(shown.id, u, episode, episode, true) }}
        onFollow={(u, mode) => { void setFollow(shown.id, u, mode) }} onAddress={(url) => setAddress(shown.id, url)}
        links={!present} onPlay={onPlay ? (episode) => onPlay(shown, episode) : undefined} onRefresh={() => { void refresh(shown.id) }}
        onRemove={() => setRemoving({ anime: shown, everyone: true })} onClose={() => setShow(null)} />
    )}
    {detailAnime && detailPerson && (
      <EpisodesDialog anime={detailAnime} person={detailPerson} self={detailPerson.username === user.username}
        watched={watchedOf(detailAnime.id, detailPerson.username)} editable={mayChange(detailPerson.username)}
        mode={modeOf(detailAnime.id, detailPerson.username)} onFollow={(mode) => { void setFollow(detailAnime.id, detailPerson.username, mode) }}
        onSet={(from, to, watched) => { void setWatched(detailAnime.id, detailPerson.username, from, to, watched) }}
        onClose={() => setDetail(null)} />
    )}
    {removing && (
      <Modal title={removing.everyone ? 'Remove show for everyone' : 'Remove from my list'} size="sm" onClose={() => setRemoving(null)} footer={<>
        <Button variant="ghost" onClick={() => setRemoving(null)}>Cancel</Button>
        <Button variant="danger" onClick={() => { void remove(removing.anime, removing.everyone) }}>Remove</Button>
      </>}>
        <p class={styles.confirm}>{removing.everyone
          ? <>Remove <strong>{titleOf(removing.anime)}</strong> from everyone’s list, with their progress in it? This cannot be undone.</>
          : <>Remove <strong>{titleOf(removing.anime)}</strong> from your list, with the episodes you watched? This cannot be undone. To keep those, drop it instead.</>}</p>
      </Modal>
    )}
  </>
  // Until the show is there, or what kept it from being.
  if (focus) return <>
    {!shown && !detailAnime && (
      <Modal title="Watchlog" size="sm" onClose={() => onClose?.()}>
        {error ? <Notice tone="error">{error}</Notice> : <Spinner label="Loading the show…" />}
      </Modal>
    )}
    {dialogs}
  </>
  return <>
    <div class={styles.top}>
      <label class={styles.search}>
        <Icon name="search" size={16} />
        <Input type="search" value={search} placeholder="Find a show, add one, or paste a link…" aria-label="Find a show, add one, or paste an episode’s address"
          onInput={(e) => setSearch(e.currentTarget.value)} onKeyDown={(e) => {
            // Keys typed here are not the room's shortcuts.
            e.stopPropagation()
            if (e.key === 'Escape' && search) {
              e.preventDefault()
              setSearch('')
            }
          }} />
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
    {error && <Notice tone="error" class={styles.notice}>{error}</Notice>}
    {!data && !error && <Spinner label="Loading the watchlog…" />}
    {data && (
      <div id="watchlog-panel" class={styles.panel} role="tabpanel" aria-labelledby={`watchlog-tab-${tab}`}>
        {isAddress(text) ? (
          <LinkResults url={text} log={data} self={user.username} busy={refreshing} heading={heading}
            onAdd={(anime, mode, link) => { void add(anime, mode, link) }}
            onSave={(anime, link) => { void saveLink(anime, link) }} />
        ) : text ? (
          <WatchResults text={text} log={data} people={people} self={user.username} here={here} busy={refreshing} heading={heading}
            onAdd={(anime, mode) => { void add(anime, mode) }} {...actions} />
        ) : tab === 'list' ? (mine ? (
          <WatchList log={data} people={people} self={user.username} here={here} playing={playing} heading={heading} {...actions} />
        ) : (
          <EmptyState icon="monitor" title="Your list is empty">
            <p class={styles.confirm}>Find a show above to add it, or paste the address of an episode’s page. What you watch in a room comes here by itself.</p>
          </EmptyState>
        )) : tab === 'history' ? (
          <WatchHistory anime={data.anime} people={people} version={`${String(version)} ${changes}`} heading={heading} onShow={actions.onShow}
            onUndo={(e: WatchEntry) => setWatched(e.animeId, user.username, e.from, e.to, false)} />
        ) : tab === 'others' ? (
          <WatchOthers log={data} people={people} self={user.username} here={here} room={!!present} heading={heading}
            onShow={actions.onShow} onWant={(anime) => { void setFollow(anime.id, user.username, 'planned') }} />
        ) : (
          <WatchTable anime={data.anime} people={people} self={user.username} playing={playing}
            watchedOf={watchedOf} watchedAt={watchedAt} modeOf={modeOf} onOpen={episodesOf} onShow={actions.onShow} />
        )}
      </div>
    )}
    {dialogs}
  </>
}
