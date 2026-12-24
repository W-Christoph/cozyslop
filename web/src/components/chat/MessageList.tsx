import { memo } from 'preact/compat'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'preact/hooks'
import type { ChatMessage } from '../../room/protocol'
import { avatarOf } from '../../room/people'
import { preferences, resolveTheme } from '../../app/state'
import { useRoomStore } from '../room/RoomContext'
import { userIdentity } from '../room/UserHoverName'
import { MessageGroup, type ChatLook, type MessageGroupProps } from './MessageGroup'
import { groupMessages, messageDay, messageTime } from './parseMessage'
import type { TemporaryLine } from './useChatEvents'
import styles from './MessageList.module.css'

// The lines at the start of a day, where this visit started and where the tab was last left
// (chat view only).
interface JoinedLine { joined: number } // time
interface AwayLine { away: number } // time
interface DayLine { day: number } // time of its first message

// Most of what happens in a room changes no message: only the groups that
// look different are drawn again. A message that changes is replaced.
const Group = memo(MessageGroup, (before: MessageGroupProps, after: MessageGroupProps) =>
  (Object.keys(after) as (keyof MessageGroupProps)[]).every((key) => before[key] === after[key]
    || (key === 'messages' && before.messages.length === after.messages.length && before.messages.every((message, i) => message === after.messages[i]))))

// The first of the list's entries that is in sight.
function firstInSight(content: HTMLElement, top: number): Element | undefined {
  const entries = content.children as HTMLCollectionOf<HTMLElement>
  let from = 0, to = entries.length
  while (from < to) {
    const middle = (from + to) >> 1
    if (entries[middle].offsetTop + entries[middle].offsetHeight > top) to = middle
    else from = middle + 1
  }
  return entries[from]
}

// A line between messages.
function line(entry: TemporaryLine | JoinedLine | AwayLine | DayLine) {
  if ('day' in entry) return <div class={styles.joined} key={`day:${messageDay(entry.day)}`} role="separator"><span>{messageDay(entry.day)}</span></div>
  if ('joined' in entry) return <div class={styles.joined} key="joined" role="separator"><span>You joined · {messageTime(entry.joined)}</span></div>
  if ('away' in entry) return <div class={`${styles.joined} ${styles.away}`} key="away" role="separator"><span>You tabbed out · {messageTime(entry.away)}</span></div>
  return <div data-chat-bubble class={styles.temporary} key={`temporary:${entry.id}`} title={messageTime(entry.time)}><div class={styles.hoverTime}>{messageTime(entry.time)}</div><span>{entry.body}</span></div>
}

