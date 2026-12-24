import type { ChatMessage } from '../room/protocol'
import { RoomContext } from '../components/room/RoomContext'
import { MessageGroup } from '../components/chat/MessageGroup'
import { fakeRoom, Variants, type Scene } from './scene'
import styles from './Snapshots.module.css'

// The chat: a message being edited, in each look of the chat, at the
// chat's text sizes, and in the chat view (the stream paused).

const now = Date.now()
const message = (id: number, body: string, author = 'u:1', nickname = 'Me', nameColor = '#7cf'): ChatMessage => ({
  id, author, nickname, nameColor, anonymous: false, type: 'text', body, edited: false, time: now - (10 - id) * 60000,
})
const mika = [message(1, 'are we starting the next one?', 'u:2', 'Mika', '#fc7')]
const mine = [message(2, 'yes, after this one'), message(3, 'getting snacks first')]
const room = fakeRoom({ selfKey: 'u:1', self: { key: 'u:1', anonymous: false }, users: new Map(), rights: { admin: false }, server: 'connected', chatEdit: null })

// The chat with my first message, or my second, being edited.
function Chat({ editing, style = 'classic', scale = 100, wide = false }: { editing: number; style?: string; scale?: number; wide?: boolean }) {
  return (
    <RoomContext.Provider value={room}>
      <div class={styles.chat} data-chat-style={wide ? 'modern' : style} data-chat-wide={wide || undefined} style={{ fontSize: `${scale}%`, padding: wide ? 0 : '0 10px' }}>
        {[mika, mine].map((messages) => (
          <MessageGroup key={messages[0].id} messages={messages} look={{ avatars: wide, manualLoadMedia: false, mediaHeight: 0, surface: '' }} editing={editing} onEdit={() => {}} onMedia={() => {}} onLoad={() => {}} />
        ))}
      </div>
    </RoomContext.Provider>
  )
}

export const chatScenes: Scene[] = [
  {
    name: 'chat-edit',
    about: 'A message being edited: as large as the chat’s text, where the message was.',
    width: 1100,
    surface: 'room',
    render: () => (
      <Variants columns={3} items={[
        ['Classic, first message', <Chat editing={2} />],
        ['Classic, second message', <Chat editing={3} />],
        ['Classic at 140%', <Chat editing={3} scale={140} />],
        ['Modern', <Chat editing={2} style="modern" />],
        ['Compact', <Chat editing={2} style="compact" />],
        ['Modern at 70%', <Chat editing={3} style="modern" scale={70} />],
      ]} />
    ),
  },
  {
    name: 'chat-edit-view',
    about: 'A message being edited in the chat view, while the stream is paused: in line with the other messages, beside the picture.',
    width: 900,
    surface: 'room',
    render: () => (
      <Variants columns={1} items={[
        ['First message of a group', <Chat editing={2} wide />],
        ['At 140%', <Chat editing={3} wide scale={140} />],
      ]} />
    ),
  },
]
