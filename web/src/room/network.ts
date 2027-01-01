// Watches how the stream arrives and helps on a bad network: over UDP that
// keeps losing packets it moves the stream to TCP, which sends them again,
// and when the stream keeps stuttering it has the browser hold more of it
// back. TCP is a try: it slows down on every lost packet, and on a network
// that loses very many it can be worse than UDP was (measured,
// docs/frontend.md); then the stream goes back. Both can be turned off in
// Settings › Stream, and what is chosen there by hand is left alone.
// It all ends with the visit.

import { signal } from '@preact/signals'
import type { NekoClient } from '../neko/client'
import { supportsStreamBuffer } from '../neko/streamBuffer'
import type { StreamStats } from '../neko/streamStats'

export interface NetworkOptions {
  tcpOnly: boolean
  streamBuffer: number | null
  autoTcp: boolean
  autoBuffer: boolean
}

// What was just done, to tell the user. slow: the stream stutters over TCP
// too, which is kept if it is still the better of the two.
export type NetworkNotice = { kind: 'tcp' | 'slow' } | { kind: 'buffer'; milliseconds: number }

const SAMPLE_MS = 2_000
// After (re)connecting or a change the first samples say little: the stream
// starts, or the buffer fills. TCP on a bad network takes longer to do so.
const SETTLE_SAMPLES = 3
const TCP_SETTLE_SAMPLES = 5
// The last 30 seconds are looked at. A single burst (someone walks past the
// router, a download starts) is one bad sample and changes nothing.
const WINDOW = 15
const BAD_SHARE = 0.03 // of the packets lost, or of the sound made up, in a sample
const LOSSY_SAMPLES = 5 // of the window: 10 seconds, or bursts that keep coming
const STUTTERS = 4
const FROZEN_SECONDS = 0.2
const BUFFERS = [500, 1_000, 2_000] // the automatic sizes, smallest first
// Over TCP everything waits while lost data is sent again: some buffer from
// the start saves the first interruptions.
const TCP_BUFFER = 1_000
// Without a stutter for this long, the buffer shrinks a step. Each time that
// turns out to be too early, the wait doubles.
const CALM_MS = 3 * 60_000
const CALM_MAX_MS = 60 * 60_000
// A network can block TCP on the media port; UDP is back after this.
const TCP_CONNECT_MS = 10_000

interface Sample {
  loss: number // share of the sound's packets
  stuttered: boolean
  // How bad it was: the share of the sound made up, and 1 more for a picture
  // that stood still.
  trouble: number
}

const average = (window: Sample[], of: 'loss' | 'trouble') => window.reduce((sum, sample) => sum + sample[of], 0) / window.length

export class StreamNetwork {
  // What was turned on here, not by the setting.
  readonly tcp = signal(false)
  readonly buffer = signal<number | null>(null)
  readonly notice = signal<NetworkNotice | null>(null)
  // How the stream arrives, for the settings; null while it does not.
  readonly now = signal<{ udp: boolean | null; loss: number } | null>(null)

  private options: NetworkOptions = { tcpOnly: false, streamBuffer: null, autoTcp: false, autoBuffer: false }
  private undone = false // the user took a change back: leave it alone
  private tcpFailed = false // not tried again on this visit
  private udpTrouble = 0 // what TCP has to be better than
  private toldSlow = false
  private connected = false // this connection, at some point
  private last: StreamStats | null = null
  private window: Sample[] = []
  private settling = SETTLE_SAMPLES
  private calmSince = 0
  private calmFor = CALM_MS
  private shrunk = false
  private timer?: number
  private tcpTimer?: number
  private offs: (() => void)[]

  constructor(private neko: NekoClient) {
    this.offs = [
      neko.on('status', (status) => {
        this.restart()
        window.clearInterval(this.timer)
        window.clearTimeout(this.tcpTimer)
        if (status === 'connected') {
          this.connected = true
          this.timer = window.setInterval(() => { void this.measure() }, SAMPLE_MS)
        } else if (status === 'connecting') {
          this.connected = false
          this.awaitTcp()
        }
        if (status !== 'connected') this.now.value = null
      }),
      // Not when it worked before: then the network itself went away.
      neko.on('closed', (reason) => { if (reason === 'media connection failed' && !this.connected) this.leaveTcp() }),
    ]
  }

  dispose() {
    this.offs.forEach((off) => off())
    window.clearInterval(this.timer)
    window.clearTimeout(this.tcpTimer)
  }

  // The settings. Turning automation off, or choosing by hand, also ends what
  // it did.
  configure(options: NetworkOptions) {
    this.options = options
    if (!options.autoTcp || options.tcpOnly) this.tcp.value = false
    if (!options.autoBuffer || options.streamBuffer !== null) this.buffer.value = null
    this.apply()
  }

  // Back to how it was, for the rest of the visit.
  undo() {
    this.undone = true
    this.tcp.value = false
    this.buffer.value = null
    this.notice.value = null
    this.apply()
  }

