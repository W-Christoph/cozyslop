import { useEffect, useMemo, useState } from 'preact/hooks'
import type { WatchAnime } from '../../api'
import { me } from '../../app/state'
import { Modal } from '../Modal'
import { WatchlogShow } from '../watchlog/WatchlogShow'
import { WatchlogView } from '../watchlog/WatchlogView'
import { useRoomStore, type WatchlogFocus } from './RoomContext'

// The watchlog over the room, without leaving it: it knows who is here, and
// the show that plays comes first; a show's next episode opens in the
// desktop's Firefox. For accounts, while the watchlog is on. With a focus,
// only that show's window opens.
export function WatchlogWindow({ focus, onClose }: { focus: WatchlogFocus | null; onClose: () => void }) {
  const store = useRoomStore()
  const user = me.value
  const users = store.users.value
  // Who left the watchlog is not on it, here either.
  const present = useMemo(() => [...users.values()].filter((u) => !u.anonymous && !u.watchlogOff)
    .map((u) => ({ username: u.username, nickname: u.nickname, nameColor: u.nameColor, avatarUrl: u.avatarUrl })), [users])
  // A suggestion that goes was saved or dismissed, and an episode that ends
  // may be saved without one (said ahead): ask again, once the server has
  // written it down.
  const open = store.watchProposal.value !== null
  const plays = store.watchPlaying.value !== null
  const [version, setVersion] = useState(0)
  useEffect(() => {
    if (open || plays) return
    const timer = window.setTimeout(() => setVersion((v) => v + 1), 1000)
    return () => window.clearTimeout(timer)
  }, [open, plays])
  if (!user) return null
  // Opening an episode changes what everyone watches, as the remote does;
  // the window closes for it to be seen.
  const play = store.rights.value.remote ? (anime: WatchAnime, episode: number) => { store.openWatch(anime.id, episode); onClose() } : undefined
  const shared = { user, present, version, onPlay: play, playing: (store.watchProposal.value ?? store.watchPlaying.value)?.animeId || undefined }
  return focus ? <WatchlogShow {...shared} animeId={focus.animeId} onClose={onClose} />
    : <Modal title="Watchlog" size="xl" onClose={onClose}><WatchlogView {...shared} /></Modal>
}
