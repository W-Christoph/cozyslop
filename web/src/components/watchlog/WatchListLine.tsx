import type { WatchAnime, WatchMode, WatchPerson, Watchlog } from '../../api'
import { Button, ButtonLink } from '../Button'
import { Avatar } from '../ui/Avatar'
import { Icon } from '../ui/Icon'
import { Cover } from './AnimeSearch'
import { aired, airsIn, airsOn, episodeAddress, latestPage, standing } from './airing'
import { lastEpisode } from './episodes'
import type { ListItem } from './list'
import { ListMenu } from './ListMenu'
import { titleOf } from './titles'
import styles from './WatchListLine.module.css'

// What one does to a show on the list.
export interface ListActions {
  onShow: (anime: WatchAnime) => void
  onEpisodes: (anime: WatchAnime) => void // mine
  onMode: (anime: WatchAnime, mode: WatchMode) => void
  onWith: (anime: WatchAnime, username: string, on: boolean) => void
  onLock: (anime: WatchAnime, locked: boolean) => void // who I watch it with is fixed
  onRemove: (anime: WatchAnime) => void // off my list
  onPlay?: (anime: WatchAnime, episode: number) => void // opens the episode in the room's Firefox
  links?: boolean // without onPlay, an episode opens in a tab of this browser
}

const listed = (names: string[]) => (names.length > 1 ? `${names.slice(0, -1).join(', ')} and ${names[names.length - 1]}` : names[0])

// A show on my list, with its menu.
export function WatchListLine({ item: i, log, people, self, here, playing, menu, extra, onMenu, ...actions }: ListActions & {
  item: ListItem
  log: Watchlog
  people: WatchPerson[]
  self: string
  here: ReadonlySet<string>
  playing?: boolean
  menu: boolean // it is open
  extra?: string // more to say about it
  onMenu: () => void
}) {
  const { onShow, onEpisodes, onMode } = actions
  const person = new Map(people.map((p) => [p.username, p]))
  const name = (u: string) => person.get(u)?.nickname ?? u
  const names = (us: string[]) => listed(us.map(name))
  const watchedOf = (u: string) => log.progress.find((p) => p.animeId === i.anime.id && p.username === u)?.watched ?? []
  const last = lastEpisode(i.watched)
  const isOut = aired(i.anime, i.next)
  const company = log.with.filter((w) => w.animeId === i.anime.id && (w.mode === 'auto' || w.mode === 'yes')).map((w) => w.username)
  const faces = (users: string[]) => <span class={styles.faces}>{users.slice(0, 4).map((u) => <Avatar key={u} src={person.get(u)?.avatarUrl} size={18} />)}</span>
  // Each opens the show, where who has watched what is.
  const chip = (users: string[], text: string, tone = '') => users.length > 0 && (
    <li><button type="button" class={`${styles.mark} ${tone} ${users.every((u) => here.has(u)) ? '' : styles.away}`} title="Who has watched what"
      onClick={() => onShow(i.anime)}>{faces(users)}<span>{text}</span></button></li>
  )
  const standsAt = (u: string) => {
    const n = lastEpisode(watchedOf(u))
    return n > 0 ? `is at ep ${n}` : 'has not started'
  }
  const each = (users: string[]) => users.map((u) => `${name(u)} ${standsAt(u)}`).join(', ')
  // Where I am, without what the section or the next episode says.
  const standsMine = i.section === 'new' ? `You saw ep ${last}. Keep it on your list?`
    : i.section === 'finished' || i.section === 'dropped' ? standing(i.anime, i.watched)
    : !isOut ? (last > 0 ? 'Up to date' : 'Not aired yet')
    : last > 0 ? `Up to ep ${last}` : 'Not started'
  // Who else is in the middle of it: those here, or else a few.
  const othersHere = i.others.filter((u) => here.has(u))
  const others = othersHere.length > 0 ? othersHere : i.section === 'now' ? i.others.slice(0, 2) : []
  const level = i.here.filter((u) => !i.behind.some((b) => b.username === u))
  // With where they are, if not where I am.
  const waitedFor = (u: string) => {
    const n = lastEpisode(watchedOf(u))
    return n === last ? name(u) : `${name(u)} (${n > 0 ? `ep ${n}` : 'not started'})`
  }
  const marks = [
    chip(level, names(level), styles.ok),
    ...i.behind.map((b) => chip([b.username], `${name(b.username)} is ${b.by} behind`, styles.warn)),
    chip(i.waiting, `Waiting for ${listed(i.waiting.map(waitedFor))}`, styles.warn),
    i.section === 'now' && chip(i.ahead, each(i.ahead)),
    i.section !== 'finished' && chip(i.joined, `${names(i.joined)} joined for ep ${last}`),
    chip(others, each(others)),
    i.section === 'want' && chip(i.wanting, `${names(i.wanting)} ${i.wanting.length === 1 ? 'wants' : 'want'} this too`, i.wanting.some((u) => here.has(u)) ? styles.ok : ''),
  ].filter(Boolean)
  const acts = i.section === 'new' ? <>
    <Button size="sm" icon="check" onClick={() => onMode(i.anime, 'following')}>Keep</Button>
    <Button size="sm" variant="ghost" aria-label={`No, drop ${titleOf(i.anime)}`} title="Drop it: it leaves your list’s way, and what you saw stays" onClick={() => onMode(i.anime, 'dropped')}>No</Button>
  </> : openButton({ item: i, ...actions })
  const airs = i.next === i.anime.nextEpisode ? i.anime.nextAiringAt : null
  const next = i.section !== 'new' && i.section !== 'finished' && i.section !== 'dropped' && (
    <button type="button" class={`${styles.next} ${i.section === 'waiting' ? styles.held : ''}`} title="Your episodes"
      onClick={() => onEpisodes(i.anime)}>
      <small>Next</small>
      <strong>Ep {i.next}</strong>
      {isOut ? <small>{i.anime.episodes !== null ? `of ${i.anime.episodes}` : 'ongoing'}</small> : (
        <small class={styles.airs} title={airs !== null ? `Airs ${airsOn(airs)}` : undefined}>
          <Icon name="bell" size={12} />{airs !== null ? <><span class={styles.hidden}>airs </span>{airsIn(airs)}</> : 'not out yet'}
        </small>
      )}
    </button>
  )
  return (
    <li class={`${styles.item} ${playing ? styles.playing : ''} ${actions.onPlay || actions.links || i.section === 'new' ? '' : styles.noActs}`}>
      {/* The title opens the show too: the cover is for the mouse only. */}
      <button type="button" class={styles.cover} tabIndex={-1} aria-hidden="true" onClick={() => onShow(i.anime)}><Cover anime={i.anime} size={72} /></button>
      <div class={styles.body}>
        <button type="button" class={styles.titleButton} title="Show details" onClick={() => onShow(i.anime)}>
          <span class={styles.title}>{titleOf(i.anime)}</span>
          {playing && <span class={styles.watching}>Watching now</span>}
        </button>
        <span class={styles.status}>{[standsMine, extra].filter(Boolean).join(' · ')}</span>
        {marks.length > 0 && <ul class={styles.marks} aria-label="Who watches it">{marks}</ul>}
      </div>
      {(next || acts) && <div class={styles.foot}>{next}{acts && <div class={styles.acts}>{acts}</div>}</div>}
      <Button size="sm" variant="ghost" icon="more" class={styles.more} aria-expanded={menu} aria-label={`More about ${titleOf(i.anime)}`} onClick={onMenu} />
      {menu && <ListMenu item={i} people={people.filter((p) => p.username !== self)} company={company} {...actions} />}
    </li>
  )
}

