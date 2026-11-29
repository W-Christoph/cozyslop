import { useState } from 'preact/hooks'
import { api, type Me } from '../../api'
import { me, preferences, serverSettings, updatePreferences } from '../../app/state'
import { Notice } from '../ui/Notice'
import { RadioCards } from '../ui/RadioCards'
import { Section, ToggleRow } from '../ui/Section'
import { SubtitleCoverSection } from './SubtitleCoverSection'

// Taking part in the watchlog, for the account: out of it, rooms do not
// follow what you watch or show what plays, and the watchlog leaves you out
// for everyone. What you watched is kept for when you take part again.
function WatchlogSection() {
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  async function take(on: boolean) {
    setBusy(true)
    setError('')
    try {
      me.value = (await api.put<{ user: Me }>('/api/me/watchlog', { off: !on })).user
    } catch (e) {
      setError(e instanceof Error ? e.message : 'Something went wrong.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section title="Watchlog" description="Rooms notice the anime episodes played on their desktop and ask the people who saw them whether they watched them.">
      <ToggleRow title="Take part in the watchlog" description="Counts you in while the stream is running, with its picture and its sound on. Off: rooms do not follow what you watch or show what plays, and you are not on the watchlog, for anyone. What you watched is kept for when you take part again."
        checked={!me.value?.watchlogOff} disabled={busy} onChange={take} />
      {error && <Notice tone="error" compact>{error}</Notice>}
    </Section>
  )
}

// How shows are named, the watchlog, and the cover over subtitles.
export function AnimeSection() {
  return <>
    {serverSettings.value.watchlog && <>
      <Section title="Titles" description="How shows are named on the watchlog and in rooms. The search finds both names.">
        <RadioCards name="animeTitles" label="Titles" columns={2} value={preferences.value.englishTitles ? 'english' : 'original'}
          onChange={(value) => updatePreferences({ englishTitles: value === 'english' })}
          options={[
            { value: 'english', label: 'English', description: 'Frieren: Beyond Journey’s End. The original where a show has no English title.' },
            { value: 'original', label: 'Original', description: 'Sousou no Frieren' },
          ]} />
      </Section>
      {me.value && <WatchlogSection />}
    </>}
    <SubtitleCoverSection />
  </>
}
