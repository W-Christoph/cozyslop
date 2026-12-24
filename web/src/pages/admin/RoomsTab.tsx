import { useEffect, useRef, useState } from 'preact/hooks'
import { adminRooms, errorText, type AdminRoom } from '../../api'
import { Button } from '../../components/Button'
import { AdminTable } from '../../components/admin/AdminTable'
import { PairingRequests } from '../../components/admin/PairingRequests'
import { RoomModal, type RoomAction } from '../../components/admin/RoomModal'
import { Badge } from '../../components/ui/Badge'
import { EmptyState } from '../../components/ui/EmptyState'
import { Notice } from '../../components/ui/Notice'
import { Section } from '../../components/ui/Section'
import { Spinner } from '../../components/ui/Spinner'
import styles from './RoomsTab.module.css'

const REFRESH_MS = 10_000
const SOURCES = { configured: 'Configured', registered: 'Registered', paired: 'Paired' } as const

function Connection({ room }: { room: AdminRoom }) {
  if (room.container === 'stopped') return <Badge>Stopped</Badge>
  if (room.connected && room.hibernating) return <Badge title="Nobody is in the room: the programs on its desktop are paused until someone joins.">Hibernating</Badge>
  if (room.connected) return <Badge tone="success">Online</Badge>
  if (!room.offlineSince) return <Badge>Connecting</Badge>
  return <>
    <Badge tone="warning">Offline</Badge>{' '}
    <span class={styles.note}>since {new Date(room.offlineSince).toLocaleString()}</span>
  </>
}

export function RoomsTab() {
  const [rooms, setRooms] = useState<AdminRoom[]>([]),
    [error, setError] = useState(''),
    [loadError, setLoadError] = useState(''),
    [message, setMessage] = useState(''),
    [loading, setLoading] = useState(true),
    [refresh, setRefresh] = useState(0),
    [starting, setStarting] = useState<string | null>(null),
    [action, setAction] = useState<RoomAction | null>(null)
  // Counts what the list was given: changes made here, and newer lists. An
  // answer asked for before one of them may be older: it is asked for again.
  const changes = useRef(0)
  async function current() {
    for (;;) {
      const at = changes.current, list = await adminRooms.list()
      if (at === changes.current) { changes.current++; return list }
    }
  }
  function change(next: (list: AdminRoom[]) => AdminRoom[]) {
    changes.current++
    setRooms(next)
  }
  const put = (room: AdminRoom) =>
    change((list) => [...list.filter((r) => r.name !== room.name), room].sort((a, b) => a.name.localeCompare(b.name)))
  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    setLoadError('')
    setMessage('')
    void current().then((list) => {
      if (active) setRooms(list)
    }).catch((e) => {
      if (active) setLoadError(errorText(e))
    }).finally(() => {
      if (active) setLoading(false)
    })
    return () => { active = false }
  }, [refresh])
  // Keep connection states current without the loading spinner.
  useEffect(() => {
    let active = true
    const timer = window.setInterval(() => {
      void current().then((list) => {
        if (active) { setRooms(list); setLoadError('') }
      }).catch((e) => {
        if (active) setLoadError(errorText(e))
      })
    }, REFRESH_MS)
    return () => { active = false; window.clearInterval(timer) }
  }, [])
  function saved(room: AdminRoom) {
    put(room)
    setMessage(`${room.name} ${action?.mode === 'add' ? 'added' : action?.mode === 'stop' ? 'stopped' : 'updated'}.`)
  }
  async function start(room: AdminRoom) {
    if (starting) return
    setStarting(room.name)
    setError('')
    setMessage('')
    try {
      const updated = await adminRooms.start(room.name)
      change((list) => list.map((r) => r.name === updated.name ? updated : r))
      setMessage(`${room.name} is starting. It shows as Online once its desktop is up.`)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setStarting(null)
    }
  }
  return (
    <Section title="Rooms" description="Manage room connections. Computers that run a room elsewhere ask to be paired and appear under Requests."
      actions={<>
        <Button icon="refresh" disabled={loading} onClick={() => setRefresh((value) => value + 1)}>Refresh</Button>
        <Button variant="primary" icon="plus" disabled={loading} onClick={() => setAction({ mode: 'add' })}>Add room</Button>
      </>}>
      <PairingRequests rooms={rooms} onAccepted={(room) => {
        put(room)
        setMessage(`${room.name} accepted. It shows as Online once its computer has connected.`)
      }} />
      {loading && <Spinner label="Loading rooms…" />}
      {(error || loadError) && <Notice tone="error">{error || loadError}</Notice>}
      {message && <Notice tone="success">{message}</Notice>}
      {!loading && !loadError && rooms.length === 0 && <EmptyState icon="monitor" title="No rooms">Add a room to connect a neko container.</EmptyState>}
      {!loading && rooms.length > 0 && <AdminTable headings={['Room', 'Source', 'Connection', 'People', 'Actions']}>
        {rooms.map((room) => <tr key={room.name}>
          <td><a class={styles.name} href={`/room/${encodeURIComponent(room.name)}`}>{room.name}</a></td>
          <td data-label="Source"><Badge>{SOURCES[room.source]}</Badge></td>
          <td data-label="Connection"><Connection room={room} /></td>
          <td data-label="People">{room.userCount}</td>
          <td><div class={styles.actions}>
            {room.container === 'stopped' && <Button size="sm" variant="ghost" disabled={starting !== null}
              onClick={() => start(room)} aria-label={`Start ${room.name}`}>Start</Button>}
            {room.container === 'running' && <Button size="sm" variant="danger-ghost"
              onClick={() => setAction({ mode: 'stop', room })} aria-label={`Stop ${room.name}`}>Stop</Button>}
            {room.source === 'configured' ? <span class={styles.note}>Defined in <code>COZYCAST_ROOMS</code>.</span> : <>
              {room.source === 'registered' && <>
                <Button size="sm" variant="ghost" onClick={() => setAction({ mode: 'address', room })} aria-label={`Change address of ${room.name}`}>Change address</Button>
                <Button size="sm" variant="ghost" onClick={() => setAction({ mode: 'token', room })} aria-label={`New token for ${room.name}`}>New token</Button>
              </>}
              <Button size="sm" variant="danger-ghost" onClick={() => setAction({ mode: 'remove', room })} aria-label={`Remove ${room.name}`}>Remove</Button>
            </>}
          </div></td>
        </tr>)}
      </AdminTable>}
      {action && <RoomModal key={`${action.mode}:${action.mode === 'add' ? '' : action.room.name}`} action={action}
        onClose={() => setAction(null)} onSaved={saved} onRemoved={(name) => {
          change((list) => list.filter((room) => room.name !== name))
          setMessage(`${name} removed.`)
        }} />}
    </Section>
  )
}
