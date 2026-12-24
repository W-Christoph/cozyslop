// Minimal client for the neko v3 protocol: WebSocket signalling, one WebRTC
// peer for audio/video, and a data channel for low-latency input (the
// WebSocket carries input when there is no data channel).
// Based on demodesk/neko-client (Apache-2.0), without Vue or a state store.

import { Emitter } from './emitter'
import { applyStreamBuffer, normalizeStreamBuffer } from './streamBuffer'
import { readStreamStats, type StreamStats } from './streamStats'

export type NekoStatus = 'connecting' | 'connected' | 'disconnected'

export interface ScreenSize {
  width: number
  height: number
  rate: number
}

// An entry of the desktop's Downloads folder (neko's file transfer).
export interface DesktopFile {
  name: string
  type: 'file' | 'dir'
  size: number
}

export interface NekoEvents {
  status: (status: NekoStatus) => void
  // Fired when the connection ends without disconnect() being called.
  // reason is set when neko said why (e.g. the session was removed).
  closed: (reason?: string) => void
  stream: (stream: MediaStream) => void
  host: (hostId: string | undefined) => void
  screen: (size: ScreenSize) => void
  canHost: (canHost: boolean) => void
  // The desktop's clipboard changed; neko only tells the host.
  clipboard: (text: string) => void
  // The Downloads folder's content, on connect and whenever it changes. Our
  // server passes it on only with the upload right.
  files: (files: DesktopFile[]) => void
}

// Binary input opcodes (neko server/internal/webrtc/payload).
const OP_MOVE = 0x01
const OP_SCROLL = 0x02
const OP_KEY_DOWN = 0x03
const OP_KEY_UP = 0x04
const OP_BTN_DOWN = 0x05
const OP_BTN_UP = 0x06

// neko sends a heartbeat every 10s by default.
const STALE_TIMEOUT_MS = 25_000
// Match the server's upload allowance.
const UPLOAD_TIMEOUT_MS = 2 * 60 * 60 * 1_000

// "candidate:<foundation> <component> <transport> ...", with or without the
// SDP's "a=".
function isUdpCandidate(candidate: string | undefined) {
  return /^(?:a=)?candidate:\S+\s+\d+\s+udp\s/i.test(candidate ?? '')
}
const TCP_CANDIDATE = /^(?:a=)?candidate:\S+\s+\d+\s+tcp\s/im

interface Signal {
  sdp: string
  iceservers?: RTCIceServer[]
}

export class NekoClient extends Emitter<NekoEvents> {
  sessionId = ''
  hostId: string | undefined
  canHost = false
  screen: ScreenSize = { width: 1280, height: 720, rate: 30 }
  status: NekoStatus = 'disconnected'

  private ws?: WebSocket
  private path = ''
  private token = ''
  private audioOnly = false
  private streamBuffer: number | null = null
  private tcpOnly = false
  private tcpOffered = false
  private video = ''
  private peer?: RTCPeerConnection
  private channel?: RTCDataChannel
  private pendingCandidates: RTCIceCandidateInit[] = []
  private negotiation: Promise<void> = Promise.resolve()
  private lastMessage = 0
  private staleTimer?: number
  private heldButtons = new Set<number>()

  get isHost() {
    return this.sessionId !== '' && this.hostId === this.sessionId
  }

