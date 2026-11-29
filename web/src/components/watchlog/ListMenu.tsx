import { useId } from 'preact/hooks'
import type { WatchPerson } from '../../api'
import { Button } from '../Button'
import { Avatar } from '../ui/Avatar'
import { Icon } from '../ui/Icon'
import { Switch } from '../ui/Switch'
import { modeNames, modes } from './FollowSelect'
import type { ListItem } from './list'
import type { ListActions } from './WatchListLine'
import styles from './ListMenu.module.css'

// What can be done to a show on my list, under its line: who I watch it
// with, how it is on my list, and what opens or removes it.
export function ListMenu({ item: i, people, company, onWith, onLock, onMode, onEpisodes, onShow, onRemove }: ListActions & {
  item: ListItem
  people: WatchPerson[] // the others
  company: readonly string[] // whom of them I watch it with
}) {
  const id = useId()
  return (
    <div class={styles.menu}>
      <div class={styles.group}>
        <div class={styles.head}>
          <span class={styles.label}>Watching it with</span>
          <div class={styles.auto}>
            <label for={id}>
              <span class={styles.autoTitle}>Update by itself</span>
              <span class={styles.about}>{!i.locked ? 'Adds who you watch it with in rooms.' : company.length > 0 ? 'Stays like this until you change it.' : 'On your own until you change it.'}</span>
            </label>
            <Switch id={id} checked={!i.locked} onChange={(on) => onLock(i.anime, !on)} />
          </div>
        </div>
        <div class={styles.people} role="group" aria-label="Who you watch it with">
          {people.map((p) => {
            const on = company.includes(p.username)
            return (
              <button key={p.username} type="button" class={styles.person} aria-pressed={on}
                title={on ? `You wait for ${p.nickname}` : `Wait for ${p.nickname}`} onClick={() => onWith(i.anime, p.username, !on)}>
                <Avatar src={p.avatarUrl} size={22} /><span>{p.nickname}</span><Icon name={on ? 'check' : 'plus'} size={14} />
              </button>
            )
          })}
          {people.length === 0 && <span class={styles.about}>There is nobody else yet.</span>}
        </div>
      </div>
      <div class={styles.group}>
        <div class={styles.head}>
          <span class={styles.label}>On my list as</span>
          <span class={styles.about}>{i.section === 'finished' ? 'You have watched all of it.' : about[i.mode]}</span>
        </div>
        <div class={styles.row}>
          <div class={styles.modes} role="group" aria-label="On my list as">
            {modes.map((m) => <button key={m} type="button" aria-pressed={i.mode === m} onClick={() => onMode(i.anime, m)}>{modeNames[m]}</button>)}
          </div>
          <div class={styles.acts}>
            <Button size="sm" variant="ghost" icon="check" onClick={() => onEpisodes(i.anime)}>Episodes…</Button>
            <Button size="sm" variant="ghost" icon="info" onClick={() => onShow(i.anime)}>Details…</Button>
            <Button size="sm" variant="danger-ghost" icon="trash" title="Remove it from my list" aria-label="Remove from my list" onClick={() => onRemove(i.anime)}>Remove</Button>
          </div>
        </div>
      </div>
    </div>
  )
}

// What being on the list as this does.
const about: Record<ListItem['mode'], string> = {
  planned: 'For later, under Want to watch.',
  new: 'You saw an episode in a room. Keep it, or drop it.',
  following: 'Comes up in Watch now whenever there is an episode for you.',
  casual: 'Comes up only when someone here watches it. Nobody waits for you.',
  hold: 'Put away: it was left alone. Watching brings it back.',
  dropped: 'Put away under Dropped. What you watched stays.',
}
