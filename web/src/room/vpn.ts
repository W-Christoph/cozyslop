import type { VpnCheck, VpnCountry, VpnServer } from './protocol'

const services: Record<string, string> = { mullvad: 'Mullvad', proton: 'Proton VPN', other: 'Other' }
export const serviceName = (id: string) => services[id] ?? id

// What a choice of a place says: "mullvad:SE/Gothenburg". Servers have ids.
export function readPlace(choice: string) {
  const [, service = '', country = '', city = ''] = /^(\w+):(\w*)(?:\/(.+))?$/.exec(choice) ?? []
  return { service, country, city }
}

const regions = typeof Intl !== 'undefined' && 'DisplayNames' in Intl ? new Intl.DisplayNames('en', { type: 'region' }) : null

// "Sweden" for "SE"; '' if it is not known.
export function countryName(code: string) {
  if (!/^[A-Z]{2}$/.test(code)) return ''
  const name = regions?.of(code)
  return name && name !== code ? name : ''
}

// "60 Mbit/s", for bits a second; '' for 0, which is not known.
export function speedText(speed: number) {
  const mbit = speed / 1e6
  return speed <= 0 ? '' : `${mbit < 10 ? mbit.toFixed(1) : Math.round(mbit)} Mbit/s`
}

// "31 ms · 60 Mbit/s", as far as it was measured.
export function measuredText({ ping, speed }: { ping: number; speed: number }) {
  return [ping > 0 ? `${ping} ms` : '', speedText(speed)].filter(Boolean).join(' · ')
}

// "Server 1" for Mullvad's se-sto-wg-001; others are called what the admin
// called them.
export function serverLabel({ service, name }: Pick<VpnServer, 'service' | 'name'>) {
  const number = service === 'mullvad' && /\d+$/.exec(name)
  return number ? `Server ${Number(number[0])}` : name
}

// How many of 4 bars a ping is worth.
export const pingBars = (ping: number) => ping < 50 ? 4 : ping < 110 ? 3 : ping < 200 ? 2 : 1

export const lostIn = (check: VpnCheck) => check.lost.reduce((sum, n) => sum + n, 0)

// Whether a film plays well through a connection: in HD it needs about
// 8 Mbit/s, in 4K about 25. A speed of 0 is not known.
export function checkVerdict(check: VpnCheck, speed: number): 'good' | 'fair' | 'weak' {
  const lost = lostIn(check) / check.packets, mbit = speed / 1e6
  if (lost > 0.02 || (speed > 0 && mbit < 8)) return 'weak'
  return lost > 0.005 || (speed > 0 && mbit < 25) ? 'fair' : 'good'
}

// Where a server is, and which.
export function serverText({ name, city }: Pick<VpnServer, 'name' | 'city'>) {
  return city ? `${city}, ${name}` : name
}

export interface FoundCountry extends VpnCountry {
  label: string // its name
  matching: string[] // the cities that were searched for; none if the country itself was
}

// Countries by name, as far as their name, code, server or a city has the text.
export function findCountries(countries: readonly VpnCountry[], text: string): FoundCountry[] {
  const wanted = text.trim().toLowerCase()
  const has = (word: string) => word.toLowerCase().includes(wanted)
  return countries.flatMap((country) => {
    const label = countryName(country.code) || country.code
    if (!wanted || [label, country.code, country.name].some(has)) return [{ ...country, label, matching: [] }]
    const matching = country.cities.filter(has)
    return matching.length ? [{ ...country, label, matching }] : []
  }).sort((a, b) => a.label.localeCompare(b.label))
}

// A country's servers by city, with the nearest's ping and the fastest's speed.
export function serversByCity(servers: readonly VpnServer[]) {
  const cities = new Map<string, { servers: VpnServer[]; ping: number; speed: number }>()
  for (const server of servers) {
    const city = cities.get(server.city) ?? { servers: [], ping: 0, speed: 0 }
    city.servers.push(server)
    if (server.ping && (!city.ping || server.ping < city.ping)) city.ping = server.ping
    city.speed = Math.max(city.speed, server.speed)
    cities.set(server.city, city)
  }
  return cities
}

const RECENT_KEY = 'cozycast.vpnRecent'
const RECENT = 4

// The countries ("mullvad:SE") switched to last in this browser, newest first.
export function recentCountries(): string[] {
  try {
    const list: unknown = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]')
    return Array.isArray(list) ? list.filter((c): c is string => typeof c === 'string' && readPlace(c).country !== '').slice(0, RECENT) : []
  } catch {
    return []
  }
}

export function rememberCountry(country: string) {
  if (!country) return
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify([country, ...recentCountries().filter((c) => c !== country)].slice(0, RECENT)))
  } catch { /* no storage: nothing is remembered */ }
}
