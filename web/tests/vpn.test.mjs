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
let RoomStore, vpnLabel, countryName
try {
  ;({ RoomStore } = await server.ssrLoadModule('/src/room/store.ts'))
  ;({ vpnLabel, countryName } = await server.ssrLoadModule('/src/room/vpn.ts'))
} finally { await server.close() }

const choices = [{ id: 1, name: 'se-sto-wg-001', country: 'SE' }, { id: 2, name: 'Japan', country: 'JP' }]
const at = (id, state = id ? 'up' : '') => ({ id, state, choices })

function fixture(t, { vpn = at(0), remote = true } = {}) {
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
  store.switchVpn(0)
  assert.deepEqual(sent(), [], 'nothing to switch')
  store.switchVpn(1)
  assert.equal(sent()[0].id, 1)
  assert.equal(store.vpnPending.value, 1)
  socket.message({ type: 'vpn', vpn: at(0) })
  assert.equal(store.vpnPending.value, 1, 'another change is not the answer')
  socket.message({ type: 'vpn', vpn: at(1, 'connecting') })
  assert.equal(store.vpnPending.value, null)
  assert.equal(store.vpn.value.id, 1)

  store.switchVpn(2)
  socket.message({ type: 'error', message: 'Alice owns the remote.', ref: sent()[1].ref })
  assert.equal(store.vpnPending.value, null)
  assert.equal(store.vpnError.value, 'Alice owns the remote.')
  assert.equal(store.notice.value, null, 'the window says it')
  store.switchVpn(0)
  assert.equal(store.vpnError.value, '')
  assert.equal(sent()[2].id, 0)
})

test('a lost connection ends the wait, and the welcome says how it is', (t) => {
  const { store, socket, welcome } = fixture(t)
  store.switchVpn(1)
  socket.onclose({ code: 1006 })
  assert.equal(store.vpnPending.value, null)
  store.switchVpn(1)
  assert.equal(store.vpnError.value, 'Not connected to the room.')
  welcome(null)
  assert.equal(store.vpn.value, null)
})

test('others hear of a switch, and who has the remote of a dead VPN', (t) => {
  const { store, socket } = fixture(t, { vpn: at(1) })
  const notice = () => store.notice.value?.text
  socket.message({ type: 'vpn_switched', by: 'Alice', name: 'se-sto-wg-001' })
  assert.equal(notice(), 'Alice switched the VPN to Sweden.')
  socket.message({ type: 'vpn_switched', by: 'Alice', name: '' })
  assert.equal(notice(), 'Alice turned the VPN off.')
  socket.message({ type: 'vpn', vpn: at(1, 'down') })
  assert.match(notice(), /does not answer/)
})

test('who cannot switch is not told of a dead VPN', (t) => {
  const { store, socket } = fixture(t, { vpn: at(1), remote: false })
  socket.message({ type: 'vpn', vpn: at(1, 'down') })
  assert.equal(store.notice.value, null)
})

test('VPNs are called by their country, unless the name says it', () => {
  assert.deepEqual(vpnLabel(choices[0]), { label: 'Sweden', note: 'se-sto-wg-001' })
  assert.deepEqual(vpnLabel(choices[1]), { label: 'Japan', note: '' })
  assert.deepEqual(vpnLabel({ name: 'x', country: '' }), { label: 'x', note: '' })
  assert.equal(countryName('T1'), '')
})
