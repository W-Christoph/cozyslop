// State of one joined room, kept in sync with the server socket and the
// room's neko connection. Components read the signals and call the actions;
// they never talk to the sockets directly.

import { batch, computed, signal } from '@preact/signals'
import { refreshMe } from '../app/state'
import { parseStream } from '../components/room/admin/streamOptions'
import { NekoClient, type DesktopFile, type NekoStatus } from '../neko/client'
import { Emitter } from '../neko/emitter'
import { StreamNetwork } from './network'
import { avatarOf, matchedPingNames } from './people'
import type { ChatMessage, KickReason, Rights, RoomSettings, RoomVpn, VpnCheck, VpnServer, ServerMessage, User, WatchMark, WatchMine, WatchPlaying, WatchProposal } from './protocol'
import { RoomSocket } from './socket'
import { countryName, readPlace } from './vpn'

// Reconnecting the stream backs off from 1.5 s to 30 s; after a few failed
// attempts in a row the user is told instead of seeing endless "connecting".
const NEKO_RETRY_MS = 1_500
const NEKO_RETRY_MAX_MS = 30_000
const NEKO_FAILURES_BEFORE_NOTICE = 3
const NEKO_FAILURE_NOTICE = "Can't connect to the room's video. Your network may be blocking it; still trying."
const TYPING_TIMEOUT_MS = 3_000
const NOTICE_MS = 5_000

const noRights: Rights = { admin: false, trusted: false, remote: false, image: false, upload: false }

export interface DesktopUpload {
  state: 'idle' | 'uploading' | 'done' | 'error'
  progress: number // 0..1
  message: string
}

// A frame of the stream (a data: URL) and where on the page it was shown.
export interface Picture {
  image: string
  rect: { left: number; top: number; width: number; height: number }
}

// What the screen (RemoteScreen) does for the rest of the room.
export interface Screen {
  grabPicture: () => Picture | null
  play: () => void // from a click, for browsers that wait for one
  focus: () => void // typing goes to the desktop
}

export interface Kick {
  reason: KickReason
  bannedUntil?: number | null // unix seconds; null = forever
}

// A message of the chat being edited: the text so far, and why the server did
// not take it.
export interface ChatEdit {
  id: number
  body: string
  saving: boolean
  error: string
}

export interface RoomEvents {
  // The server's state of the room replaced ours, on joining and after a lost
  // connection. missed: messages of others that came in between.
  welcome: (missed: number) => void
  // A message as it comes in: not the history of a welcome, an edit or a deletion.
  message: (message: ChatMessage) => void
  joined: (user: User) => void
  left: (user: User) => void
}

export class RoomStore extends Emitter<RoomEvents> {
  readonly neko = new NekoClient()
  readonly network = new StreamNetwork(this.neko)

  // connection
  readonly server = signal<'connecting' | 'connected'>('connecting')
  readonly video = signal<NekoStatus>('disconnected')
  readonly stream = signal<MediaStream | null>(null)
  readonly error = signal<string | null>(null) // why there is no stream
  // Something the server refused, for a few seconds under the chat.
  readonly notice = signal<{ text: string } | null>(null)
  readonly kicked = signal<Kick | null>(null)
  // The server says the room's desktop is gone; it says when it is back.
  readonly desktopOffline = signal(false)