  // path is the room's neko prefix on our server, e.g. /neko/default.
  // video picks a capture pipeline (quality preset); with audioOnly, neko
  // sends no video track.
  connect(path: string, token: string, { audioOnly = false, video = '' } = {}) {
    this.teardown()
    this.setStatus('connecting')
    this.path = path
    this.token = token
    this.audioOnly = audioOnly
    this.video = video

    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:'
    const ws = new WebSocket(`${proto}//${location.host}${path}/api/ws?token=${encodeURIComponent(token)}`)
    this.ws = ws

    ws.onopen = () => {
      if (ws !== this.ws) return
      this.lastMessage = Date.now()
      this.staleTimer = window.setInterval(() => {
        if (ws === this.ws && Date.now() - this.lastMessage > STALE_TIMEOUT_MS) this.fail('connection timed out')
      }, 5_000)
      this.requestPeer()
    }
    ws.onmessage = (e) => {
      if (ws !== this.ws) return
      this.lastMessage = Date.now()
      const failed = () => { if (ws === this.ws) this.fail('desktop signalling failed') }
      try {
        const { event, payload } = JSON.parse(e.data)
        void this.onMessage(event, payload).catch(failed)
      } catch { failed() }
    }
    ws.onclose = () => { if (ws === this.ws) this.fail() }
  }

  disconnect() {
    this.teardown()
    this.setStatus('disconnected')
  }

  // Keep the preference across reconnects and apply changes without
  // interrupting playback. Auto restores the browser's own target.
  setStreamBuffer(milliseconds: number | null) {
    this.streamBuffer = normalizeStreamBuffer(milliseconds)
    for (const receiver of this.peer?.getReceivers() ?? []) {
      applyStreamBuffer(receiver, this.streamBuffer)
    }
  }

  // Media over TCP only, for networks that lose UDP packets: ICE sticks to a
  // UDP path that loses packets but still connects. neko and the relay
  // already offer TCP on the media port; the browser just never gets to see
  // or announce the UDP candidates. Takes a new peer connection, also while
  // one is on its way: the candidates it was sent are filtered already.
  setTcpOnly(tcpOnly: boolean) {
    if (tcpOnly === this.tcpOnly) return
    this.tcpOnly = tcpOnly
    if (this.ws?.readyState !== WebSocket.OPEN) return
    this.closePeer()
    this.setStatus('connecting')
    this.requestPeer()
  }

  // The room can be reached over TCP, as far as it told this browser.
  get offersTcp() {
    return this.tcpOffered
  }

  // The picture is not asked for.
  get soundOnly() {
    return this.audioOnly
  }

  // Of the media connection; undefined before there is one.
  get mediaState(): RTCPeerConnectionState | undefined {
    return this.peer?.connectionState
  }

  // How the stream has arrived so far, or null while there is none.
  async streamStats(): Promise<StreamStats | null> {
    const peer = this.peer
    if (peer?.connectionState !== 'connected') return null
    const report = await peer.getStats()
    return peer === this.peer ? readStreamStats(report) : null
  }

  // ---- control ---------------------------------------------------------

  requestControl() {
    this.send('control/request')
  }

  // Give up control, leaving the pointer at a position if one is given. That
  // move goes over the WebSocket like the release, so neko handles them in
  // this order. Input on the data channel is a connection of its own: a move
  // sent there can arrive after the release, and no longer counts.
  releaseControl(at?: { x: number; y: number }) {
    this.releaseButtons()
    if (at) this.send('control/move', at)
    this.send('control/release')
  }

  move(x: number, y: number) {
    this.input(OP_MOVE, 4, (v) => {
      v.setUint16(3, x)
      v.setUint16(5, y)
    }, 'control/move', { x, y })
  }

  scroll(deltaX: number, deltaY: number, controlKey = false) {
    this.input(OP_SCROLL, 5, (v) => {
      v.setInt16(3, deltaX)
      v.setInt16(5, deltaY)
      v.setUint8(7, controlKey ? 1 : 0)
    }, 'control/scroll', { delta_x: deltaX, delta_y: deltaY, control_key: controlKey })
  }

  // button: 1 = left, 2 = middle, 3 = right (X11 numbering)
  buttonDown(button: number) {
    this.heldButtons.add(button)
    this.input(OP_BTN_DOWN, 4, (v) => v.setUint32(3, button), 'control/buttondown', { code: button })
  }

  buttonUp(button: number) {
    if (!this.heldButtons.delete(button)) return
    this.input(OP_BTN_UP, 4, (v) => v.setUint32(3, button), 'control/buttonup', { code: button })
  }

