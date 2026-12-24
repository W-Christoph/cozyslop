import type { RoomStore } from '../../room/store'
import { Button } from '../Button'
import { SettingRow } from '../ui/Section'

// How the joined room's stream arrives at the moment, and a way back from
// what was changed on its own (room/network.ts).
export function ConnectionNow({ room: { network, video } }: { room: RoomStore }) {
  const now = network.now.value, buffer = network.buffer.value
  const automatic = network.tcp.value || buffer !== null
  const parts = now ? [
    now.udp === null ? '' : now.udp ? 'Over UDP, the usual way.' : network.tcp.value ? 'Over TCP, because data got lost.' : 'Over TCP.',
    now.udp === false ? '' : now.loss < 0.005 ? 'No data gets lost.' : `${Math.round(now.loss * 100)}% of the data gets lost.`,
    buffer === null ? '' : `Buffering ${buffer / 1000} s, because the network is unsteady.`,
  ] : video.value === 'connected' ? [] : ['The stream is not running.']
  return (
    <SettingRow name="connectionNow" title="Right now" description={parts.filter(Boolean).join(' ') || 'Measuring…'}>
      {automatic && <Button onClick={() => network.undo()}>Undo</Button>}
    </SettingRow>
  )
}
