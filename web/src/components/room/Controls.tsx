import { preferences } from '../../app/state'
import { shortcutKeys } from './shortcuts'
import { RoomTooltip } from './RoomTooltip'
import { MoreMenu } from './MoreMenu'
import { IconButton } from './IconButton'
import { coverShown } from './SubtitleCover'
import { useRoomStore } from './RoomContext'
import { isMuted, setVolume, toggleMuted } from './volume'
import { countryName } from '../../room/vpn'
import type { RoomWindow } from '../../pages/RoomPage'
import styles from './Controls.module.css'

interface Props {
  fullscreen: boolean
  onStream: boolean // the toolbar lies over the stream
  userlistHidden: boolean
  chatOpen: boolean
  chatView: boolean // chat has the stream's place and cannot be hidden
  unreadChat: number
  window: RoomWindow | null
  watchlog: boolean // the watchlog's window is offered
  onToggleUsers: () => void
  onPersonalSettings: () => void
  onChat: (open: boolean) => void
  onWindow: (window: RoomWindow) => void
  onFullscreen: () => void
}

export function Controls({ fullscreen, onStream, userlistHidden, chatOpen, chatView, unreadChat, window, watchlog, onToggleUsers, onPersonalSettings, onChat, onWindow, onFullscreen }: Props) {
  const store = useRoomStore()
  const host = store.isHost.value
  const holder = store.remoteHolder.value
  const holderName = holder ? store.users.value.get(holder)?.nickname ?? 'Someone' : ''
  const ownershipLocked = !!holder && !host && !!store.settings.value?.remoteOwnership
  const disabled = !store.rights.value.remote || ownershipLocked || store.video.value !== 'connected'
  const remoteLabel = host ? 'Drop remote' : holder ? 'Take remote' : 'Remote'
  const remoteTooltip = !store.rights.value.remote ? 'You are not allowed to use the remote'
    : ownershipLocked ? `${holderName} owns the remote` : remoteLabel
  const muted = isMuted()
  const volume = muted ? 0 : preferences.value.volume
  const playing = !store.paused.value && !store.listening.value
  const vpn = store.rights.value.remote ? store.vpn.value : null
  const vpnAt = vpn ? countryName(vpn.server?.country ?? vpn.choice.split('/')[0]) || (vpn.server?.name ?? '') : ''
  const upload = store.desktopUpload.value
  const uploading = upload.state === 'uploading'
  return (
    <div class={`${styles.controls} ${onStream ? styles.fullscreen : ''} ${onStream && host ? styles.host : ''}`}>
      {!(onStream && host) && <div class={`${styles.group} ${styles.navigation}`}>
        <RoomTooltip label="Home"><a class={styles.home} href="/" aria-label="Home"><img src="/svg/home.svg" alt="" /></a></RoomTooltip>
        {preferences.value.subtitleCover && <IconButton class={`${styles.quiet} ${coverShown.value ? styles.on : ''}`} icon="subtitles"
          label={coverShown.value ? 'Hide subtitle cover' : 'Cover subtitles'} aria-pressed={coverShown.value} onClick={() => { coverShown.value = !coverShown.value }} />}
        {store.rights.value.upload && <IconButton class={`${styles.quiet} ${window === 'files' ? styles.on : uploading ? styles.uploading : ''}`} icon="folder" label="Files of the desktop"
          tooltip={uploading ? upload.message : undefined} style={uploading ? { '--fill': `${Math.round(upload.progress * 100)}%` } : undefined}
          aria-haspopup="dialog" onClick={() => onWindow('files')} />}
        {watchlog && <IconButton class={`${styles.quiet} ${window === 'watchlog' ? styles.on : ''}`} icon="watchlog" label="Watchlog"
          aria-haspopup="dialog" onClick={() => onWindow('watchlog')} />}
        {vpn && <IconButton class={`${styles.quiet} ${window === 'vpn' ? styles.on : ''}`} icon={vpn.choice ? 'vpn' : 'vpn-off'} label="VPN"
          tooltip={vpn.choice ? `VPN: ${vpnAt || 'on'}${vpn.state === 'down' ? ' (not connected)' : ''}` : 'VPN: off'}
          aria-haspopup="dialog" onClick={() => onWindow('vpn')} />}
        {store.rights.value.admin && <IconButton class={`${styles.quiet} ${window === 'settings' ? styles.on : ''}`} icon="room-settings" label="Room settings"
          aria-haspopup="dialog" onClick={() => onWindow('settings')} />}
      </div>}
      <div class={`${styles.group} ${styles.center}`}>
        {host && <IconButton class={`${styles.desktopAction} ${styles.dropCenter}`} icon="crosshair" label="Drop and center Remote" onClick={() => store.dropRemote(true)} />}
        <RoomTooltip label={remoteTooltip}><span class={styles.remote}>
          <IconButton icon="remoteAlpha" label={remoteLabel} tooltip={false} active={host} disabled={!host && disabled}
            onClick={(e) => {
              if (host) { store.dropRemote(); return }
              store.takeRemote()
              // Typing goes to the desktop from here on. Pressed with a key
              // (no click count), the button keeps the focus.
              if (e.detail > 0) store.screen?.focus()
            }} />
        </span></RoomTooltip>
        {/* Listening counts as not playing: play brings the picture back. */}
        <IconButton shortcut="playback" icon={playing ? 'pause_button' : 'play_button'} label={playing ? 'Pause' : 'Play'}
          active={!playing} onClick={() => store.togglePlayback()} />
        <IconButton shortcut="fullscreen" icon="fullscreen_button" label={fullscreen ? 'Exit fullscreen' : 'Fullscreen'} active={fullscreen} onClick={onFullscreen} />
        <IconButton shortcut="mute" icon={muted ? 'sound-mute' : 'sound-max'} label={muted ? 'Unmute' : 'Mute'} active={muted}
          onClick={toggleMuted} />
        <input aria-label="Volume" aria-keyshortcuts={preferences.value.shortcuts ? [...shortcutKeys('volumeUp'), ...shortcutKeys('volumeDown')].join(' ') : undefined} class={styles.volume} type="range" min="0" max="100" value={volume} style={{ '--fill': `${volume}%` }}
          onInput={(e) => setVolume(Number(e.currentTarget.value))} />
      </div>
      {!(onStream && host) && <div class={`${styles.group} ${styles.right}`}>
        <IconButton class={`${styles.quiet} ${styles.sideOnly}`} icon="settings" label="Personal settings" onClick={onPersonalSettings} />
        {/* On a phone held upright, where the chat stays under the stream,
            it takes the chat's place. */}
        <IconButton class={`${styles.quiet} ${userlistHidden ? '' : styles.on}`} icon="users" shortcut="users"
          label={userlistHidden ? 'Show Users' : 'Hide Users'} aria-pressed={!userlistHidden} onClick={onToggleUsers} />
        {/* Kept, disabled, in the chat view: the buttons do not move. */}
        <IconButton shortcut="chat" icon="message-circle" label={chatOpen ? 'Hide chat' : `Show chat${unreadChat ? `, ${unreadChat} new messages` : ''}`}
          tooltip={chatView ? 'The chat stays open in the chat view' : undefined} disabled={chatView}
          class={`${styles.quiet} ${styles.chat} ${chatOpen ? styles.on : ''} ${chatView ? styles.held : ''}`} aria-pressed={chatOpen} badge={chatOpen || chatView ? 0 : unreadChat} onClick={() => onChat(!chatOpen)} />
        {!onStream && <MoreMenu watchlog={watchlog} onPersonalSettings={onPersonalSettings} onWindow={onWindow} />}
      </div>}
    </div>
  )
}
