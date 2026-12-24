import { useEffect } from 'preact/hooks'
import { preferences, settingsOpen, updatePreferences } from '../../app/state'
import type { NetworkNotice as Notice } from '../../room/network'
import { Icon } from '../ui/Icon'
import { useRoomStore } from './RoomContext'
import styles from './NetworkNotice.module.css'

const SHOWN_MS = 15_000

function text(notice: Notice, soundOnly: boolean): [title: string, detail: string] {
  switch (notice.kind) {
    case 'tcp': return ['Switched to TCP', 'Your network keeps losing data. TCP sends it again; the stream runs a moment behind.']
    case 'buffer': return [`Buffering ${notice.milliseconds / 1000} s`, 'The stream was stuttering. It now runs a little behind live.']
    case 'no-tcp': return ['TCP is blocked', 'Your network does not let it through. The stream is back on the usual connection.']
    case 'slow': return ['Your network can’t keep up', (notice.tcp ? 'TCP helps, but the stream still stutters.' : 'TCP did not help, so the stream is back on the usual connection.') + (soundOnly ? '' : ' Sound only needs far less data.')]
  }
}

// Says what room/network.ts just changed because of a bad network, with a
// way back. Settings › Stream shows the same for as long as it lasts.
export function NetworkNotice() {
  const { network } = useRoomStore()
  const notice = network.notice.value
  const { audioOnly } = preferences.value
  const close = () => { network.notice.value = null }
  useEffect(() => {
    if (!notice) return
    const timer = window.setTimeout(() => { if (network.notice.peek() === notice) close() }, SHOWN_MS)
    return () => window.clearTimeout(timer)
  }, [network, notice])
  const [title, detail] = notice ? text(notice, audioOnly) : []
  const changed = notice?.kind === 'tcp' || notice?.kind === 'buffer'
  return (
    <div class={styles.place} role="status">
      {notice && <div class={styles.notice} key={title}>
        <Icon name="activity" class={styles.icon} />
        <div class={styles.text}>
          <div class={styles.title}>{title}</div>
          <div class={styles.detail}>{detail}</div>
        </div>
        <div class={styles.actions}>
          {changed && <button type="button" onClick={() => network.undo()}>Undo</button>}
          {notice.kind === 'slow' && !audioOnly && <button type="button" onClick={() => { updatePreferences({ audioOnly: true }); close() }}>Sound only</button>}
          <button type="button" onClick={() => { settingsOpen.value = 'stream'; close() }}>Settings</button>
        </div>
        <button type="button" class={styles.close} aria-label="Close" onClick={close}><Icon name="x" size={16} /></button>
      </div>}
    </div>
  )
}
