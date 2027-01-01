import { useState } from 'preact/hooks'
import type { RoomVpn } from '../../room/protocol'
import { vpnLabel } from '../../room/vpn'
import { Modal } from '../Modal'
import { Badge } from '../ui/Badge'
import { Input } from '../ui/Field'
import { Notice } from '../ui/Notice'
import { useRoomStore } from './RoomContext'
import styles from './VpnWindow.module.css'

const FILTER_FROM = 9 // that many VPNs and there is a field to search them

function State({ state }: { state: RoomVpn['state'] }) {
  return state === 'up' ? <Badge tone="success">Connected</Badge>
    : state === 'down' ? <Badge tone="danger">Not connected</Badge>
    : <Badge>Connecting…</Badge>
}

// Which VPN the room's browsing goes through, or none. For people with the
// remote right; admins save the VPNs (Admin › VPN).
export function VpnWindow({ onClose }: { onClose: () => void }) {
  const store = useRoomStore()
  const [filter, setFilter] = useState('')
  const vpn = store.vpn.value
  const pending = store.vpnPending.value
  if (!vpn) return null
  const chosen = pending ?? vpn.id
  const wanted = filter.trim().toLowerCase()
  const rows = vpn.choices.map((choice) => ({ id: choice.id, ...vpnLabel(choice) }))
    .filter((row) => `${row.label} ${row.note}`.toLowerCase().includes(wanted))
    .sort((a, b) => a.label.localeCompare(b.label) || a.note.localeCompare(b.note, undefined, { numeric: true }))
  const all = wanted ? rows : [{ id: 0, label: 'No VPN', note: '' }, ...rows]
  return <Modal title="VPN" size="sm" sheet onClose={onClose}>
    <p class={styles.about}>Websites in the room see the VPN’s country. Switching interrupts what is playing.</p>
    {store.vpnError.value && <Notice tone="error" compact>{store.vpnError.value}</Notice>}
    {vpn.choices.length >= FILTER_FROM && <Input class={styles.filter} type="search" placeholder="Search" aria-label="Search VPNs" value={filter}
      onInput={(e) => setFilter(e.currentTarget.value)} />}
    <div class={styles.list} role="radiogroup" aria-label="VPN">
      {all.map(({ id, label, note }) => <label key={id} data-focus-ring class={`${styles.row} ${id === chosen ? styles.chosen : ''}`}>
        <input data-focus-proxy type="radio" name="vpn" checked={id === chosen} disabled={pending !== null} onChange={() => store.switchVpn(id)} />
        <span class={styles.dot} />
        <span class={styles.name}>{label}{note && <span class={styles.note}>{note}</span>}</span>
        {id === chosen && id !== 0 && <State state={pending !== null ? 'connecting' : vpn.state} />}
      </label>)}
      {all.length === 0 && <p class={styles.none}>No VPN matches.</p>}
    </div>
  </Modal>
}
