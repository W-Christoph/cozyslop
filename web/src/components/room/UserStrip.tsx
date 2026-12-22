import { useEffect, useLayoutEffect, useRef } from 'preact/hooks'
import { preferences } from '../../app/state'
import type { User } from '../../room/protocol'
import { useRoomStore } from './RoomContext'
import { UserAvatar } from './UserAvatar'
import { userIdentity, type HoverName } from './UserHoverName'
import styles from './UserStrip.module.css'

// How many people fit left of a phone's camera, at the least.
const besideCamera = 4

// top: in the strip beside a phone's camera, left and right of it.
// folded: the chat view shows the people in its own column; the strip under
// the toolbar folds away.
export function UserStrip({ left, top = false, fullscreen, folded = false, hover, onHover }: { left: boolean; top?: boolean; fullscreen: boolean; folded?: boolean; hover: HoverName | null; onHover: (hover: HoverName | null) => void }) {
  const store = useRoomStore()
  const { smallPfp, showUsernames, outlineNames, showMuted } = preferences.value
  const pinned = useRef<HTMLDivElement | null>(null)
  const touch = useRef(false)
  useLayoutEffect(() => { if (!hover) pinned.current = null }, [hover])
  useEffect(() => {
    const dismiss = (e: PointerEvent) => {
      touch.current = e.pointerType === 'touch'
      if (pinned.current && !pinned.current.contains(e.target as Node)) {
        pinned.current = null
        onHover(null)
      }
    }
    const keyboard = (e: KeyboardEvent) => {
      touch.current = false
      pinned.current = null
      if (e.key === 'Escape') onHover(null)
    }
    document.addEventListener('pointerdown', dismiss, true)
    document.addEventListener('keydown', keyboard, true)
    return () => {
      document.removeEventListener('pointerdown', dismiss, true)
      document.removeEventListener('keydown', keyboard, true)
    }
  }, [onHover])
  const showHover = (e: { currentTarget: HTMLDivElement }, user: User) => {
    const rect = e.currentTarget.getBoundingClientRect()
    onHover({ user, left, below: top, x: left ? rect.right + rect.width * 0.1 : rect.left + rect.width / 2,
      y: left ? rect.top + rect.height / 2 : top ? rect.bottom + 8 : rect.top - 8 })
  }
  const users = Array.from(store.users.value.values())
  const person = (user: User) => <div class={styles.user} role="listitem" key={user.key}>
    <div class={styles.avatar} tabIndex={0} aria-label={[user.nickname, userIdentity(user),
      !user.active && 'away', store.remoteHolder.value === user.key && 'has the remote',
      showMuted && (user.muted ? (user.paused ? 'stream paused' : 'sound off') : user.listening && 'listening, no picture')].filter(Boolean).join(', ')}
      onPointerEnter={(e) => { if (e.pointerType === 'mouse' && !pinned.current) showHover(e, user) }}
      onPointerLeave={() => { if (!pinned.current) onHover(null) }}
      onPointerDown={(e) => {
        if (e.pointerType !== 'touch') return
        if (pinned.current === e.currentTarget) { pinned.current = null; onHover(null) }
        else { pinned.current = e.currentTarget; showHover(e, user) }
      }}
      onFocus={(e) => { if (!touch.current) showHover(e, user) }} onBlur={() => { if (!pinned.current) onHover(null) }}>
      <UserAvatar user={user} small={smallPfp || top} />
    </div>
    {showUsernames && !top && !(smallPfp && left) && <div class={`${styles.name} ${user.active ? '' : styles.away}`}>{user.nickname}</div>}
  </div>
  return (
    <div class={`${styles.strip} ${top ? styles.top : left ? styles.left : styles.bottom} ${smallPfp ? styles.small : ''} ${showUsernames ? styles.names : ''} ${fullscreen ? styles.fullscreen : ''} ${fullscreen && outlineNames ? styles.outlined : ''} ${fullscreen && store.isHost.value ? styles.host : ''} ${folded ? styles.folded : ''}`}
      role="list" aria-label="Room users" inert={folded}>
      {top ? <>
        <div class={styles.side} role="presentation">{users.slice(0, besideCamera).map(person)}</div>
        <div class={styles.side} role="presentation">{users.slice(besideCamera).map(person)}</div>
      </> : users.map(person)}
    </div>
  )
}
