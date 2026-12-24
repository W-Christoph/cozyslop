import { signal } from '@preact/signals'
import type { ComponentChildren } from 'preact'
import { useLayoutEffect, useState } from 'preact/hooks'
import { me, serverSettings, settingsOpen, type SettingsSection } from '../app/state'
import { NetworkNotice } from '../components/room/NetworkNotice'
import { RoomContext } from '../components/room/RoomContext'
import { SettingsDialog } from '../components/settings/SettingsDialog'
import { settingsPages } from '../components/settings/settingsIndex'
import page from '../pages/RoomPage.module.css'
import type { NetworkNotice as Notice, StreamNetwork } from '../room/network'
import type { RoomStore } from '../room/store'
import { Variants, type Scene } from './scene'

// The personal settings, opened in a room on a bad network, and the notes
// the room shows about it.

const network = (notice: Notice | null = null) => ({
  notice: signal(notice), tcp: signal(true), buffer: signal(1000), now: signal({ udp: false, loss: 0 }), undo() {},
}) as unknown as StreamNetwork
const room = (notice?: Notice) => ({
  network: network(notice), restartAvailable: signal(true), rights: signal({ admin: true, trusted: true }), error: signal(null),
}) as unknown as RoomStore

function Settings({ page, query }: { page: SettingsSection; query?: string }) {
  // Once: the window reads these, and would draw itself again and again.
  const [store] = useState(() => {
    settingsOpen.value = page
    serverSettings.value = { ...serverSettings.value, watchlog: true }
    me.value = { username: 'alice', nickname: 'Alice', nameColor: '#ff9900', avatarUrl: '/png/default_avatar.png' } as typeof me.value
    return room()
  })
  useLayoutEffect(() => {
    const field = document.querySelector<HTMLInputElement>('input[type="search"]')
    if (!query || !field) return
    field.value = query
    field.dispatchEvent(new Event('input', { bubbles: true }))
  }, [])
  return <RoomContext.Provider value={store}><SettingsDialog /></RoomContext.Provider>
}

const Stream = ({ notice, children }: { notice: Notice; children?: ComponentChildren }) => (
  <RoomContext.Provider value={room(notice)}>
    <div style={{ position: 'relative', height: '150px', background: 'var(--color-border)' }}><div class={page.notices}><NetworkNotice /></div>{children}</div>
  </RoomContext.Provider>
)
const notices: [string, Notice][] = [
  ['Data gets lost', { kind: 'tcp' }], ['The stream stutters', { kind: 'buffer', milliseconds: 500 }],
  ['TCP does not connect', { kind: 'no-tcp' }], ['TCP does not help', { kind: 'slow', tcp: false }], ['TCP helps a little', { kind: 'slow', tcp: true }],
]

export const settingsScenes: Scene[] = [
  ...settingsPages.flatMap(({ pages }) => pages).map(({ id, label }): Scene => ({
    name: `settings-${id}`, about: `Settings, ${label}.`, width: 1240, surface: 'page', window: { height: 900 }, render: () => <Settings page={id} />,
  })),
  { name: 'settings-stream-phone', about: 'Settings on a phone.', width: 390, surface: 'page', window: { height: 780 }, render: () => <Settings page="stream" /> },
  ...[['settings-search', 1240, 'chat'], ['settings-search-phone', 390, 'lag'], ['settings-search-nothing', 1240, 'zebra']].map(([name, width, query]): Scene => ({
    name: String(name), about: 'Searching the settings.', width: Number(width), surface: 'page', window: { height: 780 }, render: () => <Settings page="appearance" query={String(query)} />,
  })),
  { name: 'network-notices', about: 'What the room says when it changes the connection.', width: 900, surface: 'room',
    render: () => <Variants columns={1} items={notices.map(([label, notice]) => [label, <Stream notice={notice} />])} /> },
  { name: 'network-notices-phone', about: 'The same on a phone.', width: 390, surface: 'room', window: { height: 980 },
    render: () => <Variants columns={1} items={notices.map(([label, notice]) => [label, <Stream notice={notice} />])} /> },
]
