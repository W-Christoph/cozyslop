import { useMemo } from 'preact/hooks'
import { pingName } from '../../room/people'
import { useRoomStore } from '../room/RoomContext'
import { parseMessage } from './parseMessage'
import styles from './MessageText.module.css'

export function MessageText({ body }: { body: string }) {
  const store = useRoomStore()
  const parts = useMemo(() => parseMessage(body), [body])
  // Who is in the room matters only to a message that mentions someone.
  const pings = parts.some((part) => part.type === 'ping')
  const ownName = pings ? pingName(store.self.value?.nickname ?? '') : ''
  const names = pings ? store.mentionNames.value : null
  return <span class={styles.text}>{parts.map((part, i) => {
    if (part.type === 'url') return <a key={i} class={styles.link} href={part.href} target="_blank" rel="noopener noreferrer">{part.text}</a>
    const className = part.type === 'ping'
      ? part.target === ownName ? styles.ping : names?.has(part.target) ? styles.otherPing : ''
      : ''
    return <span key={i} class={className} data-chat-ping={className === styles.ping || undefined}>{part.text.split('\n').map((line, j) => <span key={j}>{j > 0 && <br />}{line}</span>)}</span>
  })}</span>
}
