import { useEffect, useRef, useState } from 'preact/hooks'
import { adminVpns, errorText, type AdminVpn } from '../../api'
import type { VpnServer } from '../../room/protocol'
import { countryName, measuredText } from '../../room/vpn'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { Input } from '../ui/Field'
import { Notice } from '../ui/Notice'
import { Spinner } from '../ui/Spinner'
import styles from './VpnServers.module.css'

// All servers a provider's config leads to, with how they did when measured;
// each can be tested.
export function VpnServers({ vpn, onClose }: { vpn: AdminVpn; onClose: () => void }) {
  const [servers, setServers] = useState<VpnServer[] | null>(null)
  const [search, setSearch] = useState('')
  const [testing, setTesting] = useState('') // server id
  const [failed, setFailed] = useState<Record<string, string>>({})
  const [error, setError] = useState('')
  const active = useRef(true)
  useEffect(() => {
    active.current = true
    adminVpns.servers(vpn.id).then((list) => { if (active.current) setServers(list) }).catch((e) => { if (active.current) setError(errorText(e)) })
    return () => { active.current = false }
  }, [vpn.id])
  async function test(id: string) {
    setTesting(id)
    setFailed(({ [id]: _, ...rest }) => rest)
    try {
      const { ping, speed } = await adminVpns.test(id)
      if (active.current) setServers((list) => list && list.map((s) => s.id === id ? { ...s, ping: ping || s.ping, speed: speed || s.speed } : s))
    } catch (e) {
      if (active.current) setFailed((all) => ({ ...all, [id]: errorText(e) }))
    }
    if (active.current) setTesting('')
  }
  const wanted = search.trim().toLowerCase()
  const groups = new Map<string, VpnServer[]>()
  for (const server of servers ?? []) {
    const country = countryName(server.country) || server.country
    if (`${country} ${server.city} ${server.name}`.toLowerCase().includes(wanted)) groups.set(country, [...groups.get(country) ?? [], server])
  }
  return <Modal title={`${vpn.name}: servers`} size="lg" onClose={onClose}>
    {error && <Notice tone="error">{error}</Notice>}
    {!servers && !error && <Spinner label="Loading servers…" />}
    {servers && <>
      <Input type="search" placeholder="Search a country, city or server" aria-label="Search servers" value={search} onInput={(e) => setSearch(e.currentTarget.value)} />
      <div class={styles.list}>
        {[...groups].sort(([a], [b]) => a.localeCompare(b)).map(([country, list]) => <section key={country}>
          <h3 class={styles.country}>{country}</h3>
          {list.map((server) => <div key={server.id} class={styles.server}>
            <span class={styles.name}>{server.city} <span class={styles.note}>{server.name}</span>{failed[server.id] && <span class={styles.failed} role="alert">{failed[server.id]}</span>}</span>
            <span class={styles.note}>{measuredText(server)}</span>
            <Button size="sm" variant="ghost" disabled={testing !== ''} aria-label={`Test ${server.name}`} onClick={() => { void test(server.id) }}>{testing === server.id ? 'Testing…' : 'Test'}</Button>
          </div>)}
        </section>)}
        {groups.size === 0 && <p class={styles.note}>Nothing found.</p>}
      </div>
    </>}
  </Modal>
}
