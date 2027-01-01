import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'

// Switching the room's VPN: what the tab sends and shows.
const server = await createServer({
  configFile: false,
  server: { middlewareMode: true },
  plugins: [{
    name: 'auth-fixture',
    enforce: 'pre',
    transform(code, id) {
      if (id.endsWith('/room/store.ts')) return code.replace("'../app/state'", "'virtual:auth-fixture'")
    },
    resolveId(id) { if (id === 'virtual:auth-fixture') return '\0auth-fixture' },
    load(id) { if (id === '\0auth-fixture') return 'export const refreshMe = async () => {}' },
  }],
})
let RoomStore, vpn
try {
  ;({ RoomStore } = await server.ssrLoadModule('/src/room/store.ts'))
  vpn = await server.ssrLoadModule('/src/room/vpn.ts')
} finally { await server.close() }

const countries = [
  { code: 'JP', servers: 1, cities: [], name: 'wg-JP-FREE-30', ping: 0, speed: 0 },
  { code: 'SE', servers: 2, cities: ['Gothenburg', 'Stockholm'], name: '', ping: 31, speed: 60_400_000 },
]
const at = (choice, state = choice ? 'up' : '') => ({ choice, state, server: null, services: [{ id: 'mullvad', servers: 3, countries, unsorted: [] }] })

function fixture(t, { vpn = at(''), remote = true } = {}) {
  let socket
  class Socket {
    static OPEN = 1
    readyState = Socket.OPEN
    sent = []
    constructor() { socket ??= this }
    send(data) { this.sent.push(JSON.parse(data)) }
    close() { this.readyState = 3 }
    message(msg) { this.onmessage?.({ data: JSON.stringify(msg) }) }
  }
  const originals = ['window', 'location', 'WebSocket'].map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)])
  Object.assign(globalThis, {
    window: { setTimeout: () => 1, clearTimeout() {}, setInterval: () => 1, clearInterval() {} },
    location: { protocol: 'http:', host: 'cozy.test' },
    WebSocket: Socket,
  })
  const store = new RoomStore('default')
  socket.onopen()
  const welcome = (vpn) => socket.message({ type: 'welcome', self: { key: 'u:1' }, rights: { remote }, settings: {}, users: [], history: [], remote: null, vpn })
  welcome(vpn)
  t.after(() => {
    store.dispose()
    for (const [key, descriptor] of originals) {
      if (descriptor) Object.defineProperty(globalThis, key, descriptor)
      else delete globalThis[key]
    }
  })
  return { store, socket, welcome, sent: () => socket.sent.filter((m) => m.type === 'vpn') }
}

test('a VPN is pending until the server has switched, or refused', (t) => {
  const { store, socket, sent } = fixture(t)
  store.switchVpn('')
  assert.deepEqual(sent(), [], 'nothing to switch')
  store.switchVpn('mullvad:SE')
  assert.equal(sent()[0].choice, 'mullvad:SE')
  assert.equal(store.vpnPending.value, 'mullvad:SE')
  socket.message({ type: 'vpn', vpn: at('') })
  assert.equal(store.vpnPending.value, 'mullvad:SE', 'another change is not the answer')
  socket.message({ type: 'vpn', vpn: at('mullvad:SE', 'connecting') })
  assert.equal(store.vpnPending.value, null)
  assert.equal(store.vpn.value.choice, 'mullvad:SE')

  store.switchVpn('4/se-1')
  socket.message({ type: 'error', message: 'Alice owns the remote.', ref: sent()[1].ref })
  assert.equal(store.vpnPending.value, null)
  assert.equal(store.vpnError.value, 'Alice owns the remote.')
  assert.equal(store.notice.value, null, 'the window says it')
  store.switchVpn('')
  assert.equal(store.vpnError.value, '')
  assert.equal(sent()[2].choice, '')
})

test('the same place again is for a nearer server; the same server is nothing', (t) => {
  const { store, socket, sent } = fixture(t, { vpn: at('4/se-1') })
  store.switchVpn('4/se-1')
  assert.deepEqual(sent(), [])
  socket.message({ type: 'vpn', vpn: at('mullvad:SE') })
  store.switchVpn('mullvad:SE')
  assert.equal(sent().length, 1)
})

