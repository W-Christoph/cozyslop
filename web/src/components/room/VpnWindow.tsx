import { useEffect, useId, useLayoutEffect, useRef, useState } from 'preact/hooks'
import { adminVpns, errorText } from '../../api'
import type { RoomVpn, VpnServer, VpnService } from '../../room/protocol'
import { checkVerdict, countryName, findCountries, lostIn, pingBars, readPlace, recentCountries, rememberCountry, serverLabel, serversByCity, serviceName, speedText } from '../../room/vpn'
import { CloseButton } from '../ui/CloseButton'
import { Dialog } from '../ui/Dialog'
import { Flag } from '../ui/Flag'
import { Icon } from '../ui/Icon'
import { Notice } from '../ui/Notice'
import { useRoomStore } from './RoomContext'
import styles from './VpnWindow.module.css'

const SEARCH_FROM = 9 // that many countries and there is a field to search them
const CHECK_STEPS = 40 // as the server tells them (internal/vpn/check.go)

const count = (n: number, one: string, many = `${one}s`) => `${n} ${n === 1 ? one : many}`
const cx = (...names: (string | false | undefined)[]) => names.filter(Boolean).join(' ')

// "26 ms", and how good that is at a glance; nothing if it was not measured.
function Ping({ ping }: { ping: number }) {
  if (!ping) return null
  const bars = pingBars(ping)
  return <span class={styles.ping}>{ping} ms<span class={cx(styles.bars, styles[`bars${bars}`])} aria-hidden="true"><i /><i /><i /><i /></span></span>
}

// What a click on a place or a server does, and whether the room is on it.
function usePick(choice: string, country: string, nearest = 0) {
  const store = useRoomStore()
  const pending = store.vpnPending.value
  const vpn = store.vpn.value
  const at = vpn?.server?.ping ?? 0
  const chosen = (pending ?? vpn?.choice) === choice
  // The same place once more leads to a server that was found nearer since.
  const nearer = chosen && pending === null && nearest > 0 && (at === 0 || nearest < at)
  return {
    on: chosen && !nearer,
    disabled: pending !== null,
    pick: () => { if (chosen && !nearer) return; rememberCountry(country); store.switchVpn(choice) },
  }
}

// What the room goes through now, how that does, and the way back to no VPN.
function Status({ vpn, pending }: { vpn: RoomVpn; pending: string | null }) {
  const store = useRoomStore()
  const choice = pending ?? vpn.choice
  const server = pending === null ? vpn.server : null
  // While it is switched, where to; the server is known after that.
  const country = server?.country ?? readPlace(choice).country
  const state = !choice ? '' : pending !== null ? 'connecting' : vpn.state
  return <div class={cx(styles.status, state === 'up' && styles.up, state === 'down' && styles.down, state === 'connecting' && styles.connecting)}>
    <div class={styles.now}>
      {choice ? <Flag country={country} large /> : <span class={styles.off}><Icon name="shield" size={24} /></span>}
      <div class={styles.about} role="status">
        <div class={cx(styles.where, styles.line)}>{choice ? countryName(country) || server?.name || 'VPN' : 'No VPN'}</div>
        {choice ? <div class={cx(styles.note, styles.state)}>
          <i class={styles.dot} /><span class={styles.word}>{state === 'up' ? 'Connected' : state === 'down' ? 'Not connected' : 'Connecting…'}</span>
          {server && <span class={styles.line}>{[server.city, serverLabel(server)].filter(Boolean).join(', ')}</span>}
        </div> : <div class={cx(styles.note, styles.line)}>Websites see the server’s own address</div>}
      </div>
      {server && <Ping ping={server.ping} />}
      {choice && <button type="button" class={cx(styles.button, styles.turnOff)} disabled={pending !== null} onClick={() => store.switchVpn('')}>Turn off</button>}
    </div>
    {choice && <div class={styles.check}>{state === 'down' ? <span class={cx(styles.note, styles.line)}>Its server does not answer, so websites do not load.</span>
      : <Check server={state === 'up' ? server : null} />}</div>}
  </div>
}

const verdicts = { good: 'Good', fair: 'Fair', weak: 'Weak' }