  releaseButtons() {
    this.heldButtons.forEach((button) => this.buttonUp(button))
  }

  keyDown(keysym: number) {
    this.input(OP_KEY_DOWN, 4, (v) => v.setUint32(3, keysym), 'control/keydown', { keysym })
  }

  keyUp(keysym: number) {
    this.input(OP_KEY_UP, 4, (v) => v.setUint32(3, keysym), 'control/keyup', { keysym })
  }

  // Switch the running stream to another capture pipeline. renew starts a
  // new peer connection for it; needed when the new stream's frames are
  // bigger (see renewPeer).
  setVideo(id: string, { renew = false } = {}) {
    this.video = id
    if (renew && this.peer && !this.audioOnly) this.renewPeer()
    else this.send('signal/video', { selector: { type: 'exact', id } })
  }

  paste(text: string) {
    this.send('control/paste', { text })
  }

  // Ask for the Downloads folder's content again; it arrives as 'files'.
  requestFiles() {
    this.send('filetransfer/update')
  }

  // Where to download a file of the Downloads folder from. The address holds
  // this connection's token: it stops working when the connection ends.
  fileUrl(name: string) {
    return `${this.path}/api/filetransfer?token=${encodeURIComponent(this.token)}&filename=${encodeURIComponent(name)}`
  }

  // Upload files into the desktop's Downloads folder (neko's file transfer;
  // neko checks the upload right). Resolves when the upload finished.
  upload(files: File[], signal: AbortSignal, onProgress?: (fraction: number) => void): Promise<void> {
    if (!this.token) return Promise.reject(new Error('Not connected to the room.'))
    const form = new FormData()
    for (const f of files) form.append('files', f, f.name)
    return new Promise((resolve, reject) => {
      const xhr = new XMLHttpRequest()
      const finish = (error?: Error) => {
        signal.removeEventListener('abort', abort)
        if (error) reject(error)
        else resolve()
      }
      const abort = () => {
        xhr.abort()
        finish(new DOMException('Upload cancelled.', 'AbortError'))
      }
      xhr.open('POST', `${this.path}/api/filetransfer?token=${encodeURIComponent(this.token)}`)
      xhr.timeout = UPLOAD_TIMEOUT_MS
      xhr.upload.onprogress = (e) => {
        if (e.lengthComputable) onProgress?.(e.loaded / e.total)
      }
      xhr.onload = () => {
        if (xhr.status >= 200 && xhr.status < 300) finish()
        else if (xhr.status === 403) finish(new Error('You are not allowed to upload files.'))
        else finish(new Error(`Upload failed (${xhr.status}).`))
      }
      xhr.onerror = () => finish(new Error('Upload failed: connection lost.'))
      xhr.onabort = () => finish(new DOMException('Upload cancelled.', 'AbortError'))
      xhr.ontimeout = () => finish(new DOMException('Upload timed out.', 'TimeoutError'))
      signal.addEventListener('abort', abort, { once: true })
      if (signal.aborted) {
        abort()
        return
      }
      xhr.send(form)
    })
  }

  // ---- internals -------------------------------------------------------

  private async onMessage(event: string, payload: any) {
    switch (event) {
      case 'system/init':
        this.sessionId = payload.session_id
        this.updateProfile(payload.sessions?.[payload.session_id]?.profile)
        this.updateScreen(payload.screen_size)
        this.updateHost(payload.control_host)
        break
      case 'system/disconnect':
        this.fail(payload?.message ?? 'disconnected by server')
        break
      case 'signal/provide':
        await this.createPeer(payload as Signal)
        break
      case 'signal/offer':
        await this.answer((payload as Signal).sdp)
        break
      case 'signal/candidate':
        await this.addCandidate(payload)
        break
      case 'control/host':
        this.updateHost(payload)
        break
      case 'screen/updated': {
        const before = this.screen
        this.updateScreen(payload)
        if (this.screen.width > before.width || this.screen.height > before.height) this.renewPeer()
        break
      }
      case 'session/profile':
        if (payload.id === this.sessionId) this.updateProfile(payload)
        break
      case 'clipboard/updated':
        if (typeof payload?.text === 'string') this.emit('clipboard', payload.text)
        break
      case 'filetransfer/update': {
        const files: unknown[] = Array.isArray(payload?.files) ? payload.files : []
        this.emit('files', files.flatMap((f: any) => typeof f?.name === 'string' && (f.type === 'file' || f.type === 'dir')
          ? [{ name: f.name, type: f.type, size: Number(f.size) || 0 }] : []))
        break
      }
    }
  }

