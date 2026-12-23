import { useState } from 'preact/hooks'
import { preferences } from '../../app/state'
import type { RoomWindow } from '../../pages/RoomPage'
import { Modal } from '../Modal'
import { chatViewText, ChatViewActions } from './ChatViewBar'
import { MoreMenu } from './MoreMenu'
import { PeopleList } from './PeopleList'
import { useRoomStore } from './RoomContext'
import { StreamPreview } from './StreamPreview'
import { UserAvatar } from './UserAvatar'
import styles from './PhoneChatBar.module.css'

// How many faces show before the number of people.
const FACES = 3

// What is on, without the program it is on: "Show - Site — Mozilla Firefox".
export function shortTitle(title: string): string {
  return title.replace(/\s+[-–—]\s+(Mozilla Firefox|VLC media player)\b.*$/, '')
}

// The chat view on a phone has this one row over the chat, in place of the
// toolbar and the people: what is on the desktop, who is here (a tap lists
// them), and the ways on.
export function PhoneChatBar({ watchlog, onPersonalSettings, onWindow }: {
  watchlog: boolean
  onPersonalSettings: () => void
  onWindow: (window: RoomWindow) => void
}) {
  const store = useRoomStore()
  const [people, setPeople] = useState(false)
  const offline = store.desktopOffline.value
  const { heading, detail } = chatViewText(store)
  const state = offline ? 'Chat works' : store.paused.value ? 'Paused' : 'Listening'
  const users = [...store.users.value.values()]
  const preview = !offline && preferences.value.streamPreview > 0
  return (
    <header class={styles.bar}>
      {offline ? <img class={styles.cat} src="/svg/loading-cozy.svg" alt="" /> : preview && <div class={styles.preview}><StreamPreview /></div>}
      <div class={styles.text}>
        <strong class={styles.title}>{offline ? 'Desktop offline' : shortTitle(store.windowTitle.value) || heading}</strong>
        <button type="button" class={styles.people} aria-haspopup="dialog" aria-label={`${state}, ${users.length} here: show who`} onClick={() => setPeople(true)}>
          <span class={styles.faces} aria-hidden="true">{users.slice(0, FACES).map((user) => <UserAvatar key={user.key} user={user} small />)}</span>
          {state} · {users.length} here
        </button>
      </div>
      <ChatViewActions />
      <MoreMenu always watchlog={watchlog} onPersonalSettings={onPersonalSettings} onWindow={onWindow} />
      {people && <Modal title="In the room" size="sm" sheet onClose={() => setPeople(false)}>
        <p class={styles.detail}>{offline ? `${heading}. ${detail}` : `On the desktop: ${detail}`}</p>
        <PeopleList />
      </Modal>}
    </header>
  )
}