// Counts the packets the connection in use loses; for admins also its speed,
// which takes a large download.
function Check({ server }: { server: VpnServer | null }) {
  const store = useRoomStore()
  const check = store.vpnCheck.value
  const [speed, setSpeed] = useState(0)
  const [measuring, setMeasuring] = useState(false)
  const active = useRef(true)
  useEffect(() => { active.current = true; return () => { active.current = false } }, [])
  useEffect(() => setSpeed(0), [server?.id])
  const start = () => { setSpeed(0); store.checkVpn() }
  async function measure(id: string) {
    setMeasuring(true)
    store.vpnError.value = ''
    let error = ''
    try {
      const result = await adminVpns.test(id)
      if (active.current && store.vpnCheck.value?.server === id) setSpeed(result.speed)
      if (!result.speed) error = 'The speed could not be measured.'
    } catch (e) { error = errorText(e) }
    if (!active.current) return
    setMeasuring(false)
    store.vpnError.value = error
  }
  if (!check || !server) return <>
    <button type="button" class={styles.small} disabled={!server || measuring} onClick={start}><Icon name="activity" size={16} />Check connection</button>
    <span class={cx(styles.note, styles.line, styles.wide)}>Sends 200 small packets, takes 4 seconds</span>
  </>
  if (!check.done) return <>
    <div class={styles.strip} aria-hidden="true">{Array.from({ length: CHECK_STEPS }, (_, i) => <i key={i} class={check.lost[i] === undefined ? '' : check.lost[i] ? styles.lost : styles.arrived} />)}</div>
    <span class={styles.count} role="status" aria-label="Checking the connection">{check.lost.length * check.packets / CHECK_STEPS} / {check.packets}</span>
  </>
  const verdict = checkVerdict(check, speed)
  const lost = lostIn(check)
  return <>
    <div class={styles.result} role="status">
      <span class={cx(styles.verdict, styles[verdict])}>{verdicts[verdict]}</span>
      <span class={styles.line}>
        <span class={styles.wide}>{lost ? `${lost} of ${check.packets} packets lost` : 'No packets lost'}</span><span class={styles.narrow}>{lost} lost</span>
        {speed > 0 ? `, ${speedText(speed)}` : <span class={styles.narrow}>, {check.ping} ms</span>}
        {verdict === 'weak' && !measuring && <span class={styles.wide}>. Try another server.</span>}
      </span>
    </div>
    {store.rights.value.admin && (speed === 0 || measuring) && <button type="button" class={styles.small} disabled={measuring} title="Downloads up to 40 MB. What is playing may stop for a moment." onClick={() => { void measure(server.id) }}>
      {measuring ? 'Measuring…' : <><span><span class={styles.wide}>Test speed</span><span class={styles.narrow}>Speed</span></span><small>40 MB</small></>}</button>}
    <button type="button" class={cx(styles.small, styles.again)} disabled={measuring} aria-label="Check again" title="Check again" onClick={start}><Icon name="refresh" size={16} /></button>
  </>
}

// What the room's browsing goes through: first the VPN service, then a
// country of it, where the room's server picks one, or a city or server in it.
// For people with the remote right; admins save the VPNs (Admin › VPN).
export function VpnWindow({ onClose }: { onClose: () => void }) {
  const store = useRoomStore()
  const id = useId()
  const vpn = store.vpn.value
  const pending = store.vpnPending.value
  const [recent] = useState(recentCountries)
  const [chosenService, setService] = useState(() => vpn?.server?.service || (recent[0] ? readPlace(recent[0]).service : ''))
  const [search, setSearch] = useState('')
  const [country, setCountry] = useState('') // the one that is open
  const scrolled = useRef(0) // how far the countries were, to come back to
  // How it was is no news the next time.
  useEffect(() => () => { store.vpnCheck.value = null }, [store])
  if (!vpn) return null

  const service = vpn.services.find((s) => s.id === chosenService) ?? vpn.services[0]
  const open = service?.countries.find((c) => c.code === country)
  // One height whatever is shown, as the window would jump with every click;
  // without one, nothing in it can change.
  const all = vpn.services.flatMap((s) => s.countries)
  const size = vpn.services.some((s) => s.countries.length >= SEARCH_FROM) ? styles.tall : all.some((c) => c.servers > 1) || vpn.services.length > 1 ? styles.medium : ''
  return <Dialog id={id} labelledBy={id} onClose={onClose} class={cx(styles.window, size)}>
    <header class={styles.top}><h2 id={id}>VPN</h2><CloseButton onClick={onClose} /></header>
    <Status vpn={vpn} pending={pending} />
    {service && (open ? <Country key={`${service.id}:${open.code}`} service={service} code={open.code} onBack={() => setCountry('')} /> : <>
      {vpn.services.length > 1 && <div class={styles.tabs} role="group" aria-label="VPN service">
        {vpn.services.map((s) => <button key={s.id} type="button" aria-pressed={s === service} onClick={() => { setService(s.id); setSearch(''); scrolled.current = 0 }}>
          {serviceName(s.id)}<small>{s.countries.length ? count(s.countries.length, 'country', 'countries') : count(s.servers, 'server')}</small>
        </button>)}
      </div>}
      <Countries key={service.id} service={service} recent={recent} search={search} scrolled={scrolled} onSearch={setSearch} onOpen={setCountry} />
    </>)}
    <div class={styles.foot}>{store.vpnError.value ? <Notice tone="error" compact>{store.vpnError.value}</Notice>
      : <p>This is for everyone in the room. Switching interrupts what is playing.</p>}</div>
  </Dialog>
}

