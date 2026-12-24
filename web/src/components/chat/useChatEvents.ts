import { useEffect, useState } from 'preact/hooks'
import { preferences } from '../../app/state'
import type { RoomStore } from '../../room/store'
import { pingCount } from './parseMessage'

export interface TemporaryLine {
  id: number
  after: number | null
  time: number
  body: string
}

// The sounds of new messages, and the lines about who joined and left; a new
// welcome clears those.
export function useChatEvents(store: RoomStore): readonly TemporaryLine[] {
  const [lines, setLines] = useState<readonly TemporaryLine[]>([])
  useEffect(() => {
    let sequence = 0
    const timers = new Set<number>()
    const play = () => { void new Audio('/audio/pop.wav').play().catch(() => {}) }
    const line = (body: string) => {
      if (!preferences.peek().showLeaveJoinMsg) return
      const next = { id: ++sequence, after: store.chat.peek().at(-1)?.id ?? null, time: Date.now(), body }
      setLines((old) => [...old, next])
    }
    const offs = [
      store.on('welcome', () => setLines([])),
      store.on('message', (message) => {
        const self = store.self.peek()
        if (!self || message.author === self.key) return
        const pings = message.type === 'text' ? pingCount(message.body, self.nickname) : 0
        if (pings) {
          play()
          for (let i = 1; i < pings; i++) {
            const timer = window.setTimeout(() => { timers.delete(timer); play() }, i * 50)
            timers.add(timer)
          }
        } else if (document.hidden && !preferences.peek().muteChatNotification) play()
      }),
      store.on('joined', (user) => { if (!user.anonymous) line(`${user.nickname} joined`) }),
      store.on('left', (user) => { if (!user.anonymous) line(`${user.nickname} left`) }),
    ]
    return () => { offs.forEach((off) => off()); timers.forEach(window.clearTimeout) }
  }, [store])
  return lines
}
