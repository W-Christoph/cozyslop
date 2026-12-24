import assert from 'node:assert/strict'
import test from 'node:test'
import { createServer } from 'vite'

const server = await createServer({ configFile: false, server: { middlewareMode: true, ws: false } })
let StreamNetwork, readStreamStats
try {
  ;({ StreamNetwork } = await server.ssrLoadModule('/src/room/network.ts'))
  ;({ readStreamStats } = await server.ssrLoadModule('/src/neko/streamStats.ts'))
} finally { await server.close() }

// What the watcher needs of a browser that can buffer.
class Receiver { get jitterBufferTarget() { return null } }
Object.assign(globalThis, { RTCRtpReceiver: Receiver, document: { hidden: false }, window: { setInterval: () => 1, clearInterval() {} } })

const defaults = { tcpOnly: false, streamBuffer: null, autoTcp: true, autoBuffer: true }

// A stream whose samples the test makes up: 100 packets of sound every two
// seconds, of which some are lost, and a share of the sound made up.
function fixture(t, options = {}) {
  const timers = new Map(), handlers = {}
  let id = 0
  window.setTimeout = (fn) => { timers.set(++id, fn); return id }
  window.clearTimeout = (timer) => timers.delete(timer)
  const neko = {
    tcpOnly: false, buffer: null, offersTcp: true, mediaState: 'connected', switches: 0,
    on(event, fn) { handlers[event] = fn; return () => { delete handlers[event] } },
    setTcpOnly(value) {
      if (value === neko.tcpOnly) return
      neko.tcpOnly = value
      neko.switches++
      neko.mediaState = 'connecting'
      handlers.status('connecting')
    },
    setStreamBuffer(value) { neko.buffer = value },
    streamStats: async () => null,
  }
  const network = new StreamNetwork(neko)
  network.configure({ ...defaults, ...options })
  t.after(() => network.dispose())
  const total = { time: 1e12, udp: true, received: 0, lost: 0, samples: 0, concealed: 0, resent: 0, frozen: 0, frames: 0 }
  return {
    network, neko, timers, handlers,
    connected() { neko.mediaState = 'connected'; handlers.status('connected') },
    // seconds of a stream like this
    play(seconds, { loss = 0, late = 0, frozen = 0, resent = 0, fps = 30, udp = !neko.tcpOnly, every = 2, hidden = false } = {}) {
      for (let at = 0; at < seconds; at += every) {
        total.time += every * 1000
        total.udp = udp
        total.received += 100 - loss; total.lost += loss
        total.samples += 96_000; total.concealed += 96_000 * (late + loss) / 100
        total.resent += resent; total.frozen += frozen; total.frames += fps * every
        network.add({ ...total }, hidden)
      }
    },
  }
}

test('steady loss moves the stream to TCP with a buffer, and says so', (t) => {
  const f = fixture(t)
  f.connected()
  f.play(60, { loss: 1 })
  assert.equal(f.neko.tcpOnly, false, 'a little loss is left alone')
  f.play(12, { loss: 8 })
  assert.equal(f.neko.tcpOnly, true)
  assert.equal(f.neko.buffer, 1000)
  assert.deepEqual(f.network.notice.value, { kind: 'tcp' })
  f.connected()
  f.play(600)
  assert.equal(f.neko.tcpOnly, true, 'it stays for the visit')
  assert.equal(f.neko.buffer, 1000, 'and so does its buffer')
  assert.equal(f.neko.switches, 1)
})

test('a single burst of loss changes nothing; bursts that keep coming do', (t) => {
  const f = fixture(t)
  f.connected()
  f.play(20)
  f.play(4, { loss: 60 })
  f.play(60)
  assert.equal(f.neko.tcpOnly, false)
  for (let i = 0; i < 5; i++) { f.play(2, { loss: 30 }); f.play(4) }
  assert.equal(f.neko.tcpOnly, true)
})

test('TCP that is no better than UDP is given up for the visit', (t) => {
  const f = fixture(t)
  f.connected()
  f.play(20, { loss: 10 })
  f.connected()
  f.play(8, { late: 50 })
  assert.equal(f.neko.tcpOnly, true, 'the first seconds do not count')
  f.play(12, { late: 40 })
  assert.equal(f.neko.tcpOnly, false)
  assert.equal(f.neko.buffer, null)
  assert.deepEqual(f.network.notice.value, { kind: 'slow', tcp: false })
  f.connected()
  f.play(120, { loss: 10 })
  assert.equal(f.neko.tcpOnly, false, 'no second try')
})

test('TCP that stutters, but less than UDP did, is kept with a bigger buffer', (t) => {
  // Too slow a network: over UDP no picture at all.
  const f = fixture(t)
  f.connected()
  f.play(20, { loss: 50, fps: 0 })
  f.connected()
  f.play(20, { late: 40, fps: 20 })
  assert.equal(f.neko.tcpOnly, true)
  assert.equal(f.neko.buffer, 2000)
  assert.deepEqual(f.network.notice.value, { kind: 'slow', tcp: true })
  f.network.notice.value = null
  f.play(60, { late: 40, fps: 20 })
  assert.equal(f.network.notice.value, null, 'said once')
  f.play(60, { late: 70, fps: 0 })
  assert.equal(f.neko.tcpOnly, false, 'it got worse than UDP was')
})