// Measures how far the servers of places are; nothing does that by itself.
function TestButton({ places, of }: { places: [string, ...string[]]; of: string }) {
  const store = useRoomStore()
  const testing = store.vpnTesting.value !== ''
  return <button type="button" class={cx(styles.button, styles.test)} disabled={testing} title={`Measures how far the servers ${of} are`} onClick={() => store.testVpns(...places)}>
    <Icon name="activity" />{testing ? 'Testing' : 'Test'}</button>
}

// A country, a city that was searched for, or a server whose country is not
// known.
function Place({ choice, country, flag, label, note, ping, on, onOpen }: {
  choice: string
  country: string // to remember: "mullvad:SE"
  flag: string
  label: string
  note: string
  ping: number
  on?: boolean // the room is somewhere in it
  onOpen?: () => void // shows what is in it
}) {
  const go = usePick(choice, country, ping)
  return <div class={cx(styles.place, (go.on || on) && styles.on)}>
    <button type="button" class={styles.go} aria-pressed={go.on} disabled={go.disabled} onClick={go.pick}>
      <Flag country={flag} />
      <span class={styles.about}><span class={cx(styles.name, styles.line)}>{label}</span><span class={cx(styles.note, styles.line)} title={note}>{note}</span></span>
      <Ping ping={ping} />
    </button>
    {onOpen && <button type="button" class={styles.more} aria-label={`Servers in ${label}`} title="Servers" onClick={onOpen}><Icon name="chevronDown" size={20} /></button>}
  </div>
}

function Countries({ service, recent, search, scrolled, onSearch, onOpen }: {
  service: VpnService
  recent: string[]
  search: string
  scrolled: { current: number }
  onSearch: (text: string) => void
  onOpen: (code: string) => void
}) {
  const store = useRoomStore()
  const many = service.countries.length >= SEARCH_FROM
  const list = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => { if (list.current) list.current.scrollTop = scrolled.current }, [])
  const text = search.trim()
  const found = findCountries(service.countries, text)
  const again = text || !many ? [] : recent.flatMap((place) => found.filter((c) => `${service.id}:${c.code}` === place))
  const unsorted = service.unsorted.filter((server) => server.name.toLowerCase().includes(text.toLowerCase()))
  const at = store.vpnPending.value === null ? store.vpn.value?.server : null
  const places = (countries: typeof found) => countries.flatMap((c) => {
    const place = `${service.id}:${c.code}`
    // A search for a city leads to it right away.
    if (c.matching.length) return c.matching.map((city) => <Place key={`${place}/${city}`} choice={`${place}/${city}`} country={place} flag={c.code} label={city} note={c.label} ping={0} />)
    return [<Place key={place} choice={place} country={place} flag={c.code} label={c.label} note={c.servers > 1 ? `${c.servers} servers` : c.name} ping={c.ping}
      on={at?.service === service.id && at.country === c.code} onOpen={c.servers > 1 ? () => onOpen(c.code) : undefined} />]
  })
  return <>
    <div class={styles.tools}>
      {many ? <label class={styles.find}><Icon name="search" /><input type="search" placeholder="Search a country or city" aria-label="Search a country or city" value={search} onInput={(e) => onSearch(e.currentTarget.value)} /></label>
        : <h3>Countries</h3>}
      <TestButton places={[`${service.id}:`]} of={`of ${serviceName(service.id)}`} />
    </div>
    <div ref={list} class={styles.list} onScroll={(e) => { scrolled.current = e.currentTarget.scrollTop }}>
      <div class={styles.back}>
        {again.length > 0 && <><h3>Recent</h3><div class={styles.grid}>{places(again)}</div><h3>All countries</h3></>}
        <div class={styles.grid}>
          {places(found.filter((c) => !again.includes(c)))}
          {unsorted.map((server) => <Place key={server.id} choice={server.id} country="" flag="" label={server.name} note="Country not known" ping={server.ping} />)}
        </div>
        {found.length + unsorted.length === 0 && <p class={styles.none}>Nothing found.</p>}
      </div>
    </div>
  </>
}

