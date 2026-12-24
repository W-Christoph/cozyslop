import { PeopleList } from './PeopleList'
import { useRoomStore } from './RoomContext'
import { hasPreview, StreamPreview } from './StreamPreview'
import styles from './PeoplePanel.module.css'

// The left column of the chat view, where the stream was: what is on the
// desktop, and who is in the room.
export function PeoplePanel() {
  const store = useRoomStore()
  return (
    <aside class={styles.panel} aria-label="People">
      {hasPreview(store) && <section aria-label="On the desktop">
        <h2 class={styles.heading}>On the desktop</h2>
        <StreamPreview class={styles.preview} />
      </section>}
      <PeopleList />
    </aside>
  )
}
