import { preferences } from '../../app/state'
import { PeopleList } from './PeopleList'
import { useRoomStore } from './RoomContext'
import { StreamPreview } from './StreamPreview'
import styles from './PeoplePanel.module.css'

// The left column of the chat view, where the stream was: what is on the
// desktop, and who is in the room.
export function PeoplePanel() {
  const store = useRoomStore()
  const preview = preferences.value.streamPreview > 0 && (store.paused.value || store.audioOnly.value) && !store.desktopOffline.value
  return (
    <aside class={styles.panel} aria-label="People">
      {preview && <section aria-label="On the desktop">
        <h2 class={styles.heading}>On the desktop</h2>
        <StreamPreview class={styles.preview} />
      </section>}
      <PeopleList />
    </aside>
  )
}
