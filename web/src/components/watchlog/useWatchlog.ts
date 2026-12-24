import { useEffect, useMemo, useRef, useState } from 'preact/hooks'
import { errorText, watchlog, type Me, type WatchAnime, type WatchMode, type WatchPerson, type WatchRange, type Watchlog } from '../../api'
import { useRefresh } from '../useRefresh'
import { withRange } from './episodes'

const none: readonly WatchRange[] = []
const key = (animeId: number, username: string) => `${animeId}:${username}`

export type WatchlogState = ReturnType<typeof useWatchlog>

// The watchlog's data and what changes it, for the page (WatchlogView) and
// one show's window (WatchlogShow). A change shows at once; what the server
// has is shown again if it says no. It is asked for again when version
// changes, and now and then (useRefresh).
export function useWatchlog(user: Me, present?: WatchPerson[], version?: unknown) {
  const [data, setData] = useState<Watchlog | null>(null)
  const [loadError, setLoadError] = useState('') // matters only while there is no data
  const [error, setError] = useState('') // of the last change
  const [busy, setBusy] = useState(false) // AniList is being asked, or an address saved
  // Bumped when what I watched has changed here (WatchHistory).
  const [changes, setChanges] = useState(0)
  const fail = (e: unknown) => setError(errorText(e))

  // An answer asked for before a change does not have it, and would undo it
  // on the screen: it is dropped, and asked for again once no change is on
  // its way.
  const asked = useRef(0) // goes up with each request and change: older answers are dropped
  const sending = useRef(0) // changes on their way
  const due = useRef(false) // the server may have something else than what is shown
  async function load() {
    due.current = true
    if (sending.current > 0) return
    const at = ++asked.current
    try {
      const got = await watchlog.get()
      if (at !== asked.current) return
      due.current = false
      setData(got)
      setLoadError('')
    } catch (e) {
      if (at === asked.current) setLoadError(errorText(e))
    }
  }
  async function send<T>(request: () => Promise<T>) {
    sending.current++
    asked.current++
    try {
      return await request()
    } catch (e) {
      due.current = true
      throw e
    } finally {
      if (--sending.current === 0 && due.current) void load()
    }
  }
  useEffect(() => {
    void load()
    return () => { asked.current++ }
  }, [user.username, version])
  useRefresh(() => { void load() })

  // Everyone with a list or in the room, and me; me first.
  const people = useMemo(() => {
    const self: WatchPerson = { username: user.username, nickname: user.nickname, nameColor: user.nameColor, avatarUrl: user.avatarUrl }
    const others = new Map([...(data?.people ?? []), ...(present ?? [])].map((p) => [p.username, p]))
    others.delete(self.username)
    return [self, ...others.values()]
  }, [data, user, present])
  const progress = useMemo(() => new Map(data?.progress.map((p) => [key(p.animeId, p.username), p])), [data])
  const follows = useMemo(() => new Map(data?.follows.map((f) => [key(f.animeId, f.username), f.mode])), [data])
  const watchedOf = (animeId: number, username: string) => progress.get(key(animeId, username))?.watched ?? none
  const watchedAt = (animeId: number, username: string) => (watchedOf(animeId, username).length > 0 ? progress.get(key(animeId, username))!.watchedAt : 0)
  const modeOf = (animeId: number, username: string): WatchMode | null => follows.get(key(animeId, username)) ?? null
  const mayChange = (username: string) => user.admin || username === user.username

  // Shows a change and sends it; whether it went through.
  async function change(apply: (d: Watchlog) => Watchlog, request: () => Promise<unknown>) {
    setData((d) => d && apply(d))
    setError('')
    try {
      await send(request)
      return true
    } catch (e) {
      fail(e)
      return false
    }
  }

  // What takes a while, with the buttons for it switched off meanwhile;
  // whether it went through.
  async function run(work: () => Promise<unknown>) {
    setError('')
    setBusy(true)
    try {
      return (await work()) !== false
    } catch (e) {
      fail(e)
      return false
    } finally {
      setBusy(false)
    }
  }

  // Adds a show to the server, or brings one up to date from AniList.
  async function fetchShow(id: number) {
    const added = await send(() => watchlog.add(id))
    setData((d) => d && {
      ...d,
      anime: [...d.anime.filter((a) => a.id !== added.id), added].sort((a, b) => a.title.localeCompare(b.title)),
    })
  }
  const refresh = (id: number) => run(() => fetchShow(id))

  // Where a show is watched: answers it as the server keeps it, or throws
  // what is wrong with it.
  async function setAddress(animeId: number, url: string, episode?: number) {
    const changed = await send(() => watchlog.setAddress(animeId, url, episode))
    setData((d) => d && { ...d, anime: d.anime.map((a) => (a.id === animeId ? changed : a)) })
    return changed.watchUrl ?? ''
  }
  const saveAddress = (animeId: number, url: string, episode: number) => run(() => setAddress(animeId, url, episode))

  // Puts a show the search found on my list; with an address, where it is
  // watched too.
  const add = (anime: WatchAnime, mode: 'planned' | 'following', address?: { url: string; episode: number }) => run(async () => {
    if (!data?.anime.some((a) => a.id === anime.id)) await fetchShow(anime.id)
    if (!await setFollow(anime.id, user.username, mode)) return false
    if (address) await setAddress(anime.id, address.url, address.episode)
  })

  // A show one has watched some of is on one's list.
  async function setWatched(animeId: number, username: string, from: number, to: number, watched: boolean) {
    const now = Date.now() / 1000
    const done = await change((d) => {
      const before = d.progress.find((p) => p.animeId === animeId && p.username === username)
      const listed = d.follows.find((f) => f.animeId === animeId && f.username === username)
      const follow = watched && (!listed || listed.mode === 'planned' || listed.mode === 'new' || listed.mode === 'hold')
      return {
        ...d,
        progress: [...d.progress.filter((p) => p !== before),
          { animeId, username, watchedAt: watched ? now : before?.watchedAt ?? 0, watched: withRange(before?.watched ?? [], from, to, watched) }],
        follows: follow ? [...d.follows.filter((f) => f !== listed), { animeId, username, mode: 'following', changedAt: now, locked: !!listed?.locked }] : d.follows,
      }
    }, () => watchlog.setWatched(animeId, username, from, to, watched))
    if (done && username === user.username) setChanges((n) => n + 1)
    return done
  }

  const setFollow = (animeId: number, username: string, mode: WatchMode) => change((d) => ({
    ...d,
    follows: [...d.follows.filter((f) => f.animeId !== animeId || f.username !== username),
      { animeId, username, mode, changedAt: Date.now() / 1000, locked: d.follows.some((f) => f.animeId === animeId && f.username === username && f.locked) }],
  }), () => watchlog.setFollow(animeId, username, mode))

  const setWith = (animeId: number, username: string, on: boolean) => change((d) => ({
    ...d, with: [...d.with.filter((w) => w.animeId !== animeId || w.username !== username), { animeId, username, mode: on ? 'yes' : 'no' }],
  }), () => watchlog.setWith(animeId, username, on))

  // Fixed, who only joined for an episode is forgotten.
  const setLocked = (animeId: number, locked: boolean) => change((d) => ({
    ...d, follows: d.follows.map((f) => (f.animeId === animeId && f.username === user.username ? { ...f, locked } : f)),
    with: locked ? d.with.filter((w) => w.animeId !== animeId || w.mode !== 'joined') : d.with,
  }), () => watchlog.setWithLocked(animeId, locked))

  async function unlink(alias: string) {
    setError('')
    try {
      await send(() => watchlog.unlink(alias))
      setData((d) => d && { ...d, aliases: d.aliases.filter((l) => l.alias !== alias) })
    } catch (e) {
      fail(e)
    }
  }

  // Off my list, with what I watched of it; or an admin for everyone.
  async function remove(animeId: number, everyone: boolean) {
    setError('')
    const gone = (o: { animeId: number; username: string }) => o.animeId === animeId && (everyone || o.username === user.username)
    try {
      await send(() => (everyone ? watchlog.remove(animeId) : watchlog.removeFromList(animeId)))
      setData((d) => d && {
        ...d, progress: d.progress.filter((p) => !gone(p)), follows: d.follows.filter((f) => !gone(f)), with: d.with.filter((w) => w.animeId !== animeId),
        ...(everyone && { anime: d.anime.filter((a) => a.id !== animeId), aliases: d.aliases.filter((l) => l.animeId !== animeId) }),
      })
      setChanges((n) => n + 1)
      return true
    } catch (e) {
      fail(e)
      return false
    }
  }

  return {
    data, people, watchedOf, watchedAt, modeOf, mayChange, changes, busy, error, clearError: () => setError(''),
    loadError: data ? '' : loadError, reload: () => { setLoadError(''); void load() },
    refresh, add, setAddress, saveAddress, setWatched, setFollow, setWith, setLocked, unlink, remove,
  }
}
