import { preferences, updatePreferences } from '../../app/state'
import { shortcuts, shortcutLabel } from '../room/shortcuts'
import { Section, SettingRow, ToggleRow } from '../ui/Section'
import styles from './ControlsSection.module.css'

// Mouse and keyboard in a room: the remote and the room's own keys.
export function ControlsSection() {
  const { askBeforePaste, shortcuts: enabled } = preferences.value
  return <>
    <Section title="Remote" description="While you control the room's desktop.">
      <ToggleRow name="askBeforePaste" title="Ask before pasting into the desktop" description="Preview clipboard text before sharing it with the room."
        checked={askBeforePaste} onChange={(askBeforePaste) => updatePreferences({ askBeforePaste })} />
    </Section>
    <Section title="Keyboard shortcuts">
      <ToggleRow name="shortcuts" title="Use keyboard shortcuts" description="Single keys that control the room. They pause while you type or hold the remote."
        checked={enabled} onChange={(shortcuts) => updatePreferences({ shortcuts })} />
      <div class={`${styles.list} ${enabled ? '' : styles.dimmed}`}>
        {shortcuts.map(({ action, label, keys }) => <SettingRow key={action} title={label}>
          {keys.map((key) => <kbd class={styles.key} key={key}>{shortcutLabel(key)}</kbd>)}
        </SettingRow>)}
      </div>
    </Section>
  </>
}