// The next episode where the show is watched: in the room's Firefox, or a
// tab of this browser. Where only the latest one's page is known (the site's
// addresses do not say the episode), that one, whose site leads on; where
// nothing is, the show's window, where the address is set.
function openButton({ item: i, onShow, onPlay, links }: ListActions & { item: ListItem }) {
  if (!onPlay && !links || i.section === 'finished' || i.section === 'dropped' || !aired(i.anime, i.next)) return null
  const latest = latestPage(i.anime)
  const address = episodeAddress(i.anime, i.next)
  const page = address ? { episode: i.next, address } : latest
  if (!page) {
    return <Button size="sm" variant="ghost" icon="link" title="Set the address of an episode’s page, to open the next one from here"
      aria-label={`Where to watch ${titleOf(i.anime)}?`} onClick={() => onShow(i.anime)}>Where to watch?</Button>
  }
  const n = page.episode
  const about = address ? '' : `Only episode ${n}’s page is known; the site leads on from there. `
  const text = address && i.waiting.length > 0 ? `Open ep ${n} anyway` : `Open ep ${n}`
  // The visible text starts the accessible name.
  const label = `${text}: ${titleOf(i.anime)}${onPlay ? ', for everyone here' : ''}`
  const variant = !address || i.waiting.length > 0 ? 'ghost' : i.section === 'now' ? 'primary' : 'secondary'
  return onPlay
    ? <Button size="sm" icon="play" variant={variant} aria-label={label} title={`${about}Open episode ${n} in the room’s Firefox, for everyone here`} onClick={() => onPlay(i.anime, n)}>{text}</Button>
    : <ButtonLink size="sm" icon="play" variant={variant} aria-label={label} title={`${about}${page.address}`} href={page.address} target="_blank" rel="noreferrer noopener">{text}</ButtonLink>
}