  // room
  readonly self = signal<User | null>(null)
  readonly rights = signal<Rights>(noRights)
  readonly settings = signal<RoomSettings | null>(null)
  readonly users = signal<ReadonlyMap<string, User>>(new Map())
  readonly chat = signal<readonly ChatMessage[]>([])
  readonly typing = signal<ReadonlySet<string>>(new Set()) // identity keys
  // What is written in the chat box and not sent yet, or sent and refused.
  readonly chatDraft = signal('')
  // Closed once the change is in the chat.
  readonly chatEdit = signal<ChatEdit | null>(null)
  readonly editing = computed(() => this.chatEdit.value?.id ?? null)
  // Where this visit started in the chat: after the last message that was
  // there at the first welcome (after: null if there was none). The room's
  // chat is not kept for long, so that is what is worth marking.
  readonly joined = signal<{ after: number | null; time: number } | null>(null)
  // Where this tab was last left for another tab or window, once others
  // wrote while it was away (a line in the chat view, like joined).
  readonly away = signal<{ after: number | null; time: number } | null>(null)
  private leftAt: { after: number | null; time: number } | null = null
  private welcomed = false
  readonly remoteHolder = signal<string | null>(null) // identity key
  readonly windowTitle = signal('') // of the window in front on the desktop
  readonly watchPlaying = signal<WatchPlaying | null>(null) // the watchlog's episode playing
  readonly watchMine = signal<WatchMine | null>(null) // where it stands for me
  readonly watchProposal = signal<WatchProposal | null>(null) // to mark one watched
  readonly restartAvailable = signal(false)
  readonly restarting = signal<string | null>(null) // nickname
  readonly restartError = signal('')
  // The VPN the room's browsing goes through; null: there is none to pick.
  readonly vpn = signal<RoomVpn | null>(null)
  readonly vpnPending = signal<string | null>(null) // what is switched to here, until the server has
  readonly vpnServers = signal<Readonly<Record<string, readonly VpnServer[]>>>({}) // by country ("mullvad:SE"), as far as they were asked for
  readonly vpnTesting = signal('') // the place whose servers are pinged for this tab
  private vpnTestNext: string[] = [] // the places after that
  readonly vpnCheck = signal<VpnCheck | null>(null) // of the server in use, asked for in this tab
  readonly vpnError = signal('')

  // remote, as neko sees this tab
  readonly isHost = signal(false)

  // local playback: paused = no stream at all; audioOnly = sound without video
  readonly paused = signal(false)
  // The browser plays nothing until someone clicks (Screen.play).
  readonly blocked = signal(false)
  readonly desktopUpload = signal<DesktopUpload>({ state: 'idle', progress: 0, message: '' })
  // The desktop's Downloads folder; empty without the upload right.
  readonly desktopFiles = signal<readonly DesktopFile[]>([])
  readonly audioOnly = signal(false) // the setting Sound only, or listening
  // Listen in the chat view: sound only for now, without the setting. Ends
  // with watching or pausing; play then means the whole stream again.
  readonly listening = signal(false)
  private soundOnly = false // the setting (Settings › Stream)
  // The last still of the desktop the server sent (a data: URL), while there
  // is no picture: paused, or sound only. Until the first one comes, the
  // last frame of the stream.
  readonly preview = signal<{ image: string; time: number } | null>(null)
  // The screen, while it is shown. The picture it grabs as the stream goes
  // away is kept in lastPicture for the chat view's preview to shrink from
  // (StreamPreview takes it).
  screen: Screen | null = null
  lastPicture: (Picture & { time: number }) | null = null

  readonly selfKey = computed(() => this.self.value?.key ?? null)
  // The nicknames as mentions write them. The same set until one of them
  // changes: every message with a mention in it depends on it.
  private names: ReadonlySet<string> = new Set()
  readonly mentionNames = computed(() => {
    const names = matchedPingNames(this.users.value)
    if (names.size !== this.names.size || [...names].some((name) => !this.names.has(name))) this.names = names
    return this.names
  })

  private socket: RoomSocket
  private offs: (() => void)[] = []
  private nekoRetry?: number
  private uploadReset?: number
  private uploadController?: AbortController
  // Deletions and plays the server has not answered yet, oldest first.
  private fileActions: { action: 'delete' | 'play'; name: string; ref: number; done: (error: string) => void }[] = []
  private filesOpen = false
  // Chat messages the server has not answered yet, by ref. after is the
  // newest message there was: the message itself is newer.
  private sending = new Map<number, { body: string; after: number }>()
  private lastRef = 0
  // Whose messages say themselves why the server refused them, by ref; the
  // reason of any other is a notice.
  private refusals = new Map<number, (reason: string) => void>()
  private noticeTimer?: number
  private returned = '' // what the draft starts with that was refused
  private nekoRetryMs = NEKO_RETRY_MS
  private nekoFailures = 0
  private typingTimers = new Map<string, number>()

