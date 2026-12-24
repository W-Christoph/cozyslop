import { useRef, useState } from 'preact/hooks'
import type { Me, WatchAnime } from '../../api'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { EpisodesDialog } from './EpisodesDialog'
import { ShowDialog } from './ShowDialog'
import { titleOf } from './titles'
import type { WatchlogState } from './useWatchlog'
import { WindowError } from './WindowError'
import styles from './WatchlogWindows.module.css'

interface Open {
  show: number | null // the show that is open
  episodes: { animeId: number; username: string } | null // whose episodes of which show are
  removing: { anime: WatchAnime; everyone: boolean } | null // asked about first
}

export type Windows = ReturnType<typeof useWindows>

// Which of the watchlog's windows are open, one over the other. An error is
// about the window it came up in: opening or closing one forgets it.
export function useWindows(clearError: () => void, show: number | null = null) {
  const [open, setOpen] = useState<Open>({ show, episodes: null, removing: null })
  return {
    ...open,
    any: open.show !== null || open.episodes !== null || open.removing !== null,
    set: (next: Partial<Open>) => { clearError(); setOpen((o) => ({ ...o, ...next })) },
    // Every window about a show that was removed closes.
    closeAbout: (animeId: number) => setOpen((o) => ({
      show: o.show === animeId ? null : o.show,
      episodes: o.episodes?.animeId === animeId ? null : o.episodes,
      removing: o.removing?.anime.id === animeId ? null : o.removing,
    })),
  }
}

// What a window is about stays as it was last known once a refresh no longer
// has it (removed by someone else): a refresh closes no window.
export function useKept<T>(found: T | undefined, id: unknown) {
  const last = useRef<{ id: unknown; found?: T }>({ id })
  if (found || last.current.id !== id) last.current = { id, found }
  return last.current.found
}

// The windows over the watchlog: a show with everything to do about it
// (ShowDialog), someone's episodes of it, and the question before removing
// one. What went wrong is said in the one on top.
export function WatchlogWindows({ log, windows, user, playing, links, onPlay }: {
  log: WatchlogState
  windows: Windows
  user: Me
  playing?: number // the anime the room is watching
  links: boolean // without onPlay, an episode opens in a tab of this browser
  onPlay?: (anime: WatchAnime, episode: number) => void
}) {
  const { data, people, watchedOf, modeOf, mayChange, error } = log
  const { episodes, removing } = windows
  const [removal, setRemoval] = useState(false) // it is on its way
  const find = (id?: number | null) => data?.anime.find((a) => a.id === id)
  const show = useKept(find(windows.show), windows.show)
  const anime = useKept(find(episodes?.animeId), episodes?.animeId)
  const person = useKept(people.find((p) => p.username === episodes?.username), episodes?.username)
  async function remove({ anime, everyone }: NonNullable<Open['removing']>) {
    setRemoval(true)
    if (await log.remove(anime.id, everyone)) windows.closeAbout(anime.id)
    setRemoval(false)
  }
  return <>
    {show && data && (
      <ShowDialog anime={show} self={user.username} playing={show.id === playing} busy={log.busy} error={episodes || removing ? '' : error}
        people={people.filter((p) => p.username === user.username || modeOf(show.id, p.username) !== null)}
        watchedOf={(u) => watchedOf(show.id, u)} modeOf={(u) => modeOf(show.id, u)} mayChange={mayChange}
        mayRemove={user.admin}
        names={data.aliases.filter((l) => l.animeId === show.id).map((l) => l.alias)} onUnlink={user.admin ? (alias) => { void log.unlink(alias) } : undefined}
        onEpisodes={(p) => windows.set({ episodes: { animeId: show.id, username: p.username } })} onSet={(u, episode) => { void log.setWatched(show.id, u, episode, episode, true) }}
        onFollow={(u, mode) => { void log.setFollow(show.id, u, mode) }} onAddress={(url) => log.setAddress(show.id, url)}
        links={links} onPlay={onPlay ? (episode) => onPlay(show, episode) : undefined} onRefresh={() => { void log.refresh(show.id) }}
        onRemove={() => windows.set({ removing: { anime: show, everyone: true } })} onClose={() => windows.set({ show: null })} />
    )}
    {anime && person && (
      <EpisodesDialog anime={anime} person={person} self={person.username === user.username} error={removing ? '' : error}
        watched={watchedOf(anime.id, person.username)} editable={mayChange(person.username)}
        mode={modeOf(anime.id, person.username)} onFollow={(mode) => { void log.setFollow(anime.id, person.username, mode) }}
        onSet={(from, to, watched) => { void log.setWatched(anime.id, person.username, from, to, watched) }}
        onClose={() => windows.set({ episodes: null })} />
    )}
    {removing && (
      <Modal title={removing.everyone ? 'Remove show for everyone' : 'Remove from my list'} size="sm" onClose={() => windows.set({ removing: null })} footer={<>
        <Button variant="ghost" onClick={() => windows.set({ removing: null })}>Cancel</Button>
        <Button variant="danger" disabled={removal} onClick={() => { void remove(removing) }}>{removal ? 'Removing…' : 'Remove'}</Button>
      </>}>
        <p class={styles.confirm}>{removing.everyone
          ? <>Remove <strong>{titleOf(removing.anime)}</strong> from everyone’s list, with their progress in it? This cannot be undone.</>
          : <>Remove <strong>{titleOf(removing.anime)}</strong> from your list, with the episodes you watched? This cannot be undone. To keep those, drop it instead.</>}</p>
        <WindowError error={error} />
      </Modal>
    )}
  </>
}
