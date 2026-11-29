import type { WatchAnime, WatchMode, WatchRange, Watchlog } from '../../api'
import { aired } from './airing'
import { finished, lastEpisode, nextEpisode } from './episodes'

// Someone's list of shows. Only their own shows are on it, and nobody else's
// doing moves one about but that of who they watch it with.

// now: its next episode can be watched. waiting: it is not out yet, or
// someone they watch it with is not here and has not seen it. new: they saw
// one episode in a room, to keep or not. want: on the list for later.
// casual: they watch it along with others, and none of those is here. hold:
// left alone for STALE.
export type ListSection = 'now' | 'waiting' | 'want' | 'new' | 'casual' | 'hold' | 'finished' | 'dropped'
export const listSections: readonly ListSection[] = ['now', 'waiting', 'want', 'new', 'casual', 'hold', 'finished', 'dropped']

export const STALE = 60 * 86400 // seconds

export interface ListItem {
  anime: WatchAnime
  mode: WatchMode
  section: ListSection
  watched: readonly WatchRange[]
  next: number // the episode to go on with: who is here and behind has to see it too
  here: string[] // who they watch it with and is here
  behind: { username: string; by: number }[] // of those, who is behind them
  waiting: string[] // who they watch it with, is not here and has not seen the next episode
  ahead: string[] // who they watch it with, is not here, and has seen it
  joined: string[] // who was along for the last episode only
  others: string[] // who else is in the middle of it; those here first
  wanting: string[] // who else has it on their list for later; those here first
  watchedAt: number // when they watched it last; 0 if never
  changedAt: number // when it was put on the list as it is
  locked: boolean // who they watch it with is fixed
}

// How a show is on a list now: one that could be watched on and was left
// alone for long is put away (hold), without anyone having to say so.
export function modeNow(anime: WatchAnime, mode: WatchMode, watched: readonly WatchRange[], at: number, now: number): WatchMode {
  const running = mode === 'following' || mode === 'casual'
  return running && at < now / 1000 - STALE && !finished(watched, anime.episodes) && aired(anime, nextEpisode(watched), now) ? 'hold' : mode
}

export function myList(log: Watchlog, self: string, here: ReadonlySet<string>, now = Date.now()): ListItem[] {
  const anime = new Map(log.anime.map((a) => [a.id, a]))
  const key = (animeId: number, username: string) => `${animeId}:${username}`
  const progress = new Map(log.progress.map((p) => [key(p.animeId, p.username), p]))
  const watchedOf = (id: number, u: string) => progress.get(key(id, u))?.watched ?? []
  const watchedAt = (id: number, u: string) => (watchedOf(id, u).length ? progress.get(key(id, u))!.watchedAt : 0)
  const hereFirst = (users: string[]) => users.sort((a, b) => Number(here.has(b)) - Number(here.has(a)) || a.localeCompare(b))
  const items: ListItem[] = []
  for (const mine of log.follows) {
    const a = anime.get(mine.animeId)
    if (mine.username !== self || !a) continue
    const rows = log.follows.filter((f) => f.animeId === a.id && f.username !== self).map((f) => ({
      username: f.username, watched: watchedOf(a.id, f.username),
      mode: modeNow(a, f.mode, watchedOf(a.id, f.username), Math.max(f.changedAt, watchedAt(a.id, f.username)), now),
    }))
    const watched = watchedOf(a.id, self), last = lastEpisode(watched)
    const mode = modeNow(a, mine.mode, watched, Math.max(mine.changedAt, watchedAt(a.id, self)), now)
    // Who is watched with: if they watch it themselves, and have not finished
    // it. Whoever dropped it or left it alone, or watches casually, is not
    // waited for. Who was picked by hand need not have started it, nor have it on
    // their list.
    const picked = new Map(log.with.filter((w) => w.animeId === a.id).map((w) => [w.username, w.mode]))
    for (const [username, how] of picked) {
      if (how === 'yes' && username !== self && !rows.some((r) => r.username === username)) {
        rows.push({ username, watched: watchedOf(a.id, username), mode: 'planned' })
      }
    }
    const company = rows.filter((r) => (r.mode === 'following' || r.mode === 'new' ? picked.get(r.username) === 'auto' || picked.get(r.username) === 'yes'
      : r.mode === 'planned' && picked.get(r.username) === 'yes') && !finished(r.watched, a.episodes))
    const along = company.filter((r) => here.has(r.username))
    const next = Math.min(nextEpisode(watched), ...along.map((r) => nextEpisode(r.watched)))
    const away = company.filter((r) => !here.has(r.username))
    const waiting = away.filter((r) => lastEpisode(r.watched) < next).map((r) => r.username)
    const rest = rows.filter((r) => !company.includes(r))
    // Someone casual comes along with anyone here who is watching it.
    const someone = rows.some((r) => here.has(r.username) && r.mode === 'following' && !finished(r.watched, a.episodes))
    const section: ListSection = mode === 'dropped' ? 'dropped'
      : finished(watched, a.episodes) ? 'finished'
      : mode === 'hold' ? 'hold'
      : mode === 'new' ? 'new'
      : mode === 'planned' ? 'want'
      : mode === 'casual' && !someone ? 'casual'
      : !aired(a, next, now) || (mode === 'following' && waiting.length > 0) ? 'waiting' : 'now'
    items.push({
      anime: a, mode, section, watched, next, waiting: mode === 'following' ? waiting : [],
      here: along.map((r) => r.username),
      behind: along.filter((r) => lastEpisode(r.watched) < last).map((r) => ({ username: r.username, by: last - lastEpisode(r.watched) })),
      ahead: away.filter((r) => lastEpisode(r.watched) >= next).map((r) => r.username),
      joined: rest.filter((r) => picked.get(r.username) === 'joined').map((r) => r.username),
      others: hereFirst(rest.filter((r) => picked.get(r.username) !== 'joined' && r.watched.length > 0 && r.mode !== 'dropped' && r.mode !== 'hold' && !finished(r.watched, a.episodes)).map((r) => r.username)),
      wanting: hereFirst(rest.filter((r) => r.mode === 'planned').map((r) => r.username)),
      watchedAt: watchedAt(a.id, self), changedAt: mine.changedAt, locked: mine.locked,
    })
  }
  // With those here first; then what was watched last. What waits for
  // someone comes before what has to air, which comes soonest first.
  const airs = (i: ListItem) => (i.section === 'waiting' && !aired(i.anime, i.next, now) ? i.anime.nextAiringAt ?? Infinity : 0)
  return items.sort((a, b) => listSections.indexOf(a.section) - listSections.indexOf(b.section)
    || (a.section === 'now' ? b.here.length - a.here.length : 0)
    || (airs(a) === airs(b) ? 0 : airs(a) - airs(b))
    || (a.section === 'want' ? Number(b.wanting.some((u) => here.has(u))) - Number(a.wanting.some((u) => here.has(u))) : 0)
    || (b.watchedAt || b.changedAt) - (a.watchedAt || a.changedAt) || a.anime.title.localeCompare(b.anime.title))
}

// Whether a show's titles have all the words of a text.
export function matches(anime: WatchAnime, text: string) {
  const titles = `${anime.title} ${anime.titleEnglish}`.toLowerCase()
  return text.toLowerCase().split(/\s+/).every((word) => titles.includes(word))
}
