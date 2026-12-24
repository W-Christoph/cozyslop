import { useEffect, useRef } from 'preact/hooks'
import type { Me, WatchAnime, WatchPerson } from '../../api'
import { Modal } from '../Modal'
import { Spinner } from '../ui/Spinner'
import { LoadError } from './LoadError'
import { useWatchlog } from './useWatchlog'
import { useKept, useWindows, WatchlogWindows } from './WatchlogWindows'

// One show's window in a room, without the watchlog around it; the view
// closes with it (onClose).
export function WatchlogShow({ user, animeId, present, playing, version, onPlay, onClose }: {
  user: Me
  animeId: number
  present: WatchPerson[] // the accounts in the room
  playing?: number // the anime the room is watching
  version?: unknown
  onPlay?: (anime: WatchAnime, episode: number) => void // for who may use the remote
  onClose: () => void
}) {
  const log = useWatchlog(user, present, version)
  const windows = useWindows(log.clearError, animeId)
  const show = useKept(log.data?.anime.find((a) => a.id === animeId), animeId)
  // A show nobody has watched yet is not on the server until it is saved:
  // its window needs it. Only at first: one removed later stays removed.
  const loaded = useRef(false)
  useEffect(() => {
    if (!log.data || loaded.current) return
    loaded.current = true
    if (!show) void log.refresh(animeId)
  }, [log.data])
  useEffect(() => { if (!windows.any) onClose() }, [windows.any])
  const error = log.loadError || log.error
  return <>
    {/* Until the show is there, or what kept it from being. */}
    {!show && (
      <Modal title="Watchlog" size="sm" onClose={onClose}>
        {error ? <LoadError error={error} onRetry={() => { if (log.data) void log.refresh(animeId); else log.reload() }} /> : <Spinner label="Loading the show…" />}
      </Modal>
    )}
    <WatchlogWindows log={log} windows={windows} user={user} playing={playing} links={false} onPlay={onPlay} />
  </>
}