  constructor(
    readonly room: string,
    access?: string, // temporary access invite code
    { audioOnly = false, autoConnect = true } = {},
  ) {
    super()
    this.soundOnly = this.audioOnly.value = audioOnly
    this.socket = new RoomSocket(room, access, autoConnect)
    const neko = this.neko
    this.offs.push(
      this.socket.on('open', () => (this.server.value = 'connected')),
      this.socket.on('close', () => {
        this.server.value = 'connecting'
        this.error.value = null
        window.clearTimeout(this.nekoRetry)
        this.failFileActions()
        this.refusals.clear()
        this.vpnPending.value = null
        this.vpnTesting.value = ''
        this.vpnCheck.value = null
        this.failEdit('The connection was lost before this was saved.')
        // The server drops our neko member with the socket; a new token
        // comes after reconnecting.
        neko.disconnect()
      }),
      this.socket.on('message', (msg) => this.onMessage(msg)),
      neko.on('status', (s) => {
        this.video.value = s
        if (s === 'connected') {
          this.restarting.value = null
          if (this.error.value === NEKO_FAILURE_NOTICE) this.error.value = null
          this.nekoRetryMs = NEKO_RETRY_MS
          this.nekoFailures = 0
        }
        if (s === 'disconnected') this.isHost.value = false
      }),
      neko.on('stream', (s) => (this.stream.value = s)),
      neko.on('host', () => (this.isHost.value = neko.isHost)),
      neko.on('files', (files) => (this.desktopFiles.value = this.rights.value.upload ? files : [])),
      neko.on('closed', () => {
        if (this.paused.value) return
        // The token may be stale (neko restarted, session removed): ask for
        // a new one rather than retrying the old one.
        this.retryNekoToken()
      }),
    )
  }

  connect() {
    this.socket.connect()
  }

  dispose() {
    this.cancelDesktopUpload()
    this.failFileActions()
    window.clearTimeout(this.nekoRetry)
    window.clearTimeout(this.uploadReset)
    window.clearTimeout(this.noticeTimer)
    this.typingTimers.forEach((t) => window.clearTimeout(t))
    this.offs.forEach((off) => off())
    this.network.dispose()
    this.socket.close()
    this.neko.disconnect()
  }

  // ---- actions -------------------------------------------------------------

  sendChat(body: string) {
    const ref = ++this.lastRef
    this.sending.set(ref, { body, after: Math.max(0, ...this.chat.value.map((m) => m.id)) })
    this.socket.send({ type: 'chat_send', body, ref })
  }

  // Puts a message that did not get into the chat back in the box: after
  // others that came back, before what was written since.
  private returnChat(ref: number) {
    const message = this.sending.get(ref)
    if (!message) return
    this.sending.delete(ref)
    const draft = this.chatDraft.value
    const before = this.returned && draft.startsWith(this.returned) ? this.returned : ''
    const since = draft.slice(before.length).replace(/^\n/, '')
    this.returned = before ? `${before}\n${message.body}` : message.body
    this.chatDraft.value = since ? `${this.returned}\n${since}` : this.returned
  }

  // After a lost connection: what is in the history arrived, the rest did not.
  private settleSending(history: readonly ChatMessage[]) {
    const mine = history.filter((m) => m.author === this.selfKey.value && m.type === 'text')
    for (const [ref, { body, after }] of [...this.sending]) {
      const at = mine.findIndex((m) => m.id > after && m.body === body)
      if (at < 0) this.returnChat(ref)
      else {
        mine.splice(at, 1)
        this.sending.delete(ref)
      }
    }
  }

  startEdit(id: number) {
    const message = this.chat.value.find((m) => m.id === id)
    if (message) this.chatEdit.value = { id, body: message.body, saving: false, error: '' }
  }

  writeEdit(body: string) {
    if (this.chatEdit.value) this.chatEdit.value = { ...this.chatEdit.value, body }
  }

  cancelEdit() {
    this.chatEdit.value = null
  }

  // The editor stays open until the server has the change: it keeps the text
  // when the server refuses it or the connection is lost.
  saveEdit() {
    const edit = this.chatEdit.value
    const body = edit?.body.replace(/^\n+|\n+$/g, '')
    if (!edit || edit.saving || !body?.trim()) return
    if (this.chat.value.some((m) => m.id === edit.id && m.body === body)) { this.cancelEdit(); return } // nothing to change
    if (this.server.value !== 'connected') return
    this.chatEdit.value = { ...edit, body, saving: true, error: '' }
    const ref = ++this.lastRef
    this.refusals.set(ref, (reason) => { if (this.chatEdit.value?.id === edit.id) this.failEdit(reason) })
    this.socket.send({ type: 'chat_edit', id: edit.id, body, ref })
  }

