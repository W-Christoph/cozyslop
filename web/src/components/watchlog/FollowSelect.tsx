import type { WatchMode } from '../../api'
import styles from './FollowSelect.module.css'

export const modeNames: Record<WatchMode, string> = {
  planned: 'Want to watch', new: 'New', following: 'Watching', casual: 'Casually', hold: 'Left alone', dropped: 'Dropped',
}
// Those to choose from: new is how a room puts a show on a list, and hold
// what becomes of one that is left alone.
export const modes = ['planned', 'following', 'casual', 'dropped'] as const

// How a show is on someone's list, to choose. What they watched stays either
// way.
export function FollowSelect({ mode, who, onChange }: {
  mode: WatchMode | null // null: it is not on their list
  who: string // "you", or their nickname
  onChange: (mode: WatchMode) => void
}) {
  return (
    <select class={styles.select} value={mode ?? ''} aria-label={`How this show is on ${who === 'you' ? 'your' : `${who}’s`} list`}
      title={followAbout(mode, who)} onChange={(e) => onChange(e.currentTarget.value as WatchMode)}>
      {mode === null && <option value="" disabled>Not on the list</option>}
      {(mode === 'new' || mode === 'hold') && <option value={mode} disabled>{modeNames[mode]}</option>}
      {modes.map((m) => <option key={m} value={m}>{modeNames[m]}</option>)}
    </select>
  )
}

// What a mode means for the others.
export function followAbout(mode: WatchMode | null, who: string) {
  const they = who === 'you' ? 'you' : 'they'
  return mode === 'following' ? `Who watches it with ${who} waits for ${who}.`
    : mode === 'casual' ? `Nobody waits for ${who}. What ${they} see when ${they} are there is still counted.`
    : mode === null || mode === 'new' ? '' : `Nobody waits for ${who}. What was watched stays.`
}
