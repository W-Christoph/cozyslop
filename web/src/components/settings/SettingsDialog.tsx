import { useContext, useEffect, useState } from 'preact/hooks'
import { logout, me, preferences, serverSettings, settingsOpen, type SettingsSection } from '../../app/state'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { RoomContext } from '../room/RoomContext'
import { Avatar } from '../ui/Avatar'
import { Notice } from '../ui/Notice'
import { SettingsWindow, type NavGroup } from '../ui/SettingsLayout'
import { AccountSection } from './AccountSection'
import { AppearanceSection } from './AppearanceSection'
import { ChatSection } from './ChatSection'
import { ControlsSection } from './ControlsSection'
import { PeopleSection } from './PeopleSection'
import { StreamSection } from './StreamSection'
import { SubtitleCoverSection } from './SubtitleCoverSection'
import { WatchlogSection } from './WatchlogSection'
import { SettingsSearchField, SettingsSearchResults } from './SettingsSearch'
import { searchSettings, settingsPages, type Setting } from './settingsIndex'
import { useFoundSetting } from './useFoundSetting'
import styles from './SettingsDialog.module.css'

// Personal settings: the account and how CozyCast looks and behaves in this
// browser. Preferences apply as they are changed.
export function SettingsDialog({ onClose }: { onClose?: () => void }) {
  const section = settingsOpen.value
  const room = useContext(RoomContext)
  const [error, setError] = useState('')
  const [dirty, setDirty] = useState(false)
  const [pending, setPending] = useState<(() => void) | null>(null)
  const [profileVersion, setProfileVersion] = useState(0)
  const [query, setQuery] = useState('')
  const [active, setActive] = useState(0) // the result marked
  const showFound = useFoundSetting()
  useEffect(() => setActive(0), [query])
  if (!section) return null
  const user = me.value
  const { watchlog } = serverSettings.value
  const searching = query.trim() !== ''
  const results = searching ? searchSettings(query, searchContext()) : []
  const marked = Math.min(active, Math.max(0, results.length - 1))
  const close = () => {
    settingsOpen.value = null
    onClose?.()
  }
  function searchContext() {
    const { subtitleCover, subtitleCoverDetection, subtitleCoverStyle } = preferences.value
    const rights = room?.rights.value
    return {
      user: !!user, watchlog, room: !!room, restart: !!room?.restartAvailable.value && (!!rights?.trusted || !!rights?.admin),
      cover: subtitleCover, coverDetection: subtitleCoverDetection !== 'manual', coverBlur: subtitleCoverStyle === 'blur',
    }
  }
  function leave(action: () => void) {
    if (section === 'account' && dirty) setPending(() => action)
    else action()
  }
  const nav: NavGroup[] = [
    ...settingsPages.map(({ label, pages }) => ({ label, items: pages.filter((page) => page.id !== 'watchlog' || watchlog) })),
    { items: [user ? { id: 'logout', label: 'Log out', icon: 'logout', danger: true } : { id: 'login', label: 'Log in', icon: 'login', href: '/login' }] },
  ]
  async function select(id: string) {
    setError('')
    setQuery('')
    if (id !== 'logout') {
      settingsOpen.value = id as SettingsSection
      return
    }
    try {
      await logout()
      // Closed in the meantime: a finished request must not reopen it.
      if (settingsOpen.value) settingsOpen.value = 'account'
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Something went wrong.')
    }
  }
  function go(id: string, then?: () => void) {
    const action = () => {
      void select(id)
      then?.()
    }
    // Back to the page under the search: nothing is left.
    if (id === section) action()
    else leave(action)
  }
  const open = (setting: Setting) => go(setting.page, () => showFound(setting.name))
  return (
    <>
      <SettingsWindow nav={nav} current={searching ? '' : section} title={searching ? 'Search' : undefined} onSelect={(id) => go(id)} onClose={() => leave(close)}
        navSearch={<SettingsSearchField query={query} results={results} active={marked} onQuery={setQuery} onActive={setActive} onOpen={open} />}
        navFooter={<a class={styles.copyright} href="/license" target="_blank" rel="noopener">Copyright (C) 2024 Vorlent</a>}
        navHeader={
          <div class={styles.user}>
            <Avatar src={user?.avatarUrl} size={40} />
            <div class={styles.userText}>
              <div class={styles.name}>{user ? user.nickname : 'Guest'}</div>
              <div class={styles.username}>{user ? user.username : 'Not logged in'}</div>
            </div>
          </div>
        }
      >
        {error && <div class={styles.error}><Notice tone="error">{error}</Notice></div>}
        {searching && <SettingsSearchResults query={query} results={results} active={marked} onOpen={open} />}
        {/* Only hidden while searching: a profile being edited stays as it is. */}
        <div hidden={searching}>
          {section === 'account' && <AccountSection onDirtyChange={setDirty} profileVersion={profileVersion} />}
          {section === 'appearance' && <AppearanceSection />}
          {section === 'watchlog' && <WatchlogSection />}
          {section === 'stream' && <StreamSection room={room} />}
          {section === 'chat' && <ChatSection />}
          {section === 'people' && <PeopleSection />}
          {section === 'subtitles' && <SubtitleCoverSection />}
          {section === 'controls' && <ControlsSection />}
        </div>
      </SettingsWindow>
      {pending && <Modal size="sm" title="Discard profile changes?" onClose={() => setPending(null)} footer={<>
        <Button onClick={() => setPending(null)}>Keep editing</Button>
        <Button variant="danger" onClick={() => {
          setPending(null)
          setDirty(false)
          setProfileVersion((version) => version + 1)
          pending()
        }}>Discard</Button>
      </>}>
        <p>Your nickname, name colour and new avatar have not been saved.</p>
      </Modal>}
    </>
  )
}
