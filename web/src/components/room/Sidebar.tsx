import { preferences } from '../../app/state'
import { ChatPanel } from '../chat/ChatPanel'
import type { TemporaryLine } from '../chat/useChatEvents'
import { useRoomStore } from './RoomContext'
import styles from './Sidebar.module.css'

// phoneView: the chat view on a phone, where the chat has the whole screen.
export function Sidebar({ chatOpen, lines, fullscreen, idle, phoneView = false }: { chatOpen: boolean; lines: readonly TemporaryLine[]; fullscreen: boolean; idle: boolean; phoneView?: boolean }) {
  const store = useRoomStore()
  const transparent = fullscreen && preferences.value.transparentChat
  return <aside hidden={!chatOpen} aria-label="Chat"
    class={`${styles.sidebar} ${phoneView ? styles.phoneView : ''} ${transparent ? styles.transparent : ''} ${transparent && store.isHost.value ? styles.host : ''}`}>
    <ChatPanel lines={lines} active={chatOpen} idle={fullscreen && idle} wide={phoneView} phone={phoneView} />
  </aside>
}
