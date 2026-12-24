import { preferences, updatePreferences } from '../../app/state'
import type { RoomStore } from '../../room/store'
import { RestartButton } from '../room/RestartButton'
import { RadioCards } from '../ui/RadioCards'
import { Section, SettingRow, ToggleRow } from '../ui/Section'
import { supportsStreamBuffer } from '../../neko/streamBuffer'
import { ConnectionNow } from './ConnectionNow'

// Picture, sound and connection. room is the joined room, if the window was
// opened from one.
export function StreamSection({ room }: { room: RoomStore | null }) {
  const prefs = preferences.value
  const bufferSupported = supportsStreamBuffer()
  const restart = !!room && room.restartAvailable.value && (room.rights.value.trusted || room.rights.value.admin)
  return <>
    <Section title="Picture and sound">
      <ToggleRow name="audioOnly" title="Sound only" description="Receive the room's sound without the picture. Saves bandwidth, for music or a slow connection."
        checked={prefs.audioOnly} onChange={(audioOnly) => updatePreferences({ audioOnly })} />
    </Section>
    <Section title="Connection" description="How the stream gets to you. Only affects you.">
      {room && <ConnectionNow room={room} />}
      <ToggleRow name="autoTcp" title="Switch to TCP when data gets lost" description="When the network keeps losing parts of the stream, it reconnects over TCP, which sends them again. You see a note when it happens. If that does not help, the stream goes back."
        checked={prefs.autoTcp && !prefs.tcpOnly} disabled={prefs.tcpOnly} onChange={(autoTcp) => updatePreferences({ autoTcp })} />
      <ToggleRow name="autoBuffer" title="Buffer more when the stream stutters" description="Holds back up to 2 seconds while the network is unsteady, and less again once it is calm. You see a note when it happens. Works with the stream buffer on Auto."
        checked={prefs.autoBuffer && bufferSupported && prefs.streamBuffer === null} disabled={!bufferSupported || prefs.streamBuffer !== null} onChange={(autoBuffer) => updatePreferences({ autoBuffer })} />
      <SettingRow name="streamBuffer" title="Stream buffer" description={bufferSupported
        ? 'Smooth short network interruptions by keeping some audio and video in reserve. More buffering puts you behind live: controls feel delayed and chat may arrive ahead of the picture. The browser may use less or more than requested. Changes take effect gradually.'
        : 'This browser does not support a custom stream buffer. Playback uses automatic buffering.'}>{null}</SettingRow>
      <RadioCards name="streamBuffer" label="Stream buffer" columns={5} mobileColumns={2} disabled={!bufferSupported}
        value={prefs.streamBuffer === null ? 'auto' : String(prefs.streamBuffer)}
        onChange={(value) => updatePreferences({ streamBuffer: value === 'auto' ? null : Number(value) })}
        options={[
          { value: 'auto', label: 'Auto' },
          { value: '500', label: '0.5 s' },
          { value: '1000', label: '1 s' },
          { value: '2000', label: '2 s' },
          { value: '4000', label: '4 s' },
        ]} />
      <ToggleRow name="tcpOnly" title="Always connect over TCP" description="For networks you know to lose data, when the sound crackles or the picture breaks up. The stream may lag or pause briefly instead; a stream buffer helps. Reconnects the stream."
        checked={prefs.tcpOnly} onChange={(tcpOnly) => updatePreferences({ tcpOnly })} />
    </Section>
    <Section title="While paused" description="Pausing stops the video and sound, and with them almost all the data the room uses.">
      <ToggleRow name="chatViewOnPause" title="Chat takes the stream's place" description="The room becomes a chat, with a bar at the top to listen (sound only) or watch. Also with Sound only, and while the room's desktop is offline. Not in fullscreen."
        checked={prefs.chatViewOnPause} onChange={(chatViewOnPause) => updatePreferences({ chatViewOnPause })} />
      <SettingRow name="streamPreview" title="Preview of the desktop" description="A small, blurry picture of what is on the stream in a corner of the chat, renewed every few seconds. A few kB each time.">{null}</SettingRow>
      <RadioCards name="streamPreview" label="Preview of the desktop" columns={4} mobileColumns={2} disabled={!prefs.chatViewOnPause}
        value={String(prefs.streamPreview)} onChange={(value) => updatePreferences({ streamPreview: Number(value) })}
        options={[
          { value: '0', label: 'Off' },
          { value: '2', label: 'Every 2 s' },
          { value: '5', label: 'Every 5 s' },
          { value: '10', label: 'Every 10 s' },
        ]} />
    </Section>
    {restart && (
      <Section title="This room">
        <SettingRow name="restart" title="Restart the room" description="Restarts the desktop for everyone, for when the stream or the browser is stuck.">
          <RestartButton />
        </SettingRow>
      </Section>
    )}
  </>
}