  private failEdit(error: string) {
    if (this.chatEdit.value?.saving) this.chatEdit.value = { ...this.chatEdit.value, saving: false, error }
  }

  deleteChat(id: number) {
    this.socket.send({ type: 'chat_delete', id })
  }

  // Under the chat, for a few seconds.
  notify(text: string) {
    window.clearTimeout(this.noticeTimer)
    this.notice.value = { text }
    this.noticeTimer = window.setTimeout(() => { this.notice.value = null }, NOTICE_MS)
  }

  setTyping(typing: boolean) {
    this.socket.send({ type: 'typing', typing })
  }

  setActive(active: boolean) {
    this.socket.send({ type: 'activity', active })
  }

  // For the watchlog: the stream runs in this tab, with its picture.
  setWatching(watching: boolean) {
    this.socket.send({ type: 'watching', watching })
  }

  setMuted(muted: boolean, paused: boolean, listening: boolean) {
    this.socket.send({ type: 'muted', muted, paused, listening })
  }

  whisper(to: string, body: string) {
    this.socket.send({ type: 'whisper', to, body })
  }

  // Says ahead whether the episode playing is marked for me; shown at once.
  markWatch(mark: WatchMark) {
    if (this.watchMine.value) this.watchMine.value = { ...this.watchMine.value, mark }
    this.socket.send({ type: 'watch_mark', mark })
  }

  // The watchlog's suggestion: say whether I watched it, have the episodes
  // before it I have not marked marked with my yes (or not), change the
  // episode or the show (an AniList id).
  answerWatch(id: number, checked: boolean) {
    this.socket.send({ type: 'watch_answer', id, checked })
  }

  setWatchEarlier(id: number, earlier: boolean) {
    this.socket.send({ type: 'watch_earlier', id, earlier })
  }

  setWatchEpisode(id: number, episode: number) {
    this.socket.send({ type: 'watch_episode', id, episode })
  }

  // Which show the episode playing is of: remembered for its other episodes.
  linkWatch(animeId: number) {
    this.socket.send({ type: 'watch_link', animeId })
  }

  answerWatchSite(anime: boolean) {
    this.socket.send({ type: 'watch_site', checked: anime })
  }

  setWatchAnime(id: number, animeId: number) {
    this.socket.send({ type: 'watch_anime', id, animeId })
  }

  // Opens an episode of a show on the watchlog in the desktop's Firefox,
  // where the show is watched.
  openWatch(animeId: number, episode: number) {
    this.socket.send({ type: 'watch_open', animeId, episode })
  }

  takeRemote() {
    this.neko.requestControl()
  }

  // Release the remote. With center the pointer is moved to the middle of
  // the screen first.
  dropRemote(center = false) {
    const { width, height } = this.neko.screen
    this.neko.releaseControl(center ? { x: Math.round(width / 2), y: Math.round(height / 2) } : undefined)
  }

  // Stop receiving the stream entirely (the room stays joined). Ends
  // listening too.
  pause() {
    if (!this.paused.value && !this.audioOnly.value) this.keepPicture()
    this.paused.value = true
    window.clearTimeout(this.nekoRetry)
    this.neko.disconnect()
    this.listening.value = false
    this.applyAudioOnly()
    this.connectFiles()
  }

  // Sound only until watch or pause, whatever the setting.
  listen() {
    this.listening.value = true
    this.applyAudioOnly()
    this.resume()
  }

  // The stream as the setting has it: the picture too, unless Sound only.
  watch() {
    this.listening.value = false
    this.applyAudioOnly()
    this.resume()
  }

  // The play/pause button: play is always the stream, never listening.
  togglePlayback() {
    if (this.paused.value || this.listening.value) this.watch()
    else this.pause()
  }

  resume() {
    if (!this.paused.value) return
    this.paused.value = false
    // Sound only still shows the still until the picture is back.
    if (!this.audioOnly.value) this.preview.value = null
    this.socket.send({ type: 'neko_token' })
  }

  // The stream's last frame, before it goes: the preview until the server's
  // first still.
  private keepPicture() {
    const picture = this.screen?.grabPicture()
    if (!picture) return
    const time = Date.now()
    this.lastPicture = { ...picture, time }
    this.preview.value = { image: picture.image, time }
  }