test('TCP that does not connect is given up, but not because the room is away', (t) => {
  const f = fixture(t)
  f.connected()
  f.play(20, { loss: 10 })
  assert.equal(f.timers.size, 1)
  const expire = () => { const [[id, fn]] = f.timers; f.timers.delete(id); fn() }
  f.neko.mediaState = undefined
  expire()
  assert.equal(f.neko.tcpOnly, true, 'no media connection yet: the room is not there')
  f.neko.mediaState = 'checking'
  expire()
  assert.equal(f.neko.tcpOnly, false)
  assert.deepEqual(f.network.notice.value, { kind: 'no-tcp' })
})

test('a failed media connection counts against TCP only if it never worked', (t) => {
  for (const worked of [false, true]) {
    const f = fixture(t)
    f.connected()
    f.play(20, { loss: 10 })
    if (worked) f.connected()
    f.neko.mediaState = undefined
    f.handlers.status('disconnected')
    f.handlers.closed('media connection failed')
    assert.equal(f.neko.tcpOnly, worked)
  }
})

test('stuttering raises the buffer step by step, and calm lowers it again', (t) => {
  const f = fixture(t)
  f.connected()
  f.play(16, { late: 20 })
  assert.equal(f.neko.buffer, 500)
  assert.deepEqual(f.network.notice.value, { kind: 'buffer', milliseconds: 500 })
  f.play(16, { late: 20 })
  assert.equal(f.neko.buffer, 1000)
  f.network.notice.value = null
  f.play(200)
  assert.equal(f.neko.buffer, 500)
  f.play(200)
  assert.equal(f.neko.buffer, null)
  assert.equal(f.network.notice.value, null, 'going back is silent')
  assert.equal(f.neko.switches, 0)
  f.play(16, { late: 20 })
  assert.equal(f.neko.buffer, 500, 'too early')
  f.play(200)
  assert.equal(f.neko.buffer, 500, 'so the next wait is longer')
  f.play(200)
  assert.equal(f.neko.buffer, null)
})

test('sound lost for good does not raise the buffer, late pictures do unless nobody sees them', (t) => {
  const f = fixture(t, { autoTcp: false })
  f.connected()
  f.play(60, { loss: 10 })
  assert.equal(f.neko.buffer, null)
  f.play(60, { frozen: 0.5 })
  assert.equal(f.neko.buffer, null, 'nothing was missing: a slow computer')
  f.play(60, { frozen: 0.5, resent: 5, hidden: true })
  assert.equal(f.neko.buffer, null)
  f.play(16, { frozen: 0.5, resent: 5 })
  assert.equal(f.neko.buffer, 500)
})

test('what is turned off or chosen by hand is left alone', (t) => {
  const off = fixture(t, { autoTcp: false, autoBuffer: false })
  off.connected()
  off.play(60, { loss: 10 }); off.play(60, { late: 20 })
  assert.deepEqual([off.neko.tcpOnly, off.neko.buffer, off.network.notice.value], [false, null, null])
  const manual = fixture(t, { tcpOnly: true, streamBuffer: 2000 })
  assert.equal(manual.neko.tcpOnly, true)
  manual.connected()
  manual.play(120, { late: 40 })
  assert.deepEqual([manual.neko.tcpOnly, manual.neko.buffer, manual.network.notice.value], [true, 2000, null])
  const already = fixture(t)
  already.connected()
  already.play(60, { loss: 10, udp: false })
  already.neko.offersTcp = false
  already.play(60, { loss: 10 })
  assert.equal(already.neko.switches, 0, 'on TCP already, or the room has none')
})

test('turning it off later, or Undo, ends what it did', (t) => {
  for (const end of ['settings', 'undo']) {
    const f = fixture(t)
    f.connected()
    f.play(20, { loss: 10 })
    f.connected()
    if (end === 'undo') f.network.undo()
    else f.network.configure({ ...defaults, autoTcp: false, autoBuffer: false })
    assert.deepEqual([f.neko.tcpOnly, f.neko.buffer], [false, null])
    f.connected()
    f.play(120, { loss: 10 })
    f.play(120, { late: 20 })
    assert.deepEqual([f.neko.tcpOnly, f.neko.buffer], [false, null])
  }
})

test('a device that slept is not a bad network', (t) => {
  const f = fixture(t)
  f.connected()
  for (let i = 0; i < 10; i++) { f.play(60, { loss: 80, every: 60 }); f.play(2) }
  assert.equal(f.neko.tcpOnly, false)
})

test('the statistics are read as Chrome and as Firefox report them', () => {
  const audio = { id: 'a', type: 'inbound-rtp', kind: 'audio', timestamp: 5, packetsReceived: 90, packetsLost: 10, totalSamplesReceived: 1000, concealedSamples: 50 }
  const video = { id: 'v', type: 'inbound-rtp', kind: 'video', nackCount: 7, totalFreezesDuration: 0.5, framesDecoded: 60 }
  const local = { id: 'l', type: 'local-candidate', protocol: 'tcp' }
  const report = (...entries) => new Map([audio, video, local, ...entries].map((entry) => [entry.id, entry]))
  const expected = { time: 5, udp: false, received: 90, lost: 10, samples: 1000, concealed: 50, resent: 7, frozen: 0.5, frames: 60 }
  const other = { id: 'o', type: 'candidate-pair', localCandidateId: 'x' }
  const pair = { id: 'p', type: 'candidate-pair', localCandidateId: 'l' }
  assert.deepEqual(readStreamStats(report(other, pair, { id: 't', type: 'transport', selectedCandidatePairId: 'p' })), expected)
  assert.deepEqual(readStreamStats(report(other, { ...pair, selected: true })), expected)
  assert.equal(readStreamStats(report(other)).udp, null)
  assert.equal(readStreamStats(new Map()), null)
})
