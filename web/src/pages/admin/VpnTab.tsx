import { useEffect, useRef, useState } from 'preact/hooks'
import { adminVpns, errorText, type AdminVpn, type VpnFile } from '../../api'
import { AdminTable } from '../../components/admin/AdminTable'
import { VpnModal, type VpnAction } from '../../components/admin/VpnModal'
import { Button } from '../../components/Button'
import { Badge } from '../../components/ui/Badge'
import { Icon } from '../../components/ui/Icon'
import { Notice } from '../../components/ui/Notice'
import { Section } from '../../components/ui/Section'
import { Spinner } from '../../components/ui/Spinner'
import { countryName } from '../../room/vpn'
import styles from './VpnTab.module.css'

const REFRESH_MS = 5_000
// Up to this many added at once are tested right away, for their countries.
const TEST_ADDED = 10

const isZip = (file: File) => /\.zip$/i.test(file.name)
const configName = (file: File) => file.name.replace(/\.(conf|txt)$/i, '')

// The WireGuard configs rooms can be switched between.
export function VpnTab() {
  const [vpns, setVpns] = useState<AdminVpn[] | null>(null)
  const [rooms, setRooms] = useState<string[] | null>(null) // that can use one
  const [error, setError] = useState('')
  const [loadError, setLoadError] = useState('')
  const [message, setMessage] = useState('')
  const [busy, setBusy] = useState('') // what is being done
  const [testing, setTesting] = useState<number | null>(null)
  const [results, setResults] = useState<Record<number, { ok: boolean; text: string }>>({})
  const [action, setAction] = useState<VpnAction | null>(null)
  const [over, setOver] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const active = useRef(true)

  async function load() {
    try {
      const list = await adminVpns.list()
      if (!active.current) return
      setVpns(list.vpns)
      setRooms(list.rooms)
      setLoadError('')
    } catch (e) {
      if (active.current) setLoadError(errorText(e))
    }
  }
  useEffect(() => {
    active.current = true
    void load()
    const timer = window.setInterval(() => { void load() }, REFRESH_MS)
    return () => { active.current = false; window.clearInterval(timer) }
  }, [])

  async function test(id: number) {
    setTesting(id)
    setResults(({ [id]: _, ...rest }) => rest)
    let result
    try {
      const { address, country } = await adminVpns.test(id)
      result = { ok: true, text: `Works: websites see ${address}${country ? `, ${countryName(country) || country}` : ''}.` }
    } catch (e) {
      result = { ok: false, text: errorText(e) }
    }
    if (!active.current) return
    setResults((all) => ({ ...all, [id]: result }))
    setTesting(null)
    await load()
  }

  // Saves the configs one by one: one that is refused does not keep the
  // others out.
  async function add(files: VpnFile[]) {
    setError('')
    setMessage('')
    const added: AdminVpn[] = []
    const failed: string[] = []
    for (const file of files) {
      if (!active.current) return
      setBusy(`Adding ${file.name}…`)
      try {
        added.push(await adminVpns.add({ ...file, name: file.name.slice(0, 64) }))
      } catch (e) {
        failed.push(`${file.name}: ${errorText(e)}`)
      }
    }
    if (!active.current) return
    setBusy('')
    if (added.length) setMessage(added.length === 1 ? `${added[0].name} added.` : `${added.length} VPNs added.`)
    if (failed.length) setError(failed.slice(0, 5).join(' ') + (failed.length > 5 ? ` And ${failed.length - 5} more.` : ''))
    await load()
    if (added.length <= TEST_ADDED) for (const vpn of added) if (active.current) await test(vpn.id)
  }

  async function take(list: FileList | null | undefined) {
    const files = Array.from(list ?? [])
    if (!files.length || busy) return
    setError('')
    setMessage('')
    try {
      const zip = files.find(isZip)
      if (zip) {
        setBusy(`Reading ${zip.name}…`)
        const inside = await adminVpns.readZip(zip)
        setBusy('')
        setAction({ mode: 'pick', files: inside })
        return
      }
      await add(await Promise.all(files.map(async (file) => ({ name: configName(file), config: await file.text() }))))
    } catch (e) {
      setBusy('')
      setError(errorText(e))
    }
  }

  return (
    <Section title="VPN" description="Save WireGuard configs here, for example from Mullvad or Proton. People with the remote can then switch a room between them, or to no VPN.">
      <div class={`${styles.drop} ${over ? styles.over : ''}`}
        onDragOver={(e) => { if (e.dataTransfer?.types.includes('Files')) { e.preventDefault(); setOver(true) } }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => {
          setOver(false)
          if (!e.dataTransfer?.files.length) return
          e.preventDefault()
          void take(e.dataTransfer.files)
        }}>
        <Icon name="upload" size={22} />
        <span class={styles.dropText}>{busy || 'Drop .conf files or a ZIP here'}</span>
        <Button disabled={!!busy} onClick={() => setAction({ mode: 'paste' })}>Paste</Button>
        <Button variant="primary" disabled={!!busy} onClick={() => input.current?.click()}>Choose files</Button>
        <input ref={input} type="file" multiple hidden accept=".conf,.zip,.txt" onChange={(e) => {
          const el = e.currentTarget
          void take(el.files).finally(() => { el.value = '' })
        }} />
      </div>
      {(error || loadError) && <Notice tone="error">{error || loadError}</Notice>}
      {message && <Notice tone="success">{message}</Notice>}
      {rooms?.length === 0 && <Notice tone="warning">No room here can use a VPN: that takes a room that goes online through this server.</Notice>}
      {!vpns && !loadError && <Spinner label="Loading VPNs…" />}
      {vpns && vpns.length > 0 && <AdminTable headings={['Name', 'Country', 'In use', 'Actions']}>
        {vpns.map((vpn) => {
          const result = results[vpn.id]
          return <tr key={vpn.id}>
            <td><div>
              <div class={styles.name}>{vpn.name}</div>
              <div class={`${styles.note} ${result ? result.ok ? styles.good : styles.bad : ''}`} role={result ? 'status' : undefined}>{result ? result.text : vpn.server}</div>
            </div></td>
            <td data-label="Country">{countryName(vpn.country) || '–'}</td>
            <td data-label="In use">{vpn.rooms.length > 0 ? <span class={styles.use}>{vpn.rooms.join(', ')}
              <Badge tone={vpn.state === 'up' ? 'success' : vpn.state === 'down' ? 'danger' : 'neutral'}>{vpn.state === 'up' ? 'Connected' : vpn.state === 'down' ? 'Not connected' : 'Connecting'}</Badge></span> : '–'}</td>
            <td><div class={styles.actions}>
              <Button size="sm" variant="ghost" disabled={testing !== null} aria-label={`Test ${vpn.name}`} onClick={() => { void test(vpn.id) }}>{testing === vpn.id ? 'Testing…' : 'Test'}</Button>
              <Button size="sm" variant="ghost" aria-label={`Rename ${vpn.name}`} onClick={() => setAction({ mode: 'rename', vpn })}>Rename</Button>
              <Button size="sm" variant="danger-ghost" aria-label={`Remove ${vpn.name}`} onClick={() => setAction({ mode: 'remove', vpn })}>Remove</Button>
            </div></td>
          </tr>
        })}
      </AdminTable>}
      {action && <VpnModal key={action.mode} action={action} onClose={() => setAction(null)}
        onAdd={(files) => { setAction(null); void add(files) }}
        onDone={(text) => { setAction(null); setError(''); setMessage(text); void load() }} />}
    </Section>
  )
}