  // The tab or its window lost the focus (away) or got it back. The line
  // moves only when someone else wrote meanwhile.
  setAway(away: boolean) {
    if (away) {
      this.leftAt ??= { after: this.chat.value.at(-1)?.id ?? null, time: Date.now() }
      return
    }
    const left = this.leftAt
    this.leftAt = null
    if (!left) return
    const chat = this.chat.value
    const start = left.after === null ? 0 : chat.findIndex((message) => message.id === left.after) + 1
    if (start === 0 && left.after !== null) return // cleared from the chat meanwhile
    if (chat.slice(start).some((message) => message.author !== this.selfKey.value)) this.away.value = left
  }

  // Ask for a still of the desktop; the answer replaces preview.
  requestPreview() {
    this.socket.send({ type: 'preview' })
  }

  // The setting Sound only; switching reconnects the stream.
  setAudioOnly(audioOnly: boolean) {
    this.soundOnly = audioOnly
    this.applyAudioOnly()
  }

  private applyAudioOnly() {
    const audioOnly = this.soundOnly || this.listening.value
    if (audioOnly === this.audioOnly.value) return
    if (audioOnly && !this.paused.value) this.keepPicture()
    this.audioOnly.value = audioOnly
    if (!audioOnly && !this.paused.value) this.preview.value = null
    if (!this.paused.value) {
      this.neko.disconnect()
      this.socket.send({ type: 'neko_token' })
    }
  }

  // Admins: take the remote away from whoever holds it.
  resetRemote() {
    this.socket.send({ type: 'remote_reset' })
  }

  // Upload files into the room desktop's Downloads folder; progress and the
  // outcome are in desktopUpload.
  async uploadToDesktop(files: File[]) {
    if (files.length === 0 || this.desktopUpload.value.state === 'uploading') return
    window.clearTimeout(this.uploadReset)
    const set = (state: DesktopUpload['state'], progress: number, message: string) =>
      (this.desktopUpload.value = { state, progress, message })
    const controller = new AbortController()
    this.uploadController = controller
    const what = files.length === 1 ? files[0].name : `${files.length} files`
    set('uploading', 0, `Uploading ${what}…`)
    try {
      if (!this.rights.value.upload) throw new Error('You are not allowed to upload files.')
      await this.neko.upload(files, controller.signal, (p) => {
        if (this.uploadController === controller) set('uploading', p, `Uploading ${what}… ${Math.round(p * 100)}%`)
      })
      if (this.uploadController !== controller) return
      set('done', 1, `Uploaded ${what} to Downloads.`)
      // neko lists a file when it appears, before its content is there: ask
      // again so the list shows its size.
      this.neko.requestFiles()
    } catch (e) {
      if (this.uploadController !== controller) return
      set('error', 0, e instanceof Error ? e.message : 'Upload failed.')
    }
    this.uploadController = undefined
    this.resetDesktopUploadLater()
  }

  cancelDesktopUpload() {
    const controller = this.uploadController
    if (!controller) return
    this.uploadController = undefined
    controller.abort()
    this.desktopUpload.value = { state: 'error', progress: 0, message: 'Upload cancelled.' }
    this.resetDesktopUploadLater()
  }

  restart() {
    this.restartError.value = ''
    if (this.server.value !== 'connected') { this.restartError.value = 'Not connected to the room.'; return }
    const ref = ++this.lastRef
    this.refusals.set(ref, (reason) => { this.restartError.value = reason })
    this.socket.send({ type: 'restart', ref })
  }

  // Switch the room's browsing to a country, a city, a server or no VPN (''),
  // for everyone. The same place again is for a server that is nearer, as
  // tested since.
  switchVpn(choice: string) {
    this.vpnError.value = ''
    if (this.server.value !== 'connected') { this.vpnError.value = 'Not connected to the room.'; return }
    if (choice === this.vpn.value?.choice && !readPlace(choice).country) return
    this.vpnPending.value = choice
    const ref = ++this.lastRef
    this.refusals.set(ref, (reason) => { this.vpnPending.value = null; this.vpnError.value = reason })
    this.socket.send({ type: 'vpn', choice, ref })
  }

  listVpnServers(country: string) {
    this.socket.send({ type: 'vpn_servers', choice: country })
  }

