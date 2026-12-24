import { useLayoutEffect, useState } from 'preact/hooks'
import { useRoomStore } from './RoomContext'

// Messages of others since the chat was closed.
export function useUnreadChat(chatOpen: boolean) {
  const store = useRoomStore()
  const [unread, setUnread] = useState(0)
  useLayoutEffect(() => {
    setUnread(0)
    if (chatOpen) return
    const add = (count: number) => setUnread((value) => value + count)
    const offs = [
      store.on('message', (message) => { if (message.author !== store.selfKey.peek()) add(1) }),
      store.on('welcome', add),
    ]
    return () => offs.forEach((off) => off())
  }, [store, chatOpen])
  return chatOpen ? 0 : unread
}
