import { useEffect, useRef, useState } from 'preact/hooks'
import { useRoute } from 'preact-iso'
import { me, preferences, serverSettings, settingsOpen } from '../app/state'
import { useChatEvents } from '../components/chat/useChatEvents'
import { ChatViewActions } from '../components/room/ChatViewBar'
import { Controls } from '../components/room/Controls'
import { DesktopUploadStatus, useDropGuard } from '../components/room/DesktopUpload'
import { FilesWindow } from '../components/room/FilesWindow'
import { WatchlogWindow } from '../components/room/WatchlogWindow'
import { KickedScreen } from '../components/room/KickedScreen'
import { RoomContext, useRoomStore, watchlogWanted, type WatchlogFocus } from '../components/room/RoomContext'
import { Sidebar } from '../components/room/Sidebar'
import { NetworkNotice } from '../components/room/NetworkNotice'
import { PeoplePanel } from '../components/room/PeoplePanel'
import { PhoneChatBar } from '../components/room/PhoneChatBar'
import { RoomSettingsWindow } from '../components/room/admin/RoomSettingsWindow'
import { SettingsDialog } from '../components/settings/SettingsDialog'
import { UserCard } from '../components/room/UserCard'
import type { HoverName } from '../components/room/UserHoverName'
import { UserStrip } from '../components/room/UserStrip'
import { VideoArea } from '../components/room/VideoArea'
import { VpnWindow } from '../components/room/VpnWindow'
import { useCameraStrip, useRoomFullscreen } from '../components/room/useRoomFullscreen'
import { useScreenKeyboard } from '../components/room/useScreenKeyboard'
import { useRoomPresence } from '../components/room/useRoomPresence'
import { useAwayLine } from '../components/room/useAwayLine'
import { useRoomShortcuts } from '../components/room/useRoomShortcuts'
import { useUnreadChat } from '../components/room/useUnreadChat'
import { useRoom } from '../room/useRoom'
import styles from './RoomPage.module.css'

// RoomRoute owns the joined room for /room/<name>?access=<code>.
export function RoomRoute() {
  const { params, query } = useRoute()
  const store = useRoom(params.room, query.access)
  return <RoomContext.Provider value={store}><RoomPage key={`${params.room}:${query.access ?? ''}`} /></RoomContext.Provider>
}

export type RoomWindow = 'files' | 'settings' | 'watchlog' | 'vpn'

function useMediaQuery(query: string) {
  const [matches, setMatches] = useState(() => window.matchMedia(query).matches)
  useEffect(() => {
    const list = window.matchMedia(query)
    const change = () => setMatches(list.matches)
    change()
    list.addEventListener('change', change)
    return () => list.removeEventListener('change', change)
  }, [query])
  return matches
}

