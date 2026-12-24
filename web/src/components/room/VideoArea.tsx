import { useRef } from 'preact/hooks'
import { MobileRemoteControls } from './MobileRemoteControls'
import { RemoteScreen } from './RemoteScreen'
import { SubtitleCover } from './SubtitleCover'
import { useDesktopDrop } from './DesktopUpload'
import { useRoomStore } from './RoomContext'
import styles from './VideoArea.module.css'

// Match CozyCast's device test, including tablet browsers. An iPad calls
// itself a Mac, which has no touch screen.
const mobile = /Android|webOS|iPhone|iPad|iPod|BlackBerry|IEMobile|Opera Mini/i.test(navigator.userAgent)
  || (/Macintosh/.test(navigator.userAgent) && navigator.maxTouchPoints > 1)

// hidden: chat has the stream's place (chat view); the screen stays mounted.
export function VideoArea({ hidden = false, disconnected }: { hidden?: boolean; disconnected: boolean }) {
  const store = useRoomStore()
  const drop = useDesktopDrop()
  const pointer = useRef({ x: store.neko.screen.width / 2, y: store.neko.screen.height / 2 })
  const video = useRef<HTMLVideoElement>(null)
  const blocked = store.blocked.value
  const paused = store.paused.value
  const restarting = store.restarting.value
  const loading = restarting !== null || store.server.value !== 'connected' || store.video.value !== 'connected'
  const offline = store.desktopOffline.value
  const title = disconnected ? 'Connection lost' : restarting !== null ? `${restarting} restarted the room`
    : store.server.value !== 'connected' ? 'Connecting to server…'
    : offline ? 'The room’s desktop is offline' : 'Connecting to the desktop…'
  const detail = store.error.value ?? (disconnected || restarting !== null ? 'Reconnecting…'
    : offline ? 'It reconnects by itself when it is back. Chat still works.' : '')
  return (
    <div hidden={hidden} class={styles.area}>
      <main class={styles.screen} aria-label="Room screen" {...drop}>
        <RemoteScreen mobile={mobile} pointer={pointer} video={video} />
        <SubtitleCover video={video} />
        {paused && <span class={styles.status} role="status">Paused</span>}
        {!disconnected && (paused || blocked) ? (
          <button class={styles.play} aria-label={blocked ? 'Play stream' : 'Resume stream'} onClick={() => { if (paused) store.watch(); else store.screen?.play() }}>
            <img src="/svg/initial_play_button.svg" alt="" />
          </button>
        ) : loading ? (
          <div class={`${styles.state} ${disconnected ? styles.disconnected : ''}`} role="status">
            <img src="/svg/loading-cozy.svg" alt="" />
            <span class={styles.title}>{title}</span>
            {detail && <span class={styles.detail}>{detail}</span>}
          </div>
        ) : store.audioOnly.value ? (
          <div class={`${styles.state} ${styles.audio}`} role="status">
            <img src="/svg/volume-up.svg" alt="" />
            <span class={styles.title}>Sound only</span>
            <span class={styles.detail}>{store.listening.value ? 'Press Play to watch.' : 'The picture is off. Turn it back on in Settings › Stream.'}</span>
          </div>
        ) : null}
      </main>
      {mobile && store.isHost.value && <MobileRemoteControls pointer={pointer} />}
    </div>
  )
}
