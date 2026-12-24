import type { ComponentChildren } from 'preact'
import { preferences } from '../../app/state'
import type { RoomStore } from '../../room/store'
import { useRoomStore } from './RoomContext'
import styles from './ChatViewBar.module.css'

function Action({ icon, label, title, primary = false, onClick, children }: { icon: string; label: string; title?: string; primary?: boolean; onClick: () => void; children: ComponentChildren }) {
  return <button type="button" class={`${styles.action} ${primary ? styles.primary : ''}`} aria-label={label} title={title} onClick={onClick}>
    <img src={`/svg/${icon}.svg`} alt="" /><span class={styles.label}>{children}</span>
  </button>
}

// The ways on from the chat view. Paused: listen (sound only for now, the
// chat stays in front) or watch. Listening: stop, or watch. With the setting
// Sound only the stream has no picture anyway: just play and pause. A browser
// that plays nothing before a click gets one for the sound.
// corner: in the room page's grid, beside the toolbar under the chat
// (wide screens); otherwise in the bar.
export function ChatViewActions({ corner = false }: { corner?: boolean }) {
  const store = useRoomStore()
  const paused = store.paused.value
  const soundOnly = preferences.value.audioOnly
  const sound = <Action icon="volume-up" label="Play the sound" primary={soundOnly} onClick={() => store.screen?.play()}>{soundOnly ? 'Play the sound' : 'Play sound'}</Action>
  const actions = store.desktopOffline.value ? null : soundOnly
    ? paused
      ? <Action icon="play_button" label="Play" primary onClick={() => store.watch()}>Play</Action>
      : store.blocked.value ? sound : <Action icon="pause_button" label="Pause" onClick={() => store.pause()}>Pause</Action>
    : <>
      {paused
        ? <Action icon="volume-up" label="Listen: sound only" title="Only the sound, the chat stays in front" onClick={() => store.listen()}>Listen</Action>
        : store.blocked.value ? sound : <Action icon="pause_button" label="Stop listening" onClick={() => store.pause()}>Stop</Action>}
      <Action icon="play_button" label="Watch the stream" primary onClick={() => store.watch()}>Watch</Action>
    </>
  // The corner keeps its background without buttons (desktop offline).
  if (corner) return <div class={styles.corner}><div class={styles.actions}>{actions}</div></div>
  return actions && <div class={styles.actions}>{actions}</div>
}

// Why there is no picture, and what is on the desktop.
export function chatViewText(store: RoomStore) {
  const offline = store.desktopOffline.value
  const paused = store.paused.value
  const soundOnly = preferences.value.audioOnly
  const blocked = store.blocked.value
  const title = store.windowTitle.value
  const heading = offline ? 'The room’s desktop is offline' : paused ? 'Stream paused' : blocked ? 'No sound yet' : soundOnly ? 'Sound only' : 'Listening'
  const detail = offline ? 'It comes back by itself. Chat still works.'
    : blocked ? 'Your browser waits for a click before it plays the sound.'
    : title || (soundOnly ? 'The picture is off in Settings › Stream.' : paused ? 'No video or sound until you listen or watch.' : 'The sound plays; the picture is off.')
  return { heading, detail }
}

// The top of the chat view on wide screens (phones: PhoneChatBar), with the
// ways on (ChatViewActions) unless the room page has them in its corner.
export function ChatViewBar({ actions = true }: { actions?: boolean }) {
  const store = useRoomStore()
  const offline = store.desktopOffline.value
  const paused = store.paused.value
  const { heading, detail } = chatViewText(store)
  return (
    <header class={styles.bar}>
      {offline ? <img class={styles.cat} src="/svg/loading-cozy.svg" alt="" />
        : <img class={styles.icon} src={paused ? '/svg/paused.svg' : '/svg/volume-up.svg'} alt="" />}
      <div class={styles.text} role="status">
        <strong class={styles.title}>{heading}</strong>
        <span class={styles.detail} title={detail}>{detail}</span>
      </div>
      {actions && <ChatViewActions />}
    </header>
  )
}
