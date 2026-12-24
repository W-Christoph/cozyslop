import type { ChatMessage } from '../../room/protocol'
import { useEffect, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { useRoomStore } from '../room/RoomContext'
import { ChatAvatar } from './ChatAvatar'
import { InlineMedia } from './InlineMedia'
import { MessageEditor } from './MessageEditor'
import { MessageText } from './MessageText'
import { messageTime } from './parseMessage'
import { applyNameColors } from './nameColor'
import { RoomTooltip } from '../room/RoomTooltip'
import styles from './MessageGroup.module.css'

// How the chat looks; the same object until something of it changes.
export interface ChatLook {
  avatars: boolean // beside the messages
  manualLoadMedia: boolean
  mediaHeight: number // of pictures and videos at most; 0 for any
  surface: string // what the names are on, and have to be readable on
}

export interface MessageGroupProps {
  messages: readonly ChatMessage[]
  look: ChatLook
  avatarUrl?: string
  username?: string // who the nickname belongs to
  editing: number | null
  onEdit: (id: number) => void
  onMedia: (id: number) => void
  onLoad: () => void
}

export function MessageGroup({ messages, look, avatarUrl, username, editing, onEdit, onMedia, onLoad }: MessageGroupProps) {
  const store = useRoomStore()
  const bubble = useRef<HTMLDivElement>(null)
  const [actions, setActions] = useState<number | null>(null)
  // Deleting takes a second click on the same button within three seconds.
  const [confirming, setConfirming] = useState<number | null>(null)
  useEffect(() => {
    if (confirming === null) return
    const timeout = window.setTimeout(() => setConfirming(null), 3000)
    return () => window.clearTimeout(timeout)
  }, [confirming])
  const activeMessage = useRef<HTMLElement | null>(null)
  useEffect(() => {
    if (actions === null) return
    const outside = (event: PointerEvent) => {
      // The preview a tapped picture opens is not "elsewhere".
      if ((event.target as Element).closest('[role="dialog"]')) return
      if (!activeMessage.current?.contains(event.target as Node)) setActions(null)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [actions])
  const shown = useRef(messages.length)
  useLayoutEffect(() => {
    // A new submessage must reveal the entire bubble again in fullscreen.
    const element = bubble.current
    if (!element || shown.current === messages.length) return
    shown.current = messages.length
    element.style.animationName = 'none'
    void element.offsetWidth
    element.style.removeProperty('animation-name')
  }, [messages.length])
  const first = messages[0]
  const own = first.author === store.selfKey.value
  const connected = store.server.value === 'connected'
  useLayoutEffect(() => applyNameColors(bubble.current), [first.nameColor, look.surface])
  return <div data-chat-bubble class={`${styles.message} ${look.avatars ? styles.withAvatar : ''}`} ref={bubble}>
    {look.avatars && <ChatAvatar class={styles.avatarSlot} nickname={first.nickname} color={first.nameColor}
      url={look.manualLoadMedia ? undefined : avatarUrl} />}
    <div data-chat-name class={styles.username} style={{ '--name-colour': first.nameColor }} title={username}>
      {first.nickname}
      {username && <div class={styles.realUsername}>{username}</div>}
      <span class={styles.timestamp}>{messageTime(first.time)}</span>
    </div>
    {messages.map((message, index) => message.deleted
      ? <div class={`${styles.subMessage} ${index === messages.length - 1 ? styles.last : ''}`} key={message.id}>
        {index > 0 && <div class={styles.hoverTime}>{messageTime(message.time)}</div>}
        <div class={styles.deleted}>deleted</div>
      </div>
      : editing === message.id
      // In a message's place: its size and indent, in every chat style.
      ? <div class={`${styles.subMessage} ${styles.editing}`} key={message.id}><MessageEditor message={message} /></div>
      : <div class={`${styles.subMessage} ${index === messages.length - 1 ? styles.last : ''} ${message.id > 0 && (own || store.rights.value.admin) ? styles.withActions : ''} ${actions === message.id ? styles.actionsShown : ''}`} key={message.id} onPointerUp={(event) => {
        if (event.pointerType !== 'touch' || message.id <= 0 || (!own && !store.rights.value.admin)) return
        // A picture or link still opens; the actions show as well, since such
        // a message may have nothing else to tap.
        if ((event.target as Element).closest(`input, textarea, .${styles.actions}`)) return
        activeMessage.current = event.currentTarget
        setActions(message.id)
      }} tabIndex={message.id > 0 && (own || store.rights.value.admin) ? 0 : undefined}>
        {message.id > 0 && (own || store.rights.value.admin) && <div class={styles.actions}>
          {own && message.type === 'text' && <RoomTooltip label="Edit"><button type="button" class={styles.action} aria-label="Edit message" onClick={() => onEdit(message.id)}><img src="/svg/edit.svg" alt="" /></button></RoomTooltip>}
          <RoomTooltip label={!connected ? 'Reconnecting…' : confirming === message.id ? 'Click again to delete' : 'Delete'}><button type="button" disabled={!connected} class={`${styles.action} ${styles.delete} ${confirming === message.id ? styles.confirm : ''}`} aria-label="Delete message"
            onClick={() => { if (confirming === message.id) { setConfirming(null); store.deleteChat(message.id) } else setConfirming(message.id) }}>
            {confirming === message.id ? 'Delete?' : <img src="/svg/trash.svg" alt="" />}
          </button></RoomTooltip>
        </div>}
        {index > 0 && <div class={styles.hoverTime}>{messageTime(message.time)}</div>}
        {message.type === 'image' || message.type === 'video'
          ? <InlineMedia media={{ type: message.type, url: message.mediaUrl ?? '' }} manual={look.manualLoadMedia} limit={look.mediaHeight} onOpen={() => onMedia(message.id)} onLoad={onLoad} />
          : message.type === 'whisper' ? <div class={styles.whisper}>{message.body}</div> : <MessageText body={message.body} />}
        {message.edited && <span class={styles.edited}> (edited)</span>}
      </div>)}
  </div>
}
