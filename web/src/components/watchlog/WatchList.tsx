import { useState } from 'preact/hooks'
import type { WatchPerson, Watchlog } from '../../api'
import { Icon, type IconName } from '../ui/Icon'
import { myList, type ListItem, type ListSection } from './list'
import { WatchListLine, type ListActions } from './WatchListLine'
import styles from './WatchList.module.css'

const sections: { id: ListSection; title: string; icon: IconName }[] = [
  { id: 'now', title: 'Watch now', icon: 'play' },
  { id: 'waiting', title: 'Waiting', icon: 'clock' },
  { id: 'want', title: 'Want to watch', icon: 'plus' },
  { id: 'new', title: 'New from a room', icon: 'eye' },
]
// Put away under the list.
const folded: { id: ListSection; title: string }[] = [
  { id: 'casual', title: 'Casually' }, { id: 'hold', title: 'On hold' }, { id: 'finished', title: 'Finished' }, { id: 'dropped', title: 'Dropped' },
]

// My list of shows (list.ts): what I can watch now, what waits and for
// whom, and what I want to watch. A line per show with its next episode to
// open; its menu says who I watch it with and keeps the list tidy.
export function WatchList({ log, people, self, here, playing, heading: Heading = 'h2', ...actions }: ListActions & {
  log: Watchlog
  people: WatchPerson[] // everyone
  self: string // my username
  here: ReadonlySet<string> // who else is in the room
  playing?: number // the anime being watched right now: first in its section, and marked
  heading?: 'h2' | 'h3' // the sections' headings: h3 in a window, whose title is h2
}) {
  // The show whose menu is open stays where it is meanwhile: a change made
  // in it moves nothing under the pointer.
  const [menu, setMenu] = useState<{ id: number; section: ListSection } | null>(null)
  const [unfolded, setUnfolded] = useState<ListSection | null>(null)
  const items = myList(log, self, here)
  const at = (i: ListItem) => (menu?.id === i.anime.id ? menu.section : i.section)
  const of = (section: ListSection) => items.filter((i) => at(i) === section)
    .sort((a, b) => Number(b.anime.id === playing) - Number(a.anime.id === playing))
  const line = (i: ListItem, first: boolean) => (
    <WatchListLine key={i.anime.id} item={i} log={log} people={people} self={self} here={here} first={first} playing={i.anime.id === playing}
      menu={menu?.id === i.anime.id} onMenu={() => setMenu(menu?.id === i.anime.id ? null : { id: i.anime.id, section: i.section })} {...actions} />
  )
  const open = unfolded && of(unfolded)
  return <>
    {of('now').length === 0 && <p class={styles.nothing}>Nothing to watch right now.</p>}
    {sections.map(({ id, title, icon }) => {
      const found = of(id)
      return found.length > 0 && (
        <section key={id} class={`${styles.section} ${styles[id] ?? ''}`} aria-label={title}>
          <Heading class={styles.heading}><Icon name={icon} size={16} />{title}<span class={styles.count}>{found.length}</span></Heading>
          <ul class={styles.list}>{found.map((i, n) => line(i, id === 'now' && n === 0))}</ul>
        </section>
      )
    })}
    <div class={styles.folds}>
      {folded.map(({ id, title }) => {
        const n = of(id).length
        return n > 0 && (
          <button key={id} type="button" class={styles.fold} aria-expanded={unfolded === id} onClick={() => setUnfolded(unfolded === id ? null : id)}>
            {title}<span class={styles.count}>{n}</span><Icon name="chevronDown" size={14} />
          </button>
        )
      })}
    </div>
    {open && open.length > 0 && <ul class={styles.list}>{open.map((i) => line(i, false))}</ul>}
  </>
}