  // One look at the stream, SAMPLE_MS after the one before. hidden: nobody
  // sees the picture.
  add(stats: StreamStats, hidden = false) {
    const last = this.last
    this.last = stats
    const elapsed = last ? stats.time - last.time : 0
    // The first one, or the tab or the whole device slept in between.
    if (!last || elapsed <= 0 || elapsed > 3 * SAMPLE_MS) return
    if (this.settling > 0) {
      this.settling--
      return
    }
    const lost = Math.max(0, stats.lost - last.lost)
    const packets = stats.received - last.received + lost
    const samples = stats.samples - last.samples
    const loss = packets > 0 ? lost / packets : 0
    const madeUp = samples > 0 ? (stats.concealed - last.concealed) / samples : 0
    // Sound that is lost for good does not come back with a buffer; sound
    // that is late does. The picture also stands still on a slow computer:
    // only with packets missing is it the network. Hidden tabs do not draw.
    const stuttered = (madeUp >= BAD_SHARE && loss < BAD_SHARE)
      || (!hidden && stats.resent > last.resent && stats.frozen - last.frozen >= FROZEN_SECONDS)
    const still = !hidden && stats.frames - last.frames < 2
    this.window = [...this.window, { loss, stuttered, trouble: madeUp + (still ? 1 : 0) }].slice(-WINDOW)
    this.now.value = { udp: stats.udp, loss: average(this.window, 'loss') }
    if (stuttered || !this.calmSince) this.calmSince = stats.time
    this.decide(stats)
  }

  private decide({ time, udp }: StreamStats) {
    if (this.undone) return
    const { tcpOnly, streamBuffer, autoTcp, autoBuffer } = this.options
    const lossy = this.window.filter((sample) => sample.loss >= BAD_SHARE).length
    const stutters = this.window.filter((sample) => sample.stuttered).length
    const mayBuffer = autoBuffer && streamBuffer === null && supportsStreamBuffer()
    if (this.tcp.value) {
      if (stutters < STUTTERS) return
      if (average(this.window, 'trouble') >= this.udpTrouble) this.leaveTcp({ kind: 'slow' })
      else if (!this.toldSlow) {
        this.toldSlow = true
        this.notice.value = { kind: 'slow' }
        if (mayBuffer) this.setBuffer(BUFFERS[BUFFERS.length - 1])
      }
      return
    }
    if (autoTcp && !tcpOnly && !this.tcpFailed && udp !== false && this.neko.offersTcp && lossy >= LOSSY_SAMPLES) {
      this.tcp.value = true
      this.udpTrouble = average(this.window, 'trouble')
      if (mayBuffer) this.buffer.value = Math.max(this.buffer.value ?? 0, TCP_BUFFER)
      this.notice.value = { kind: 'tcp' }
      this.apply()
      return
    }
    if (!mayBuffer) return
    const step = this.buffer.value === null ? -1 : BUFFERS.indexOf(this.buffer.value)
    if (stutters >= STUTTERS && step < BUFFERS.length - 1) {
      if (this.shrunk) this.calmFor = Math.min(this.calmFor * 2, CALM_MAX_MS)
      this.shrunk = false
      this.setBuffer(BUFFERS[step + 1])
      this.notice.value = { kind: 'buffer', milliseconds: BUFFERS[step + 1] }
    } else if (step >= 0 && time - this.calmSince >= this.calmFor) {
      this.shrunk = true
      this.setBuffer(step > 0 ? BUFFERS[step - 1] : null)
    }
  }

  private setBuffer(milliseconds: number | null) {
    this.buffer.value = milliseconds
    this.apply()
    this.restart()
  }

  private async measure() {
    const stats = await this.neko.streamStats().catch(() => null)
    if (stats) this.add(stats, document.hidden || this.neko.soundOnly)
  }

  private apply() {
    this.neko.setStreamBuffer(this.options.streamBuffer ?? this.buffer.value)
    this.neko.setTcpOnly(this.options.tcpOnly || this.tcp.value)
  }

  private restart() {
    this.last = null
    this.window = []
    this.settling = this.tcp.value ? TCP_SETTLE_SAMPLES : SETTLE_SAMPLES
    this.calmSince = 0
  }

  private awaitTcp() {
    if (!this.tcp.value) return
    this.tcpTimer = window.setTimeout(() => {
      // No media connection yet: it is the room that is not there.
      if (this.neko.mediaState) this.leaveTcp()
      else this.awaitTcp()
    }, TCP_CONNECT_MS)
  }

  // Without a word when the network does not let TCP through: nobody can do
  // anything about it, and the stream is as it was.
  private leaveTcp(why: NetworkNotice | null = null) {
    if (!this.tcp.value) return
    this.tcpFailed = true
    this.tcp.value = false
    this.buffer.value = null
    this.notice.value = why
    this.apply()
  }
}