  // Measure how far the servers in a place are, then those in the next.
  testVpns(place: string, ...next: string[]) {
    this.vpnError.value = ''
    if (this.server.value !== 'connected') { this.vpnError.value = 'Not connected to the room.'; return }
    this.vpnTesting.value = place
    this.vpnTestNext = next
    const ref = ++this.lastRef
    this.refusals.set(ref, (reason) => { this.vpnTesting.value = ''; this.vpnError.value = reason })
    this.socket.send({ type: 'vpn_test', choice: place, ref })
  }

  // Count the packets the connection to the VPN's server loses.
  checkVpn() {
    this.vpnError.value = ''
    const server = this.vpn.value?.server?.id
    if (this.server.value !== 'connected' || !server) { this.vpnError.value = 'Not connected to the room.'; return }
    const was = this.vpnCheck.value
    this.vpnCheck.value = { server, packets: 200, lost: [], ping: 0, done: false }
    const ref = ++this.lastRef
    this.refusals.set(ref, (reason) => { this.vpnCheck.value = was; this.vpnError.value = reason })
    this.socket.send({ type: 'vpn_check', ref })
  }

  private setVpn(vpn: RoomVpn | null) {
    const was = this.vpn.value
    this.vpn.value = vpn
    if (vpn?.server?.id !== this.vpnCheck.value?.server) this.vpnCheck.value = null
    if (vpn?.choice === this.vpnPending.value) this.vpnPending.value = null
    // Nothing on the desktop says why pages stop loading.
    if (vpn?.state === 'down' && was && (was.state !== 'down' || was.choice !== vpn.choice) && this.rights.value.remote) {
      this.notify('The VPN does not answer, so websites do not load. Pick another one.')
    }
  }

  private resetDesktopUploadLater() {
    window.clearTimeout(this.uploadReset)
    this.uploadReset = window.setTimeout(() => {
      this.desktopUpload.value = { state: 'idle', progress: 0, message: '' }
    }, 5_000)
  }

  // The Files window is open. The list comes over the stream's connection;
  // while paused there is one without a stream for it.
  setFilesOpen(open: boolean) {
    this.filesOpen = open
    if (open) this.connectFiles()
    else if (this.paused.value) this.neko.disconnect()
  }

  private connectFiles() {
    if (this.filesOpen && this.paused.value) this.socket.send({ type: 'neko_token' })
  }

  // List the desktop's Downloads folder again.
  refreshDesktopFiles() {
    if (!this.neko.requestFiles()) this.connectFiles()
  }

  desktopFileUrl(name: string) {
    return this.neko.fileUrl(name)
  }

  // Delete a file of the Downloads folder, or play it on the desktop (in
  // VLC, fullscreen). Resolves with what went wrong; '' if nothing did.
  desktopFileAction(action: 'delete' | 'play', name: string): Promise<string> {
    if (this.server.value !== 'connected') return Promise.resolve('Not connected to the room.')
    return new Promise((done) => {
      const ref = ++this.lastRef
      this.fileActions.push({ action, name, ref, done })
      this.refusals.set(ref, (reason) => {
        this.fileActions = this.fileActions.filter((a) => a.ref !== ref)
        done(reason)
      })
      this.socket.send({ type: `file_${action}`, name, ref })
    })
  }

  private failFileActions() {
    for (const { done } of this.fileActions.splice(0)) done('Connection lost.')
  }

  private setRights(rights: Rights) {
    const had = this.rights.value.upload
    this.rights.value = rights
    if (!rights.upload) {
      this.cancelDesktopUpload()
      this.desktopFiles.value = []
    } else if (!had) {
      // The list only came with the connection if the right was there then.
      this.neko.requestFiles()
    }
  }

  private retryNekoToken() {
    window.clearTimeout(this.nekoRetry)
    // While the desktop is offline the server's "online" brings the retry.
    if (this.paused.value || this.server.value !== 'connected' || this.kicked.value || this.desktopOffline.value) return
    if (++this.nekoFailures >= NEKO_FAILURES_BEFORE_NOTICE && !this.restarting.value) {
      this.error.value = NEKO_FAILURE_NOTICE
    }
    const delay = this.nekoRetryMs
    this.nekoRetryMs = Math.min(this.nekoRetryMs * 2, NEKO_RETRY_MAX_MS)
    this.nekoRetry = window.setTimeout(() => {
      if (!this.paused.value && !this.kicked.value && this.server.value === 'connected' && this.neko.status === 'disconnected') {
        this.socket.send({ type: 'neko_token' })
      }
    }, delay)
  }

