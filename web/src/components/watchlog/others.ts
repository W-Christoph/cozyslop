import type { WatchAnime, Watchlog } from '../../api'

// What the others want to watch, beside my own list: what we both want to
// watch first, then what I might want to as well. What they or I have
// started is left out.

// both: I want to watch it too. theirs: it is not on my list.
export type OthersSection = 'both' | 'theirs'
export const othersSections: readonly OthersSection[] = ['both', 'theirs']

export interface Wanting {
  username: string
  at: number // when they put it on their list
}

export interface OthersItem {
  anime: WatchAnime
  people: Wanting[] // the others who want to watch it: those here first
  section: OthersSection
  at: number // when one of them put it on their list last
}

// The shows on the Want to watch of those given (everyone else when not),
// and not started by me.
export function othersList(log: Watchlog, self: string, here: ReadonlySet<string>, only?: ReadonlySet<string>): OthersItem[] {
  const anime = new Map(log.anime.map((a) => [a.id, a]))
  const started = new Set(log.progress.filter((p) => p.watched.length > 0).map((p) => `${p.animeId}:${p.username}`))
  const mine = new Map(log.follows.filter((f) => f.username === self).map((f) => [f.animeId, f.mode]))
  const wanted = new Map<number, Wanting[]>()
  for (const f of log.follows) {
    if (f.username === self || f.mode !== 'planned' || started.has(`${f.animeId}:${f.username}`) || (only && !only.has(f.username))) continue
    const my = mine.get(f.animeId)
    if (!anime.has(f.animeId) || my !== undefined && (my !== 'planned' || started.has(`${f.animeId}:${self}`))) continue
    wanted.set(f.animeId, [...wanted.get(f.animeId) ?? [], { username: f.username, at: f.changedAt }])
  }
  const items: OthersItem[] = []
  for (const [id, people] of wanted) {
    people.sort((x, y) => Number(here.has(y.username)) - Number(here.has(x.username)) || x.username.localeCompare(y.username))
    items.push({ anime: anime.get(id)!, people, section: mine.has(id) ? 'both' : 'theirs', at: Math.max(...people.map((p) => p.at)) })
  }
  // With those here first, then more of the others, then the latest.
  const hereOn = (i: OthersItem) => i.people.filter((p) => here.has(p.username)).length
  return items.sort((x, y) => othersSections.indexOf(x.section) - othersSections.indexOf(y.section)
    || hereOn(y) - hereOn(x) || y.people.length - x.people.length || y.at - x.at || x.anime.title.localeCompare(y.anime.title))
}
