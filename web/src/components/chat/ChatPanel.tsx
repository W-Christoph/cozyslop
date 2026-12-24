import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { preferences } from '../../app/state'
import { useRoomStore } from '../room/RoomContext'
import { WatchPanel } from '../room/WatchPanel'
import { ChatInput } from './ChatInput'
import { MediaModal } from './MediaModal'
import { MessageList } from './MessageList'
import type { TemporaryLine } from './useChatEvents'
import styles from './ChatPanel.module.css'

// lines: join and leave lines (useChatEvents).
// overlay: the chat lies over the stream, see-through.
// idle: in fullscreen, the pointer has rested and the toolbar is hidden.
// wide: chat has the stream's place (chat view). It then has the look of a
// chat app whatever the chat style: pictures, names and times, no bubbles.
// phone: the chat view on a phone, where the chat is the whole screen.
export function ChatPanel({ lines = [], active = true, overlay = false, idle = false, wide = false, phone = false }: { lines?: readonly TemporaryLine[]; active?: boolean; overlay?: boolean; idle?: boolean; wide?: boolean; phone?: boolean }) {
  const store = useRoomStore()
  const editing = store.editing.value
  const [media, setMedia] = useState<number | null>(null)
  const input = useRef<HTMLTextAreaElement>(null)
  const chat = store.chat.value
  const mediaMessage = chat.find((m) => m.id === media && !m.deleted && m.mediaUrl && (m.type === 'image' || m.type === 'video'))
  useEffect(() => {
    if (editing !== null && !chat.some((m) => m.id === editing && !m.deleted)) store.cancelEdit()
  }, [chat, editing, store])
  useEffect(() => {
    if (media !== null && !mediaMessage) setMedia(null)
  }, [media, mediaMessage])
  useEffect(() => {
    if (!active) { store.setTyping(false); store.cancelEdit(); setMedia(null) }
  }, [active, store])
  // After an edit one writes on in the text box, unless one went elsewhere
  // while it was saved.
  const edited = useRef(editing)
  useLayoutEffect(() => {
    if (edited.current !== null && editing === null && active && (document.activeElement ?? document.body) === document.body) input.current?.focus()
    edited.current = editing
  }, [editing, active])
  const startEdit = useCallback((id: number) => store.startEdit(id), [store])
  const { chatScale } = preferences.value
  const chatStyle = wide ? 'modern' : preferences.value.chatStyle
  return <div hidden={!active} class={`${styles.chat} ${overlay ? styles.transparent : ''} ${overlay && idle ? styles.idle : ''}`}
    data-chat-style={chatStyle} data-chat-wide={wide || undefined} data-chat-phone={phone || undefined} data-chat-overlay={overlay || undefined} style={chatScale && chatScale !== 100 ? { fontSize: `${chatScale}%` } : undefined}>
    <WatchPanel bar={!overlay} />
    <MessageList lines={lines} wide={wide} phone={phone} overlay={overlay} editing={editing} onEdit={startEdit} onMedia={setMedia} />
    <ChatInput inputRef={input} onEdit={startEdit} wide={wide} phone={phone} />
    {mediaMessage && <MediaModal message={mediaMessage} onClose={() => setMedia(null)} />}
  </div>
}