  // ---- server messages -----------------------------------------------------

  private onMessage(msg: ServerMessage) {
    switch (msg.type) {
      case 'welcome': {
        const newest = Math.max(0, ...this.chat.value.map((m) => m.id))
        const missed = this.welcomed ? msg.history.filter((m) => m.id > newest && m.author !== msg.self.key).length : 0
        batch(() => {
          this.self.value = msg.self
          this.setRights(msg.rights)
          this.settings.value = msg.settings
          this.users.value = new Map(msg.users.map((u) => [u.key, u]))
          this.chat.value = msg.history
          this.settleSending(msg.history)
          // An edit whose answer was lost with the connection.
          const edit = this.chatEdit.value
          if (edit?.error && msg.history.some((m) => m.id === edit.id && m.body === edit.body)) this.chatEdit.value = null
          if (!this.welcomed) {
            this.welcomed = true
            const last = msg.history.at(-1)
            this.joined.value = { after: last?.id ?? null, time: Date.now() }
          }
          this.remoteHolder.value = msg.remote
          this.windowTitle.value = msg.windowTitle ?? ''
          this.watchPlaying.value = msg.playing ?? null
          this.watchMine.value = msg.watchMine ?? null
          this.watchProposal.value = msg.watch ?? null
          this.restartAvailable.value = msg.restart
          this.setVpn(msg.vpn ?? null)
          this.desktopOffline.value = msg.desktop === 'offline'
          this.error.value = null
        })
        this.emit('welcome', missed)
        break
      }
      case 'desktop':
        if (msg.state === 'offline') {
          batch(() => {
            this.desktopOffline.value = true
            this.error.value = null // the offline notice takes its place
          })
          window.clearTimeout(this.nekoRetry)
          break
        }
        this.desktopOffline.value = false
        this.nekoRetryMs = NEKO_RETRY_MS
        this.nekoFailures = 0
        window.clearTimeout(this.nekoRetry)
        if (!this.paused.value && !this.kicked.value && this.neko.status === 'disconnected') {
          this.socket.send({ type: 'neko_token' })
        }
        this.connectFiles()
        break
      case 'neko':
        window.clearTimeout(this.nekoRetry)
        // The desktop answered; only the "can't connect" notice waits until
        // the stream actually connects.
        if (this.error.value !== NEKO_FAILURE_NOTICE) this.error.value = null
        if (!this.paused.value) {
          this.neko.connect(msg.path, msg.token, {
            audioOnly: this.audioOnly.value,
            video: this.settings.value?.stream,
          })
        } else if (this.filesOpen) this.neko.connect(msg.path, msg.token, { media: false })
        break
      case 'user_joined':
      case 'user_updated': {
        const known = this.users.value.has(msg.user.key)
        batch(() => {
          this.users.value = new Map(this.users.value).set(msg.user.key, msg.user)
          const avatarUrl = avatarOf(msg.user)
          if (this.chat.value.some((message) => message.author === msg.user.key && message.avatarUrl !== avatarUrl)) {
            this.chat.value = this.chat.value.map((message) => message.author === msg.user.key
              ? { ...message, avatarUrl }
              : message)
          }
          if (msg.user.key === this.selfKey.value) this.self.value = msg.user
        })
        if (!known) this.emit('joined', msg.user)
        break
      }
      case 'user_left': {
        const users = new Map(this.users.value)
        const user = users.get(msg.key)
        users.delete(msg.key)
        this.users.value = users
        this.setUserTyping(msg.key, false)
        if (user) this.emit('left', user)
        break
      }
      case 'chat':
        this.chat.value = [...this.chat.value, msg.message]
        this.setUserTyping(msg.message.author, false)
        this.emit('message', msg.message)
        break
      case 'chat_sent':
        this.sending.delete(msg.ref)
        break
      case 'chat_edited':
        this.chat.value = this.chat.value.map((m) => (m.id === msg.id ? { ...m, body: msg.body, edited: true } : m))
        if (this.chatEdit.value?.id === msg.id && this.chatEdit.value.saving) this.chatEdit.value = null
        break
      case 'chat_deleted':
        // Keep a "deleted" placeholder until the next welcome, as in CozyCast.
        this.chat.value = this.chat.value.map((m) => (m.id === msg.id ? { ...m, body: '', mediaUrl: undefined, deleted: true } : m))
        break
      case 'typing':
        this.setUserTyping(msg.key, msg.typing)
        break
      case 'rights':
        this.setRights(msg.rights)
        break
      case 'room_settings': {
        const stream = this.settings.value?.stream
        this.settings.value = msg.settings
        // Follow the room's stream choice without reconnecting. A bigger
        // stream size needs a new media connection ("" = the full-size default).
        if (msg.settings.stream !== stream && msg.settings.stream && this.neko.status !== 'disconnected') {
          const scale = (id: string | undefined) => parseStream(id ?? '')?.scale ?? 100
          this.neko.setVideo(msg.settings.stream, { renew: scale(msg.settings.stream) > scale(stream) })
        }
        break
      }
      case 'remote':
        this.remoteHolder.value = msg.holder
        break
      case 'window_title':
        this.windowTitle.value = msg.title
        break
      case 'playing':
        this.watchPlaying.value = msg.playing
        if (!msg.playing) this.watchMine.value = null
        break
      case 'watch_mine':
        this.watchMine.value = msg.mine
        break
      case 'watch':
        this.watchProposal.value = msg.proposal
        break
      case 'preview':
        // No picture this time (the desktop did not answer): keep the last one.
        if ((this.paused.value || this.audioOnly.value) && msg.image) this.preview.value = { image: msg.image, time: msg.time ?? Date.now() }
        break
      case 'restarting':
        this.restarting.value = msg.by
        break
      case 'vpn':
        this.setVpn(msg.vpn)
        break
      case 'vpn_switched': {
        const to = countryName(msg.country) || msg.name || msg.country
        this.notify(to ? `${msg.by} switched the VPN to ${to}.` : `${msg.by} turned the VPN off.`)
        break
      }
      case 'vpn_servers':
        this.vpnServers.value = { ...this.vpnServers.value, [msg.place]: msg.servers }
        break
      case 'vpn_tested':
        if (this.vpnTesting.value !== msg.place) break
        this.vpnTesting.value = ''
        if (this.vpnTestNext.length) this.testVpns(this.vpnTestNext[0], ...this.vpnTestNext.slice(1))
        break
      case 'vpn_check': {
        // Not of a server the room left since, or after the window was closed.
        const { type: _, ...check } = msg
        if (this.vpnCheck.value?.server === check.server) this.vpnCheck.value = check
        break
      }
      case 'file_result': {
        const at = this.fileActions.findIndex((a) => a.action === msg.action && a.name === msg.name)
        if (at < 0) break
        if (msg.action === 'delete' && !msg.error) {
          this.desktopFiles.value = this.desktopFiles.value.filter((f) => f.name !== msg.name)
          this.neko.requestFiles()
        }
        const [answered] = this.fileActions.splice(at, 1)
        this.refusals.delete(answered.ref)
        answered.done(msg.error)
        break
      }
      case 'kicked':
        this.kicked.value = { reason: msg.reason, bannedUntil: msg.bannedUntil }
        window.clearTimeout(this.nekoRetry)
        this.cancelDesktopUpload()
        this.neko.disconnect()
        if (msg.reason === 'session') void refreshMe().catch(() => {})
        break
      case 'neko_unavailable':
        if (!this.desktopOffline.value) this.error.value = msg.message
        this.retryNekoToken()
        break
      case 'error': {
        const refused = msg.ref && this.refusals.get(msg.ref)
        if (msg.ref && refused) {
          this.refusals.delete(msg.ref)
          refused(msg.message)
          break
        }
        this.notify(msg.message)
        if (msg.ref) this.returnChat(msg.ref)
        break
      }
    }
  }

  private setUserTyping(key: string, typing: boolean) {
    window.clearTimeout(this.typingTimers.get(key))
    this.typingTimers.delete(key)
    const next = new Set(this.typing.value)
    if (typing) {
      next.add(key)
      // Drop the indicator if the "stopped typing" message never comes.
      this.typingTimers.set(key, window.setTimeout(() => this.setUserTyping(key, false), TYPING_TIMEOUT_MS))
    } else {
      next.delete(key)
    }
    this.typing.value = next
  }
}
