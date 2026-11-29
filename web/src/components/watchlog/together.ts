import type { WatchAnime, WatchRange } from '../../api'
import { countEpisodes, nextEpisode } from './episodes'

export interface Together {
  next: number | null // the first episode someone has yet to get to; null when all have finished
  started: boolean // someone has watched some of it
  behind: { username: string; by: number }[] // who has to go on at an earlier episode than the one furthest on, and how many earlier
}

// What a group can watch together: the episode after the last one of whoever
// is least far. watchedOf is empty for someone who has not started.
export function together(anime: WatchAnime, usernames: readonly string[], watchedOf: (username: string) => readonly WatchRange[]): Together {
  const people = usernames.map((u) => ({ username: u, count: countEpisodes(watchedOf(u)), next: nextEpisode(watchedOf(u)) }))
  const next = Math.min(...people.map((p) => p.next)), high = Math.max(1, ...people.map((p) => p.next))
  return {
    next: people.length === 0 || (anime.episodes !== null && next > anime.episodes) ? null : next,
    started: people.some((p) => p.count > 0),
    behind: people.filter((p) => p.next < high).map((p) => ({ username: p.username, by: high - p.next })),
  }
}