export function RoomPage() {
  const store = useRoomStore()
  const page = useRef<HTMLDivElement>(null)
  const { fullscreen, idle, wake, toggle, error } = useRoomFullscreen(page)
  const keyboard = useScreenKeyboard(page)
  const [chatOpen, setChatOpen] = useState(true)
  const [userlistHidden, setUserlistHidden] = useState(false)
  // Windows over the room: the desktop's files, the room's settings, the
  // watchlog and the VPN.
  const [roomWindow, setRoomWindow] = useState<RoomWindow | null>(null)
  // The watchlog's window as one show's.
  const [watchFocus, setWatchFocus] = useState<WatchlogFocus | null>(null)
  const personalSettings = settingsOpen.value !== null
  const [hover, setHover] = useState<HoverName | null>(null)
  const wasConnected = useRef(false)
  const [screen, setScreen] = useState(store.neko.screen)
  useEffect(() => store.neko.on('screen', setScreen), [store])
  const connected = store.server.value === 'connected'
  if (connected) wasConnected.current = true
  // Narrow screens have no room beside the stream: the strip stays below it.
  const narrow = useMediaQuery('(max-width: 780px)')
  // Phones held upright show the chat under the stream, across the width.
  const phone = useMediaQuery('(max-width: 780px) and (orientation: portrait)')
  // And held sideways there is no height for more than the chat view's chat.
  const sideways = useMediaQuery('(max-height: 480px) and (orientation: landscape)')
  // Fullscreen puts the toolbar, the people and the chat over the stream. Not
  // upright on a phone: there is room for all of them around it.
  const onStream = fullscreen && !phone
  const upright = fullscreen && phone
  useCameraStrip(upright)
  const lines = useChatEvents(store)
  const left = onStream || (preferences.value.userlistOnLeft && !narrow)
  const admin = store.rights.value.admin
  useRoomPresence()
  useAwayLine()
  useDropGuard()
  const files = store.rights.value.upload
  const vpn = store.rights.value.remote && store.vpn.value !== null
  // For accounts, while the server keeps one.
  const watchlog = serverSettings.value.watchlog && store.self.value?.anonymous === false && me.value !== null && !me.value.watchlogOff
  const { audioOnly, chatWidth, chatViewOnPause, streamBuffer, tcpOnly, autoTcp, autoBuffer } = preferences.value
  // Chat view: with no picture (paused, or sound only), chat takes the
  // stream's place. Not in fullscreen, which is for watching.
  const chatView = !fullscreen && (((store.paused.value || store.audioOnly.value) && chatViewOnPause) || store.desktopOffline.value)
  // Wide screens: the chat widens from its column into the stream's place and
  // the people come in on its left. The toolbar stays where it is, but slides
  // down as the user strip under it folds away; the buttons on go beside it, under
  // the chat's column (if it was open). On phones the chat is the whole
  // screen, under one bar (PhoneChatBar) in place of toolbar and people.
  const phoneChat = chatView && (phone || sideways)
  const stage = chatView && !phoneChat
  // Upright on a phone the chat fills what is under the stream: it stays.
  const chatShown = chatOpen || chatView || phone
  const unreadChat = useUnreadChat(chatShown)
  useEffect(() => {
    if ((!admin && roomWindow === 'settings') || (!files && roomWindow === 'files') || (!watchlog && roomWindow === 'watchlog') || (!vpn && roomWindow === 'vpn')) setRoomWindow(null)
  }, [admin, files, watchlog, vpn, roomWindow])
  const wanted = watchlogWanted.value
  useEffect(() => {
    if (!wanted) return
    watchlogWanted.value = null
    if (!watchlog) return
    setWatchFocus(wanted)
    setRoomWindow('watchlog')
  }, [wanted, watchlog])
  useEffect(() => { store.setAudioOnly(audioOnly) }, [store, audioOnly])
  useEffect(() => { store.network.configure({ tcpOnly, streamBuffer, autoTcp, autoBuffer }) }, [store, tcpOnly, streamBuffer, autoTcp, autoBuffer])
  useEffect(() => () => { settingsOpen.value = null }, [])
  useEffect(() => { setHover(null) }, [fullscreen, left, userlistHidden, onStream && idle])
  const overlay = personalSettings || roomWindow !== null
  useRoomShortcuts({
    windowOpen: overlay,
    onFullscreen: () => { void toggle() },
    onChat: () => { if (!chatView) setChatOpen((value) => !value) },
    onUsers: () => setUserlistHidden((value) => !value),
    onMessage: () => {
      setChatOpen(true)
      requestAnimationFrame(() => page.current?.querySelector<HTMLTextAreaElement>('textarea[aria-label="Chat message"]')?.focus())
    },
  })
  const closeWindow = () => { setRoomWindow(null); setWatchFocus(null); wake() }
  const openWindow = (next: RoomWindow) => { setRoomWindow(next); setWatchFocus(null) }
  if (store.kicked.value) return <>
    <KickedScreen />
    {personalSettings && <SettingsDialog />}
  </>
  return (
    <div ref={page} class={`${styles.page} ${onStream ? styles.fullscreen : ''} ${onStream && idle && !overlay ? styles.idle : ''} ${stage ? styles.stage : ''} ${phoneChat ? styles.phoneChat : ''} ${stage && userlistHidden ? styles.noPeople : ''} ${stage && !chatOpen ? styles.chatClosed : ''} ${keyboard ? styles.keyboard : ''} ${keyboard?.chat ? styles.writing : ''}`}
      style={{ '--screen-ratio': screen.width > 0 && screen.height > 0 ? screen.width / screen.height : 16 / 9, '--chat-size': `max(${0.12 * chatWidth}%, ${0.15 * chatWidth}em)`, '--above': `${keyboard?.top ?? 0}px`, '--below': `${keyboard?.bottom ?? 0}px` }}
      onMouseMove={wake} onTouchStart={wake} onKeyDown={wake}
      // Icons, avatars and the stream are not things to drag around. The
      // chat keeps its text and pictures draggable.
      onDragStart={(e) => {
        const from = e.target instanceof Element ? e.target : (e.target as Node | null)?.parentElement
        if (!from?.closest('aside')) e.preventDefault()
      }}>
      {upright && <div class={styles.camera}>{!userlistHidden && <UserStrip left={false} top fullscreen={false} hover={hover} onHover={setHover} />}</div>}
      {!userlistHidden && left && !phoneChat && <UserStrip left fullscreen={onStream} hover={hover} onHover={setHover} />}
      {stage && !userlistHidden && <PeoplePanel />}
      <div class={styles.videoWrapper}>
        {phoneChat && <PhoneChatBar watchlog={watchlog} onPersonalSettings={() => { settingsOpen.value = 'appearance' }} onWindow={openWindow} />}
        <VideoArea hidden={chatView} disconnected={!connected && wasConnected.current} />
        <div class={styles.notices}>
          <NetworkNotice />
          {error && <div role="alert" class={styles.error}>{error}</div>}
          <DesktopUploadStatus />
        </div>
        {!phoneChat && <div class={styles.toolbar} data-remote-passthrough={onStream || undefined}>
          <Controls fullscreen={fullscreen} onStream={onStream} userlistHidden={userlistHidden} chatOpen={chatOpen} chatView={chatView} unreadChat={unreadChat} window={roomWindow} watchlog={watchlog}
            onToggleUsers={() => setUserlistHidden((value) => !value)} onPersonalSettings={() => { settingsOpen.value = 'appearance' }}
            onChat={setChatOpen} onWindow={openWindow} onFullscreen={() => { void toggle() }} />
          {!userlistHidden && !left && !upright && !keyboard && <UserStrip left={false} fullscreen={false} folded={stage} hover={hover} onHover={setHover} />}
        </div>}
      </div>
      {stage && chatOpen && <ChatViewActions corner />}
      <Sidebar chatOpen={chatShown} lines={lines} onStream={onStream} idle={idle && !overlay} stage={stage} actions={!chatOpen} phoneView={phoneChat} />
      {personalSettings && <SettingsDialog onClose={wake} />}
      {roomWindow === 'files' && files && <FilesWindow onClose={closeWindow} />}
      {roomWindow === 'settings' && admin && <RoomSettingsWindow onClose={closeWindow} />}
      {roomWindow === 'watchlog' && watchlog && <WatchlogWindow key={watchFocus?.animeId ?? ''} focus={watchFocus} onClose={closeWindow} />}
      {roomWindow === 'vpn' && vpn && <VpnWindow onClose={closeWindow} />}
      <UserCard hover={hover} />
    </div>
  )
}