test('servers are measured only when asked, and listed with that', (t) => {
  const { store, socket, sent } = fixture(t)
  store.listVpnServers('mullvad:SE')
  assert.deepEqual(socket.sent.at(-1), { type: 'vpn_servers', choice: 'mullvad:SE' })
  const list = (ping) => [{ id: '4/se-1', service: 'mullvad', name: 'se-1', country: 'SE', city: 'Stockholm', ping, speed: 0 }]
  socket.message({ type: 'vpn_servers', place: 'mullvad:SE', servers: list(0) })
  assert.ok(!socket.sent.some((m) => m.type === 'vpn_test'))
  store.testVpns('mullvad:SE')
  assert.equal(socket.sent.at(-1).type, 'vpn_test')
  assert.equal(store.vpnTesting.value, 'mullvad:SE')
  socket.message({ type: 'vpn_servers', place: 'mullvad:SE', servers: list(31) })
  socket.message({ type: 'vpn_tested', place: 'mullvad:SE' })
  assert.equal(store.vpnTesting.value, '')
  assert.equal(store.vpnServers.value['mullvad:SE'][0].ping, 31)
  store.testVpns('mullvad:')
  socket.message({ type: 'error', message: 'Too often.', ref: socket.sent.at(-1).ref })
  assert.equal(store.vpnTesting.value, '')
  assert.equal(store.vpnError.value, 'Too often.')
  assert.deepEqual(sent(), [])
})

test('a city is tested after its country, and nothing after a refusal', (t) => {
  const { store, socket } = fixture(t)
  const tests = () => socket.sent.filter((m) => m.type === 'vpn_test')
  store.testVpns('mullvad:SE', 'mullvad:SE/Stockholm')
  assert.deepEqual(tests().map((m) => m.choice), ['mullvad:SE'])
  socket.message({ type: 'vpn_tested', place: 'mullvad:SE' })
  assert.deepEqual(tests().map((m) => m.choice), ['mullvad:SE', 'mullvad:SE/Stockholm'])
  assert.equal(store.vpnTesting.value, 'mullvad:SE/Stockholm')
  socket.message({ type: 'vpn_tested', place: 'mullvad:SE/Stockholm' })
  assert.equal(store.vpnTesting.value, '')
  assert.equal(tests().length, 2)
  store.testVpns('mullvad:SE', 'mullvad:SE/Stockholm')
  socket.message({ type: 'error', message: 'Too often.', ref: tests()[2].ref })
  assert.equal(store.vpnTesting.value, '')
  assert.equal(tests().length, 3)
})

test('a check is of the server in use, and gone with it', (t) => {
  const on = (id) => ({ ...at('mullvad:SE'), server: { id, service: 'mullvad', name: id, country: 'SE', city: '', line: 10, ping: 0, speed: 0 } })
  const { store, socket } = fixture(t, { vpn: on('4/se-1') })
  const message = (server, done, lost) => ({ type: 'vpn_check', server, packets: 200, lost, ping: done ? 44 : 0, done })
  socket.message(message('4/se-1', true, [1]))
  assert.equal(store.vpnCheck.value, null, 'not asked for, or the window is closed')
  store.checkVpn()
  assert.equal(socket.sent.at(-1).type, 'vpn_check')
  assert.deepEqual(store.vpnCheck.value.lost, [])
  socket.message(message('4/se-1', false, [0, 2]))
  assert.deepEqual(store.vpnCheck.value.lost, [0, 2])
  socket.message(message('4/se-1', true, [0, 2, 1]))
  assert.equal(store.vpnCheck.value.ping, 44)
  // Its ping is news of the same server.
  socket.message({ type: 'vpn', vpn: on('4/se-1') })
  assert.ok(store.vpnCheck.value)
  // Refused: what was known stays.
  store.checkVpn()
  socket.message({ type: 'error', message: 'Too often.', ref: socket.sent.at(-1).ref })
  assert.equal(store.vpnCheck.value.done, true)
  assert.equal(store.vpnError.value, 'Too often.')
  store.checkVpn()
  socket.message({ type: 'vpn', vpn: on('4/se-2') })
  assert.equal(store.vpnCheck.value, null)
  socket.message(message('4/se-1', true, [9]))
  assert.equal(store.vpnCheck.value, null, 'of the server before')
})

test('a check is as good as the worse of packets and speed', () => {
  const verdict = (lost, mbit = 0) => vpn.checkVerdict({ server: '', packets: 200, lost: [lost, 0], ping: 1, done: true }, mbit * 1e6)
  assert.deepEqual([0, 1, 2, 4, 5, 200].map((n) => verdict(n)), ['good', 'good', 'fair', 'fair', 'weak', 'weak'])
  assert.deepEqual([7.9, 8, 24, 25].map((n) => verdict(0, n)), ['weak', 'fair', 'fair', 'good'])
  assert.equal(verdict(5, 100), 'weak')
})

test('a server has a number if it is one of many', () => {
  assert.equal(vpn.serverLabel({ service: 'mullvad', name: 'se-sto-wg-001' }), 'Server 1')
  assert.equal(vpn.serverLabel({ service: 'proton', name: 'wg-JP-FREE-30' }), 'wg-JP-FREE-30')
})

