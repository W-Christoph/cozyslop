import { useLayoutEffect, useRef } from 'preact/hooks'
import { useRoomStore } from '../room/RoomContext'
import type { ChatMessage } from '../../room/protocol'
import { MentionPopup } from './MentionPopup'
import { useMentionSuggestions } from './useMentionSuggestions'
import styles from './MessageEditor.module.css'

// The message being edited (store.chatEdit), in its place in the chat.
export function MessageEditor({ message }: { message: ChatMessage }) {
  const store = useRoomStore()
  const edit = store.chatEdit.value
  const text = edit?.body ?? message.body
  const connected = store.server.value === 'connected'
  const input = useRef<HTMLTextAreaElement>(null)
  const mentions = useMentionSuggestions(input, text, (value) => store.writeEdit(value))
  useLayoutEffect(() => {
    // Drawn anew halfway (another chat style), it takes the focus from nowhere else.
    const started = text === message.body || document.activeElement === document.body
    if (started && !document.querySelector('[role="dialog"]')) input.current?.focus()
  }, [])
  useLayoutEffect(() => {
    if (!input.current) return
    input.current.style.height = '0px'
    input.current.style.height = `${input.current.scrollHeight}px`
  }, [text])
  const save = () => { mentions.close(); store.saveEdit() }
  const cancel = () => store.cancelEdit()
  return <div class={styles.editor}>
    <div class={styles.wrapper}>
      <textarea {...mentions.inputProps} ref={input} aria-label="Edit message" value={text} readOnly={edit?.saving} maxlength={store.self.value?.anonymous ? 250 : undefined}
        onBlur={mentions.close}
        onInput={(e) => { store.writeEdit(e.currentTarget.value); mentions.syncCaret() }}
        onKeyDown={(e) => {
          if (e.isComposing) return
          if (mentions.onKeyDown(e)) return
          if (e.key === 'Enter' && !e.shiftKey) { e.preventDefault(); save() }
          else if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); cancel() }
        }} />
    </div>
    <MentionPopup suggestions={mentions} />
    <p class={styles.hint}>Esc to <button type="button" onClick={cancel}>cancel</button>, {connected
      ? <>Enter to <button type="button" disabled={edit?.saving} onClick={save}>send</button></> : 'reconnecting…'}</p>
    {edit?.error && <p class={styles.hint} role="alert">{edit.error}</p>}
  </div>
}
