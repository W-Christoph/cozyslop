import { preferences, resolveTheme } from '../../app/state'
import { ChatPanel } from '../chat/ChatPanel'
import type { TemporaryLine } from '../chat/useChatEvents'
import { ChatViewBar } from './ChatViewBar'
import { useRoomStore } from './RoomContext'
import styles from './Sidebar.module.css'

// The chat: beside the stream, over it in fullscreen (onStream), or in its
// place, the chat view. All of them are this one element: what is being
// written and read stays when the chat moves.
// stage: the chat view on wide screens, under its bar; the room page puts the
// people on its left. actions: the bar has the buttons on (when the room page
// has no corner for them).
// phoneView: the chat view on a phone, where the chat has the whole screen.
export function Sidebar({ chatOpen, lines, onStream, idle, stage, actions, phoneView }: {
  chatOpen: boolean
  lines: readonly TemporaryLine[]
  onStream: boolean
  idle: boolean
  stage: boolean
  actions: boolean
  phoneView: boolean
}) {
  const store = useRoomStore()
  const { transparentChat, theme } = preferences.value
  const overlay = onStream && transparentChat
  return <aside hidden={!chatOpen} aria-label="Chat"
    // Over the stream it is light on dark in every theme.
    data-theme={overlay && resolveTheme(theme) === 'light' ? 'dark' : undefined}
    class={`${styles.sidebar} ${stage ? styles.stage : ''} ${phoneView ? styles.phoneView : ''} ${overlay ? styles.transparent : ''} ${overlay && store.isHost.value ? styles.host : ''}`}>
    {stage && <ChatViewBar actions={actions} />}
    <ChatPanel lines={lines} active={chatOpen} overlay={overlay} idle={onStream && idle} wide={stage || phoneView} phone={phoneView} />
  </aside>
}
