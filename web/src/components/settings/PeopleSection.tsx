import { preferences, updatePreferences } from '../../app/state'
import { RadioCards } from '../ui/RadioCards'
import { Section, ToggleRow } from '../ui/Section'
import styles from './PeopleSection.module.css'

function ListPreview({ left }: { left: boolean }) {
  return (
    <div class={`${styles.preview} ${left ? styles.left : ''}`} aria-hidden="true">
      <div class={styles.screen} />
      <div class={styles.people}><span /><span /><span /></div>
    </div>
  )
}

// The list of the people watching, and what they and you see of each other.
export function PeopleSection() {
  const prefs = preferences.value
  return <>
    <Section name="userlistOnLeft" title="User list" description="The people watching, shown next to the stream.">
      <RadioCards name="userlist" label="User list position" columns={2} value={prefs.userlistOnLeft ? 'left' : 'bottom'}
        onChange={(value) => updatePreferences({ userlistOnLeft: value === 'left' })}
        options={[
          { value: 'bottom', label: 'Below the stream', preview: <ListPreview left={false} /> },
          { value: 'left', label: 'Left of the stream', preview: <ListPreview left /> },
        ]} />
      <ToggleRow name="showUsernames" title="Show names" description="Write each nickname under its picture."
        checked={prefs.showUsernames} onChange={(showUsernames) => updatePreferences({ showUsernames })} />
      <ToggleRow name="outlineNames" title="Outline names over the stream" description="In fullscreen the names sit on the picture. A dark outline keeps them readable on bright and busy scenes."
        checked={prefs.outlineNames} disabled={!prefs.showUsernames} onChange={(outlineNames) => updatePreferences({ outlineNames })} />
      <ToggleRow name="smallPfp" title="Small profile pictures" description="Leaves more room for the stream."
        checked={prefs.smallPfp} onChange={(smallPfp) => updatePreferences({ smallPfp })} />
    </Section>
    <Section title="Muted, paused and listening" description="Paused counts as muted: the pause icon takes the place of the muted one. Listening is the sound without the picture: a music note.">
      <ToggleRow name="showMuted" title="See who is muted, paused or listening" description="An icon on the picture of everyone who has the sound off, the stream paused, or only the sound on."
        checked={prefs.showMuted} onChange={(showMuted) => updatePreferences({ showMuted })} />
      <ToggleRow name="shareMuted" title="Show others when I am" description="Others see an icon on your picture while you have the sound off, the stream paused, or only the sound on."
        checked={prefs.shareMuted} onChange={(shareMuted) => updatePreferences({ shareMuted })} />
    </Section>
  </>
}
