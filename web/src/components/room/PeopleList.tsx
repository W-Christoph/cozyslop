import { useLayoutEffect, useRef } from 'preact/hooks'
import { preferences } from '../../app/state'
import type { User } from '../../room/protocol'
import { applyNameColors } from '../chat/nameColor'
import { useRoomStore } from './RoomContext'
import { UserAvatar } from './UserAvatar'
import { userIdentity } from './UserHoverName'
import styles from './PeopleList.module.css'

// Who is in the room, grouped as in a chat app's member list.
export function PeopleList() {
  const store = useRoomStore()
  const root = useRef<HTMLDivElement>(null)
  const { showMuted } = preferences.value
  const users = [...store.users.value.values()]
  const remote = store.remoteHolder.value
  const groups: [string, User[]][] = [
    ['Watching', users.filter((u) => u.active && !(showMuted && (u.muted || u.listening)))],
    ['Listening', users.filter((u) => u.active && showMuted && u.listening && !u.muted)],
    ['Sound off', users.filter((u) => u.active && showMuted && u.muted && !u.paused)],
    ['Paused', users.filter((u) => u.active && showMuted && u.paused)],
    ['Away', users.filter((u) => !u.active)],
  ]
  useLayoutEffect(() => applyNameColors(root.current))
  return <div ref={root} class={styles.people}>
    {groups.filter(([, list]) => list.length).map(([name, list]) => <section key={name} aria-label={name}>
      <h3 class={styles.heading}>{name} — {list.length}</h3>
      <ul class={styles.list}>
        {list.map((user) => <li key={user.key} class={`${styles.person} ${user.active ? '' : styles.away}`}>
          <UserAvatar user={user} small />
          <div class={styles.names}>
            <span data-chat-name class={styles.name} style={{ '--name-colour': user.nameColor }}>{user.nickname}</span>
            <span class={styles.detail}>{remote === user.key ? 'Has the remote' : userIdentity(user)}</span>
          </div>
        </li>)}
      </ul>
    </section>)}
  </div>
}
