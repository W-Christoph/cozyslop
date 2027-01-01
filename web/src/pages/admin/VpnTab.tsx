import { useEffect, useRef, useState } from 'preact/hooks'
import { adminVpns, errorText, type AdminVpn, type VpnFile } from '../../api'
import { AdminTable } from '../../components/admin/AdminTable'
import { VpnModal, type VpnAction } from '../../components/admin/VpnModal'
import { VpnServers } from '../../components/admin/VpnServers'
import { Button } from '../../components/Button'
import { Badge } from '../../components/ui/Badge'
import { Flag } from '../../components/ui/Flag'
import { Icon } from '../../components/ui/Icon'
import { Notice } from '../../components/ui/Notice'
import { Section } from '../../components/ui/Section'
import { Spinner } from '../../components/ui/Spinner'
import { countryName, serverText, serviceName, speedText } from '../../room/vpn'
import styles from './VpnTab.module.css'

const REFRESH_MS = 5_000

const isZip = (file: File) => /\.zip$/i.test(file.name)
const IDLE = 1e5 // bit/s; less is not worth a number
const configName = (file: File) => file.name.replace(/\.(conf|txt)$/i, '')
const privateKey = (config: string) => /^\s*PrivateKey\s*=\s*(\S+)/im.exec(config)?.[1] ?? ''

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
  const [listed, setListed] = useState<AdminVpn | null>(null) // whose servers are shown
  const [pinging, setPinging] = useState(false)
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
      const { address, country } = await adminVpns.test(String(id))
      result = { ok: true, text: `Works: websites see ${address}${country ? `, ${countryName(country) || country}` : ''}.` }
    } catch (e) {
      result = { ok: false, text: errorText(e) }
    }
    if (!active.current) return
    setResults((all) => ({ ...all, [id]: result }))
    setTesting(null)
    await load()
  }

  async function ping() {
    setPinging(true)
    try {
      await adminVpns.ping()
    } catch (e) {
      if (active.current) setError(errorText(e))
    }
    if (active.current) setPinging(false)
    await load()
  }

  // Saves the configs one by one: one that is refused does not keep the
  // others out.
  async function add(files: VpnFile[]) {
    setError('')
    setMessage('')
    const added: AdminVpn[] = []
    const failed: string[] = []
    let whole: AdminVpn | undefined // a provider with all its servers
    let wholeKey = ''
    for (const file of files) {
      if (!active.current) return
      // The provider's other servers came with the first.
      if (wholeKey && privateKey(file.config) === wholeKey) continue
      setBusy(`Adding ${file.name}…`)
      try {
        const vpn = await adminVpns.add({ ...file, name: file.name.slice(0, 64) })
        added.push(vpn)
        if (vpn.provider) { whole = vpn; wholeKey = privateKey(file.config) }
      } catch (e) {
        failed.push(`${file.name}: ${errorText(e)}`)
      }
    }
    if (!active.current) return
    setBusy('')
    if (whole) setMessage(`${whole.name} added, with ${whole.servers} servers in ${whole.countries} countries.`)
    else if (added.length) setMessage(added.length === 1 ? `${added[0].name} added. Test shows whether it works.` : `${added.length} VPNs added. Test shows whether they work.`)
    if (failed.length) setError(failed.slice(0, 5).join(' ') + (failed.length > 5 ? ` And ${failed.length - 5} more.` : ''))
    await load()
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
        if (inside.length === 1) await add(inside)
        else setAction({ mode: 'pick', files: inside })
        return
      }
      await add(await Promise.all(files.map(async (file) => ({ name: configName(file), config: await file.text() }))))
    } catch (e) {
      setBusy('')
      setError(errorText(e))
    }
  }

  return (
    <Section title="VPN" description="Save WireGuard configs here, for example from Mullvad or Proton. People with the remote can then switch a room between them, or to no VPN. One Mullvad config is enough for all of its countries."
      actions={vpns && vpns.length > 0 && <Button icon="refresh" disabled={pinging || testing !== null} onClick={() => { void ping() }}>{pinging ? 'Measuring…' : 'Measure pings'}</Button>}>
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
      {vpns && vpns.length > 0 && <AdminTable headings={['Name', 'Country', 'Ping', 'Speed', 'In use', 'Actions']}>
        {vpns.map((vpn) => {
          const result = results[vpn.id]
          return <tr key={vpn.id}>
            <td><div>
              <div class={styles.name}>{vpn.name}</div>
              <div class={`${styles.note} ${result ? result.ok ? styles.good : styles.bad : ''}`} role={result ? 'status' : undefined}>{result ? result.text
                : vpn.provider ? `${vpn.servers} servers, list from ${new Date(vpn.listedAt * 1000).toLocaleDateString()}` : vpn.service === 'other' ? vpn.server : `${serviceName(vpn.service)}, ${vpn.server}`}</div>
            </div></td>
            <td data-label="Country">{vpn.provider ? `${vpn.countries} countries` : vpn.country ? <span class={styles.country}><Flag country={vpn.country} />{countryName(vpn.country) || vpn.country}</span> : '–'}</td>
            <td data-label="Ping" class={styles.number}>{vpn.ping ? `${vpn.ping} ms` : '–'}</td>
            <td data-label="Speed" class={styles.number}>{speedText(vpn.speed) || '–'}</td>
            <td data-label="In use">{vpn.uses.length === 0 ? '–' : <div class={styles.uses}>{vpn.uses.map((use) => <div key={use.room} class={styles.use}>
              <span>{use.room}{vpn.provider && <span class={styles.note}> {[countryName(use.server.country), serverText(use.server)].filter(Boolean).join(', ')}</span>}</span>
              <Badge tone={use.state === 'up' ? 'success' : use.state === 'down' ? 'danger' : 'neutral'} title="What the room is loading through it now">
                {use.state === 'up' ? use.load >= IDLE ? speedText(use.load) : 'Connected' : use.state === 'down' ? 'Not connected' : 'Connecting'}</Badge>
            </div>)}</div>}</td>
            <td><div class={styles.actions}>
              {vpn.provider ? <Button size="sm" variant="ghost" aria-label={`Servers of ${vpn.name}`} onClick={() => setListed(vpn)}>Servers</Button>
                : <Button size="sm" variant="ghost" disabled={testing !== null} aria-label={`Test ${vpn.name}`} onClick={() => { void test(vpn.id) }}>{testing === vpn.id ? 'Testing…' : 'Test'}</Button>}
              <Button size="sm" variant="ghost" aria-label={`Rename ${vpn.name}`} onClick={() => setAction({ mode: 'rename', vpn })}>Rename</Button>
              <Button size="sm" variant="danger-ghost" aria-label={`Remove ${vpn.name}`} onClick={() => setAction({ mode: 'remove', vpn })}>Remove</Button>
            </div></td>
          </tr>
        })}
      </AdminTable>}
      {listed && <VpnServers vpn={listed} onClose={() => { setListed(null); void load() }} />}
      {action && <VpnModal key={action.mode} action={action} onClose={() => setAction(null)}
        onAdd={(files) => { setAction(null); void add(files) }}
        onDone={(text) => { setAction(null); setError(''); setMessage(text); void load() }} />}
    </Section>
  )
}
