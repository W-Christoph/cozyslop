import { signal } from '@preact/signals'
import { useLayoutEffect, useState } from 'preact/hooks'
import { me, serverSettings, settingsOpen, type SettingsSection } from '../app/state'
import { RoomContext } from '../components/room/RoomContext'
import { SettingsDialog } from '../components/settings/SettingsDialog'
import { settingsPages } from '../components/settings/settingsIndex'
import type { RoomStore } from '../room/store'
import type { Scene } from './scene'

// The personal settings, opened in a room.

const room = () => ({
  restartAvailable: signal(true), rights: signal({ admin: true, trusted: true }), error: signal(null),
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

export const settingsScenes: Scene[] = [
  ...settingsPages.flatMap(({ pages }) => pages).map(({ id, label }): Scene => ({
    name: `settings-${id}`, about: `Settings, ${label}.`, width: 1240, surface: 'page', window: { height: 900 }, render: () => <Settings page={id} />,
  })),
  { name: 'settings-stream-phone', about: 'Settings on a phone.', width: 390, surface: 'page', window: { height: 780 }, render: () => <Settings page="stream" /> },
  ...[['settings-search', 1240, 'chat'], ['settings-search-phone', 390, 'lag'], ['settings-search-nothing', 1240, 'zebra']].map(([name, width, query]): Scene => ({
    name: String(name), about: 'Searching the settings.', width: Number(width), surface: 'page', window: { height: 780 }, render: () => <Settings page="appearance" query={String(query)} />,
  })),
]