  // neko answers with signal/provide; asking again on the same session
  // replaces the peer connection.
  private requestPeer() {
    const selector = this.video ? { type: 'exact', id: this.video } : undefined
    this.send('signal/request', { video: { disabled: this.audioOnly, selector }, audio: {} })
  }

  // Swap the media connection for a new one; the WebSocket session, and with
  // it the remote, stays. Done whenever the frame size grows mid-stream:
  // Chrome's hardware H.264 decoder then shows garbage (the picture tiled
  // and squashed) until it is replaced, and a new peer gets a new decoder.
  private renewPeer() {
    if (!this.peer || this.audioOnly) return
    this.closePeer()
    this.setStatus('connecting')
    this.requestPeer()
  }

  private closePeer() {
    const peer = this.peer
    this.peer = undefined
    this.channel = undefined
    this.pendingCandidates = []
    this.negotiation = Promise.resolve()
    if (peer) {
      peer.onicecandidate = peer.onconnectionstatechange = null
      peer.ontrack = peer.ondatachannel = null
      peer.close()
    }
  }

  private async createPeer({ sdp, iceservers }: Signal) {
    // neko sends the new peer's candidates before its offer.
    const candidates = this.pendingCandidates
    this.closePeer()
    this.pendingCandidates = candidates
    this.setStatus('connecting')
    let peer: RTCPeerConnection
    try { peer = new RTCPeerConnection({ iceServers: iceservers ?? [] }) }
    catch { this.fail('media connection setup failed'); return }
    this.peer = peer

    peer.onicecandidate = (e) => {
      if (peer !== this.peer || !e.candidate) return
      // neko runs full ICE: it would check a UDP candidate of ours itself.
      if (this.tcpOnly && isUdpCandidate(e.candidate.candidate)) return
      this.send('signal/candidate', e.candidate.toJSON())
    }
    peer.onconnectionstatechange = () => {
      if (peer !== this.peer) return
      switch (peer.connectionState) {
        case 'connected':
          this.setStatus('connected')
          break
        case 'failed':
        case 'closed':
          this.fail('media connection failed')
          break
      }
    }
    peer.ontrack = (e) => {
      if (peer !== this.peer) return
      applyStreamBuffer(e.receiver, this.streamBuffer)
      if (!e.streams[0]) return
      // Sound only still gets an empty video track, and Chromium does not
      // start a video element until that track has a frame: no sound. Sound
      // only plays the audio track alone.
      if (this.audioOnly) {
        if (e.track.kind === 'audio') this.emit('stream', new MediaStream([e.track]))
        return
      }
      this.emit('stream', e.streams[0])
    }
    peer.ondatachannel = (e) => {
      if (peer !== this.peer) return
      this.channel = e.channel
      this.channel.binaryType = 'arraybuffer'
    }

    await this.answer(sdp)
  }