test('a lost connection ends the wait, and the welcome says how it is', (t) => {
  const { store, socket, welcome } = fixture(t)
  store.switchVpn('mullvad:SE')
  socket.onclose({ code: 1006 })
  assert.equal(store.vpnPending.value, null)
  store.switchVpn('mullvad:SE')
  assert.equal(store.vpnError.value, 'Not connected to the room.')
  welcome(null)
  assert.equal(store.vpn.value, null)
})

test('others hear of a switch, and who has the remote of a dead VPN', (t) => {
  const { store, socket } = fixture(t, { vpn: at('mullvad:SE') })
  const notice = () => store.notice.value?.text
  socket.message({ type: 'vpn_switched', by: 'Alice', country: 'SE', name: '' })
  assert.equal(notice(), 'Alice switched the VPN to Sweden.')
  socket.message({ type: 'vpn_switched', by: 'Alice', country: '', name: 'home' })
  assert.equal(notice(), 'Alice switched the VPN to home.')
  socket.message({ type: 'vpn_switched', by: 'Alice', country: '', name: '' })
  assert.equal(notice(), 'Alice turned the VPN off.')
  socket.message({ type: 'vpn', vpn: at('mullvad:SE', 'down') })
  assert.match(notice(), /does not answer/)
})

test('who cannot switch is not told of a dead VPN', (t) => {
  const { store, socket } = fixture(t, { vpn: at('mullvad:SE'), remote: false })
  socket.message({ type: 'vpn', vpn: at('mullvad:SE', 'down') })
  assert.equal(store.notice.value, null)
})

test('countries are found by name, code and city, in order of their names', () => {
  const found = (text) => vpn.findCountries(countries, text).map((c) => c.label)
  assert.deepEqual(found(''), ['Japan', 'Sweden'])
  assert.deepEqual(found(' swe'), ['Sweden'])
  assert.deepEqual(found('gothen'), ['Sweden'])
  assert.deepEqual(found('jp'), ['Japan'])
  assert.deepEqual(found('xyz'), [])
  assert.equal(vpn.countryName('T1'), '')
  const matching = (text) => vpn.findCountries(countries, text).map((c) => c.matching)
  assert.deepEqual(matching('gothen'), [['Gothenburg']], 'a city leads to itself')
  assert.deepEqual(matching('swe'), [[]])
})

test('a city has the ping of its nearest server and the speed of its fastest', () => {
  const server = (name, city, ping, speed) => ({ id: name, name, country: 'SE', city, ping, speed })
  const cities = vpn.serversByCity([server('a', 'Gothenburg', 0, 0), server('b', 'Stockholm', 12, 5e6), server('c', 'Stockholm', 9, 2e6), server('d', 'Stockholm', 0, 0)])
  assert.deepEqual([...cities.keys()], ['Gothenburg', 'Stockholm'])
  const { ping, speed, servers } = cities.get('Stockholm')
  assert.deepEqual([ping, speed, servers.length], [9, 5e6, 3])
})

test('only what was measured is shown', () => {
  assert.equal(vpn.measuredText(countries[1]), '31 ms · 60 Mbit/s')
  assert.equal(vpn.measuredText(countries[0]), '')
  assert.equal(vpn.speedText(1_500_000), '1.5 Mbit/s')
})

test('the countries switched to last come back, newest first', (t) => {
  const data = new Map()
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v) } })
  t.after(() => { if (original) Object.defineProperty(globalThis, 'localStorage', original); else delete globalThis.localStorage })
  assert.deepEqual(vpn.recentCountries(), [])
  for (const code of ['SE', 'JP', 'US', 'SE', 'DE', 'FR']) vpn.rememberCountry(`mullvad:${code}`)
  vpn.rememberCountry('')
  assert.deepEqual(vpn.recentCountries(), ['FR', 'DE', 'SE', 'US'].map((c) => `mullvad:${c}`))
  data.set('cozycast.vpnRecent', '["SE", 3, "proton:JP"]')
  assert.deepEqual(vpn.recentCountries(), ['proton:JP'], 'without what an older version left')
  data.set('cozycast.vpnRecent', '{broken')
  assert.deepEqual(vpn.recentCountries(), [])
})

test('a place says its service, country and city; a server none', () => {
  assert.deepEqual(vpn.readPlace('mullvad:US/New York, NY'), { service: 'mullvad', country: 'US', city: 'New York, NY' })
  assert.deepEqual(vpn.readPlace('proton:JP'), { service: 'proton', country: 'JP', city: '' })
  assert.deepEqual(vpn.readPlace('4/se-sto-wg-001'), { service: '', country: '', city: '' })
})
