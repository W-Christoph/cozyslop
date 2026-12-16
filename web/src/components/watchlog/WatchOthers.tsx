import { useState } from 'preact/hooks'
import type { WatchAnime, WatchPerson, Watchlog } from '../../api'
import { Button } from '../Button'
import { Avatar } from '../ui/Avatar'
import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { Cover } from './AnimeSearch'
import { othersList, type OthersItem } from './others'
import { otherTitle, titleOf } from './titles'
import styles from './WatchOthers.module.css'

// Whose Want to watch is shown: everyone's, those here, or one person's.
type Whose = { all: true } | { here: true } | { username: string }

const MAX_FACES = 6 // on a line; the show's window has them all

// What the others want to watch (others.ts): what I want to as well first,
// then what is not on my list yet, to want too. A show's name opens the show.
export function WatchOthers({ log, people, self, here, room, heading: Heading = 'h2', onShow, onWant }: {
  log: Watchlog
  people: WatchPerson[] // everyone, me first
  self: string // my username
  here: ReadonlySet<string> // who else is in the room
  room: boolean // in a room: those here are marked
  heading?: 'h2' | 'h3'
  onShow: (anime: WatchAnime) => void
  onWant: (anime: WatchAnime) => void // on my list for later
}) {
  const [whose, setWhose] = useState<Whose>({ all: true })
  const person = new Map(people.map((p) => [p.username, p]))
  const all = othersList(log, self, here)
  // Who wants to watch anything, those here first.
  const listed = people.filter((p) => p.username !== self && all.some((i) => i.people.some((w) => w.username === p.username)))
    .sort((a, b) => Number(here.has(b.username)) - Number(here.has(a.username)))
  const one = 'username' in whose ? person.get(whose.username) : undefined
  const only = one ? new Set([one.username]) : 'here' in whose ? here : undefined
  const items = only ? othersList(log, self, here, only) : all
  const both = items.filter((i) => i.section === 'both'), theirs = items.filter((i) => i.section === 'theirs')
  const common = (username: string) => all.filter((i) => i.section === 'both' && i.people.some((w) => w.username === username)).length
  if (listed.length === 0) {
    return <EmptyState icon="users" title="Nobody else wants to watch anything yet">
      <p class={styles.text}>When others put shows on their Want to watch, you see them here, and which you want to watch too.</p>
    </EmptyState>
  }
  const line = (i: OthersItem) => <OthersLine key={i.anime.id} item={i} person={person} here={room ? here : null} onShow={onShow} onWant={onWant} />
  const whom = one ? one.nickname : 'here' in whose ? 'those here' : 'the others'
  return <>
    <div class={styles.whose} role="group" aria-label="Whose Want to watch">
      <button type="button" class={styles.pick} aria-pressed={'all' in whose} onClick={() => setWhose({ all: true })}><Icon name="users" size={14} />Everyone</button>
      {room && here.size > 0 && (
        <button type="button" class={styles.pick} aria-pressed={'here' in whose} onClick={() => setWhose({ here: true })}>Here</button>
      )}
      {listed.map((p) => (
        <button key={p.username} type="button" class={`${styles.pick} ${room && here.has(p.username) ? styles.isHere : ''}`}
          aria-pressed={one?.username === p.username} title={`You both want to watch ${common(p.username)}`} onClick={() => setWhose({ username: p.username })}>
          <Avatar src={p.avatarUrl} size={20} />{p.nickname}<span class={styles.count}>{common(p.username)}</span>
        </button>
      ))}
    </div>
    {one && items.length > 0 && (
      <p class={styles.summary}>{one.nickname} wants to watch {items.length} you have not started. You want to watch <strong>{both.length}</strong> of them too.</p>
    )}
    {items.length === 0 && <p class={styles.nothing}>{one ? `Nothing on ${one.nickname}’s Want to watch that you have not started.` : 'Nobody here wants to watch anything you have not started.'}</p>}
    {both.length > 0 && (
      <section class={styles.section} aria-label="You both want to watch">
        <Heading class={styles.heading}><Icon name="play" size={16} />You both want to watch<span class={styles.count}>{both.length}</span></Heading>
        <p class={styles.about}>On your Want to watch, and {one ? `${one.nickname}’s` : 'theirs'}: something to start together.</p>
        <ul class={styles.list}>{both.map(line)}</ul>
      </section>
    )}
    {theirs.length > 0 && (
      <section class={styles.section} aria-label="Not on your list">
        <Heading class={styles.heading}><Icon name="plus" size={16} />Not on your list<span class={styles.count}>{theirs.length}</span></Heading>
        <p class={styles.about}>What {whom} want{one ? 's' : ''} to watch. Want to watch one too, and it moves up above.</p>
        <ul class={styles.list}>{theirs.map(line)}</ul>
      </section>
    )}
  </>
}

// One show, and who wants to watch it.
function OthersLine({ item: i, person, here, onShow, onWant }: {
  item: OthersItem
  person: Map<string, WatchPerson>
  here: ReadonlySet<string> | null // in a room, who else is there
  onShow: (anime: WatchAnime) => void
  onWant: (anime: WatchAnime) => void
}) {
  const a = i.anime
  const about = [otherTitle(a), a.episodes !== null ? `${a.episodes} episode${a.episodes === 1 ? '' : 's'}` : a.nextAiringAt !== null ? 'Still airing' : ''].filter(Boolean).join(' · ')
  const shown = i.people.slice(0, i.people.length > MAX_FACES ? MAX_FACES - 1 : MAX_FACES)
  const more = i.people.length - shown.length
  return (
    <li class={styles.item}>
      <button type="button" class={styles.cover} tabIndex={-1} aria-hidden="true" onClick={() => onShow(a)}><Cover anime={a} size={60} /></button>
      <div class={styles.body}>
        <button type="button" class={styles.titleButton} title="Show details" onClick={() => onShow(a)}>
          <span class={styles.title}>{titleOf(a)}</span>
          {about && <span class={styles.other}>{about}</span>}
        </button>
        <ul class={styles.marks} aria-label="Who wants to watch it">
          {shown.map((w) => {
            const p = person.get(w.username)
            return p && (
              <li key={w.username} class={`${styles.mark} ${here?.has(w.username) ? styles.isHere : ''}`} title={here?.has(w.username) ? 'Here' : undefined}>
                <Avatar src={p.avatarUrl} size={18} />{p.nickname}
              </li>
            )
          })}
          {more > 0 && <li class={styles.mark}>+{more} more</li>}
        </ul>
      </div>
      {i.section === 'theirs' && (
        <div class={styles.acts}>
          <Button size="sm" icon="plus" variant="secondary" aria-label={`Want to watch ${titleOf(a)}`} title="Put it on your list, under Want to watch" onClick={() => onWant(a)}>Want to watch</Button>
        </div>
      )}
    </li>
  )
}
