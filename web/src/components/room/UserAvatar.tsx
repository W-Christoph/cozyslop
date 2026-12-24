import { useState } from 'preact/hooks'
import { avatarOf, soundState } from '../../room/people'
import type { User } from '../../room/protocol'
import { preferences } from '../../app/state'
import { useRoomStore } from './RoomContext'
import styles from './UserAvatar.module.css'

// Loaded up front and kept: an icon still loading when someone pauses would
// show the one before it, or nothing, for a moment.
export const statusIcons = typeof Image === 'function' ? ['/svg/paused.svg', '/svg/headphone-slash.svg', '/svg/music-note.svg'].map((url) => Object.assign(new Image(), { src: url })) : []

export function UserAvatar({ user, small = false }: { user: User; small?: boolean }) {
  const store = useRoomStore()
  const [loadedUrl, setLoadedUrl] = useState<string | null>(null)
  const [failedUrl, setFailedUrl] = useState<string | null>(null)
  const avatarUrl = avatarOf(user)
  const sound = preferences.value.showMuted && soundState(user)
  const reveal = !preferences.value.manualLoadMedia || loadedUrl === avatarUrl
  const remote = store.remoteHolder.value === user.key
  const picture = reveal && failedUrl !== avatarUrl
  const content = <>
    {picture ? <img class={styles.picture} src={avatarUrl} alt="" onError={() => setFailedUrl(avatarUrl)} />
      : <img class={styles.placeholder} src="/svg/user-silhouette.svg" alt="" />}
  </>
  return (
    <div class={`${styles.container} ${small ? styles.small : ''}`}>
      {!reveal ? <button class={`${styles.avatar} ${user.active ? '' : styles.away}`}
        aria-label={`Load profile picture for ${user.nickname}`} onClick={() => setLoadedUrl(avatarUrl)}>{content}</button>
        : <div class={`${styles.avatar} ${user.active ? '' : styles.away}`} style={user.anonymous ? { backgroundColor: user.nameColor } : undefined}>{content}</div>}
      {remote && <><span class={styles.ring} /><span class={styles.remote} title="Remote holder"><img src="/svg/remoteAlpha.svg" alt="Remote holder" /></span></>}
      {sound && <span key={sound} class={styles.muted} title={sound}><img src={`/svg/${!user.muted ? 'music-note' : user.paused ? 'paused' : 'headphone-slash'}.svg`} alt={sound} /></span>}
    </div>
  )
}
