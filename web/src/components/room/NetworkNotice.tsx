import { useEffect } from 'preact/hooks'
import { preferences, updatePreferences } from '../../app/state'
import type { NetworkNotice as Notice } from '../../room/network'
import { Icon } from '../ui/Icon'
import { useRoomStore } from './RoomContext'
import styles from './NetworkNotice.module.css'

const SHOWN_MS = 5_000
const SHOWN_WITH_BUTTON_MS = 10_000

function text(notice: Notice) {
  switch (notice.kind) {
    case 'tcp': return 'Switched to TCP'
    case 'buffer': return `Delay adjusted: ${notice.milliseconds / 1000} s`
    case 'slow': return 'Weak connection'
  }
}

// A line in the corner of the stream about what room/network.ts just changed
// because of a bad network. Settings › Stream has the details and the way
// back.
export function NetworkNotice() {
  const { network, paused } = useRoomStore()
  const notice = network.notice.value
  const stopped = paused.value
  const button = notice?.kind === 'slow' && !preferences.value.audioOnly
  const shown = button ? SHOWN_WITH_BUTTON_MS : SHOWN_MS
  const close = () => { network.notice.value = null }
  useEffect(() => {
    if (!notice) return
    // Without a stream there is nothing to say, and "Paused" is in the corner.
    if (stopped) return close()
    const timer = window.setTimeout(() => { if (network.notice.peek() === notice) close() }, shown)
    return () => window.clearTimeout(timer)
  }, [network, notice, stopped, shown])
  return (
    <div role="status" class={styles.corner}>
      {notice && !stopped && <div class={styles.notice} key={text(notice)} style={{ '--shown': `${shown}ms` }}>
        <Icon name="activity" size={15} class={styles.icon} />
        {text(notice)}
        {button && <>
          <button type="button" class={styles.action} onClick={() => { updatePreferences({ audioOnly: true }); close() }}>Sound only</button>
          <button type="button" class={styles.close} aria-label="Close" onClick={close}><Icon name="x" size={13} /></button>
        </>}
      </div>}
    </div>
  )
}