// A country: its best server, then its cities with theirs.
function Country({ service, code, onBack }: { service: VpnService; code: string; onBack: () => void }) {
  const store = useRoomStore()
  const place = `${service.id}:${code}`
  const label = countryName(code) || code
  const at = store.vpn.value?.server
  const [open, setOpen] = useState<readonly string[]>(at?.service === service.id && at.country === code && at.city ? [at.city] : []) // the cities whose servers are shown
  const back = useRef<HTMLButtonElement>(null)
  useEffect(() => { store.listVpnServers(place); back.current?.focus() }, [place])
  // What is known of the one in use may be newer than the list.
  const servers = (store.vpnServers.value[place] ?? []).map((s) => s.id === at?.id ? at : s)
  const cities = [...serversByCity(servers)]
  const best = servers.reduce<VpnServer | null>((a, b) => b.ping > 0 && (!a || b.ping < a.ping) ? b : a, null)
  const go = usePick(place, place, best?.ping)
  // With a city open all of its servers, after one in each of the others: the
  // best of the country is among them.
  const city = cities.length > 1 ? open.at(-1) : undefined
  const rest = cities.some(([name, there]) => name !== city && !there.ping)
  const total = service.countries.find((c) => c.code === code)?.servers ?? servers.length
  return <>
    <div class={styles.tools}>
      <button ref={back} type="button" class={styles.return} onClick={onBack} aria-label="Back to all countries">
        <Icon name="chevronDown" size={22} /><Flag country={code} />
        <span class={styles.about}><h3 class={cx(styles.where, styles.line)}>{label}</h3><span class={cx(styles.note, styles.line)}>{count(total, 'server')}{cities.length > 1 && ` in ${cities.length} cities`}</span></span>
      </button>
      <TestButton places={!city ? [place] : rest ? [place, `${place}/${city}`] : [`${place}/${city}`]} of={`in ${city ?? label}`} />
    </div>
    <div class={styles.list}><div class={styles.into}>
      <button type="button" class={cx(styles.quick, go.on && styles.on)} aria-pressed={go.on} disabled={go.disabled} onClick={go.pick}>
        <span class={styles.bolt}><Icon name="zap" size={22} /></span>
        <span class={styles.about}><b>{!best ? 'Any server' : cities.length > 1 ? 'Best overall' : 'Best server'}</b>
          <span class={cx(styles.note, styles.line)}>{best ? [best.city, serverLabel(best)].filter(Boolean).join(', ') : 'Press Test to find the best one'}</span></span>
        {best && <Ping ping={best.ping} />}
      </button>
      {cities.map(([name, there]) => <City key={name} place={place} name={name} servers={there.servers} ping={there.ping}
        open={cities.length === 1 || !name ? undefined : open.includes(name)} onOpen={() => setOpen(open.includes(name) ? open.filter((c) => c !== name) : [...open, name])} />)}
    </div></div>
  </>
}

function City({ place, name, servers, ping, open, onOpen }: {
  place: string
  name: string // "" = not known
  servers: readonly VpnServer[]
  ping: number // the nearest's
  open?: boolean // undefined: always
  onOpen: () => void
}) {
  const id = useId()
  const go = usePick(`${place}/${name}`, place, ping)
  const shown = open ?? true
  const about = <>
    <Icon name="pin" size={20} />
    <span class={styles.cityName}><b class={styles.line}>{name || 'Servers'}</b><span class={styles.note}>{count(servers.length, 'server')}</span>{open !== undefined && <Ping ping={ping} />}</span>
  </>
  return <section class={cx(styles.city, shown && styles.open)}>
    <div class={styles.cityHead}>{open === undefined ? <div class={styles.fold}>{about}</div> : <>
      <button type="button" class={styles.fold} aria-expanded={open} aria-controls={id} onClick={onOpen}>{about}</button>
      <button type="button" class={cx(styles.best, go.on && styles.on)} aria-pressed={go.on} disabled={go.disabled} title={`${ping ? 'The best server' : 'Any server'} in ${name}`} onClick={go.pick}><Icon name="zap" size={15} />{ping ? 'Best' : 'Any'}</button>
      <button type="button" class={styles.turn} tabIndex={-1} aria-hidden="true" onClick={onOpen}><Icon name="chevronDown" size={20} /></button>
    </>}</div>
    <div id={id} class={styles.servers}><div>{servers.map((server) => <Server key={server.id} server={server} place={place} />)}</div></div>
  </section>
}

function Server({ server, place }: { server: VpnServer; place: string }) {
  const store = useRoomStore()
  const go = usePick(server.id, place)
  // Also if it was picked for the room.
  const on = store.vpnPending.value === null ? store.vpn.value?.server?.id === server.id : go.on
  const label = serverLabel(server)
  return <button type="button" class={cx(styles.server, on && styles.on)} aria-pressed={on} disabled={go.disabled} title={server.name} onClick={() => { if (!on) go.pick() }}>
    <i class={styles.dot} />
    <span class={styles.number}>{label}</span>
    <span class={cx(styles.note, styles.line, styles.host)}>{label !== server.name && server.name}</span>
    {server.line > 0 && <span class={cx(styles.note, styles.wide)}>{server.line} Gbit/s</span>}
    <span class={styles.end}>{server.ping ? <Ping ping={server.ping} /> : on && <span class={styles.ping}>In use</span>}<span class={styles.connect}>Connect</span></span>
  </button>
}