// wide: the chat view's look (see ChatPanel), with a line where this visit
// started and one where the tab was last left (store.away).
export function MessageList({ lines, wide = false, phone = false, overlay = false, editing, onEdit, onMedia }: {
  lines: readonly TemporaryLine[]
  wide?: boolean
  phone?: boolean // a round button leads back to the newest
  overlay?: boolean // over the stream
  editing: number | null
  onEdit: (id: number) => void
  onMedia: (id: number) => void
}) {
  const store = useRoomStore()
  const chat = store.chat.value
  const viewport = useRef<HTMLDivElement>(null)
  const content = useRef<HTMLDivElement>(null)
  const following = useRef(true)
  const userScrollUntil = useRef(0)
  const [history, setHistory] = useState(false)
  const [unread, setUnread] = useState(0)
  // While scrolled up: the first entry in sight, and how far down it is.
  const anchor = useRef<{ entry: Element; top: number } | null>(null)
  const scrollToBottom = useCallback(() => {
    if (following.current && viewport.current) viewport.current.scrollTop = viewport.current.scrollHeight
  }, [])
  const jump = () => {
    following.current = true
    setHistory(false)
    setUnread(0)
    scrollToBottom()
  }
  useEffect(() => {
    const offs = [
      store.on('message', (message) => {
        if (message.author === store.selfKey.peek()) jump()
        else if (!following.current) setUnread((n) => n + 1)
      }),
      store.on('welcome', (missed) => { if (!following.current) setUnread((n) => n + missed) }),
    ]
    return () => offs.forEach((off) => off())
  }, [store])
  useLayoutEffect(scrollToBottom, [chat, lines, editing, scrollToBottom])
  useLayoutEffect(() => {
    const observer = new ResizeObserver(scrollToBottom)
    if (content.current) observer.observe(content.current)
    if (viewport.current) observer.observe(viewport.current)
    window.addEventListener('resize', scrollToBottom)
    return () => { observer.disconnect(); window.removeEventListener('resize', scrollToBottom) }
  }, [scrollToBottom])
  const { showLeaveJoinMsg, manualLoadMedia, chatMediaHeight, theme } = preferences.value
  const chatStyle = wide ? 'modern' : preferences.value.chatStyle
  const avatars = (wide || preferences.value.chatAvatars) && chatStyle !== 'compact'
  const surface = `${resolveTheme(theme)} ${overlay}`
  const look = useMemo<ChatLook>(() => ({ avatars, manualLoadMedia, mediaHeight: chatMediaHeight, surface }), [avatars, manualLoadMedia, chatMediaHeight, surface])
  // The chat view has other widths and sizes: what one was reading stays put.
  useLayoutEffect(() => {
    const at = anchor.current
    if (following.current || !at?.entry.isConnected || !viewport.current) return
    viewport.current.scrollTop += at.entry.getBoundingClientRect().top - viewport.current.getBoundingClientRect().top - at.top
  }, [wide, phone, chatStyle])
  const users = store.users.value
  const temporary = showLeaveJoinMsg ? lines : []
  const anchored = new Map<number | null, TemporaryLine[]>()
  for (const line of temporary) anchored.set(line.after, [...(anchored.get(line.after) ?? []), line])
  const entries: (ChatMessage[] | TemporaryLine | JoinedLine | AwayLine | DayLine)[] = []
  const joined = wide ? store.joined.value : null
  const away = wide ? store.away.value : null
  let run: ChatMessage[] = []
  const flush = () => {
    entries.push(...(chatStyle === 'compact' ? run.map((message) => [message]) : groupMessages(run)))
    run = []
  }
  entries.push(...(anchored.get(null) ?? []))
  if (joined && joined.after === null) entries.push({ joined: joined.time })
  if (away && away.after === null) entries.push({ away: away.time })
  let day = ''
  for (const message of chat) {
    if (wide && messageDay(message.time) !== day) {
      day = messageDay(message.time)
      flush()
      entries.push({ day: message.time })
    }
    run.push(message)
    const after = anchored.get(message.id)
    if (after?.length) { flush(); entries.push(...after) }
    if (joined?.after === message.id) { flush(); entries.push({ joined: joined.time }) }
    if (away?.after === message.id) { flush(); entries.push({ away: away.time }) }
  }
  flush()
  return <div class={styles.list} ref={viewport} tabIndex={0} role="region" aria-label="Chat messages"
    onWheel={() => { userScrollUntil.current = Date.now() + 1000 }}
    onPointerDown={() => { userScrollUntil.current = Date.now() + 60_000 }}
    onPointerUp={() => { userScrollUntil.current = Date.now() + 1000 }}
    onPointerCancel={() => { userScrollUntil.current = Date.now() + 1000 }}
    onTouchMove={() => { userScrollUntil.current = Date.now() + 1000 }}
    onKeyDown={(e) => { if (['ArrowUp', 'ArrowDown', 'PageUp', 'PageDown', 'Home', 'End', ' '].includes(e.key)) userScrollUntil.current = Date.now() + 1000 }}
    onScroll={(e) => {
      const el = e.currentTarget
      const stopped = el.scrollHeight - el.scrollTop - el.clientHeight > 30
      if (!stopped) { following.current = true; setHistory(false); setUnread(0) }
      else if (Date.now() < userScrollUntil.current) { following.current = false; setHistory(true) }
      const entry = following.current || !content.current ? undefined : firstInSight(content.current, el.scrollTop)
      anchor.current = entry ? { entry, top: entry.getBoundingClientRect().top - el.getBoundingClientRect().top } : null
    }}>
    <div ref={content} class={styles.content}>
      {entries.map((entry) => {
        if (!Array.isArray(entry)) return line(entry)
        const [first] = entry, author = users.get(first.author)
        return <Group key={`message:${first.id}`} messages={entry} look={look}
          avatarUrl={author ? avatarOf(author) : first.avatarUrl} username={first.anonymous ? userIdentity(first.author) : author && userIdentity(author)}
          editing={entry.some((message) => message.id === editing) ? editing : null} onEdit={onEdit} onMedia={onMedia} onLoad={scrollToBottom} />
      })}
    </div>
    {history && <button type="button" class={styles.badge} onClick={jump} aria-label={unread ? `${unread} new messages. Jump to bottom` : 'Jump to bottom'}>
      {phone ? <><img src="/svg/arrow-down.svg" alt="" />{unread > 0 && <span class={styles.count}>{unread > 99 ? '99+' : unread}</span>}</>
        : <><span class={styles.badgeLabel}>{unread ? `${unread} new messages` : wide ? 'Jump to newest' : 'Scroll Stopped'}</span><span class={styles.resume}>Jump to bottom</span></>}
    </button>}
  </div>
}