  private async addCandidate(candidate: RTCIceCandidateInit) {
    if (TCP_CANDIDATE.test(candidate.candidate ?? '')) this.tcpOffered = true
    if (this.tcpOnly && isUdpCandidate(candidate.candidate)) return
    const peer = this.peer
    const ufrag = candidate.usernameFragment ?? candidate.candidate?.match(/(?:^|\s)ufrag\s+(\S+)/)?.[1]
    if (!peer?.remoteDescription || (ufrag && !peer.remoteDescription.sdp.split(/\r?\n/).includes(`a=ice-ufrag:${ufrag}`))) {
      this.pendingCandidates.push(candidate)
      return
    }
    // Unusable candidates, including ones for an ended peer, are optional.
    await peer.addIceCandidate(candidate).catch(() => {})
  }

  private answer(sdp: string) {
    const peer = this.peer
    if (!peer) return Promise.resolve()
    // Offers on one peer must finish in order. A replacement gets a fresh
    // queue, so a closed peer cannot delay it or signal on its session.
    const negotiation = this.negotiation.then(async () => {
      if (peer !== this.peer) return
      try {
        // The relay writes its candidates into the offer.
        if (TCP_CANDIDATE.test(sdp)) this.tcpOffered = true
        const offer = this.tcpOnly ? sdp.split(/(?<=\n)/).filter(line => !isUdpCandidate(line)).join('') : sdp
        await peer.setRemoteDescription({ type: 'offer', sdp: offer })
        if (peer !== this.peer) return
        for (const c of this.pendingCandidates.splice(0)) {
          await peer.addIceCandidate(c).catch(() => {})
          if (peer !== this.peer) return
        }
        const answer = await peer.createAnswer()
        if (peer !== this.peer) return
        // Ask Chromium for stereo Opus.
        answer.sdp = answer.sdp?.replace(/(stereo=1;)?useinbandfec=1/, 'useinbandfec=1;stereo=1')
        await peer.setLocalDescription(answer)
        if (peer !== this.peer) return
        this.send('signal/answer', { sdp: answer.sdp })
      } catch {
        if (peer === this.peer) this.fail('media negotiation failed')
      }
    })
    this.negotiation = negotiation
    return negotiation
  }

  private updateHost(host: { has_host: boolean; host_id?: string } | undefined) {
    if (this.isHost && (!host?.has_host || host.host_id !== this.sessionId)) this.releaseButtons()
    this.hostId = host?.has_host ? host.host_id : undefined
    this.emit('host', this.hostId)
  }

  private updateScreen(size: ScreenSize | undefined) {
    if (!size) return
    this.screen = size
    this.emit('screen', size)
  }

  private updateProfile(profile: { can_host?: boolean } | undefined) {
    this.canHost = !!profile?.can_host
    this.emit('canHost', this.canHost)
  }

  private send(event: string, payload?: unknown) {
    if (this.ws?.readyState === WebSocket.OPEN) {
      this.ws.send(JSON.stringify({ event, payload }))
    }
  }

  // Input goes on the data channel when there is one: it skips the queue
  // behind other WebSocket messages and a lost packet only delays itself.
  // Without one (it failed, or media comes from a relay that has none) the
  // same event goes over the WebSocket, which neko handles alike.
  private input(op: number, length: number, write: (v: DataView) => void, event: string, payload: unknown) {
    if (this.channel?.readyState !== 'open') {
      this.send(event, payload)
      return
    }
    const buf = new ArrayBuffer(3 + length)
    const view = new DataView(buf)
    view.setUint8(0, op)
    view.setUint16(1, length)
    write(view)
    this.channel.send(buf)
  }

  private setStatus(status: NekoStatus) {
    if (this.status === status) return
    this.status = status
    this.emit('status', status)
  }

  private fail(reason?: string) {
    if (!this.ws) return // already torn down
    this.teardown()
    this.setStatus('disconnected')
    this.emit('closed', reason)
  }

  private teardown() {
    this.releaseButtons()
    window.clearInterval(this.staleTimer)
    if (this.ws) {
      this.ws.onopen = this.ws.onmessage = this.ws.onclose = null
      this.ws.close()
      this.ws = undefined
    }
    this.closePeer()
    this.sessionId = ''
    this.hostId = undefined
  }
}
