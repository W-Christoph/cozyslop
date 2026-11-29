import type { WatchAnime, WatchMode, WatchPerson, Watchlog } from '../../api'
import { Button, ButtonLink } from '../Button'
import { Avatar } from '../ui/Avatar'
import { Icon } from '../ui/Icon'
import { Cover } from './AnimeSearch'
import { aired, episodeAddress, latestPage, standing } from './airing'
import { lastEpisode } from './episodes'
import { modeNames, modes } from './FollowSelect'
import type { ListItem } from './list'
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
export function WatchListLine({ item: i, log, people, self, here, first, playing, menu, extra, onMenu, ...actions }: ListActions & {
  item: ListItem
  log: Watchlog
  people: WatchPerson[]
  self: string
  here: ReadonlySet<string>
  first?: boolean
  playing?: boolean
  menu: boolean // it is open
  extra?: string // more to say about it
  onMenu: () => void
}) {
  const { onShow, onEpisodes, onMode, onWith, onLock, onRemove } = actions
  const person = new Map(people.map((p) => [p.username, p]))
  const name = (u: string) => person.get(u)?.nickname ?? u
  const names = (us: string[]) => listed(us.map(name))
  const watchedOf = (u: string) => log.progress.find((p) => p.animeId === i.anime.id && p.username === u)?.watched ?? []
  const last = lastEpisode(i.watched)
  const isOut = aired(i.anime, i.next)
  const company = log.with.filter((w) => w.animeId === i.anime.id && (w.mode === 'auto' || w.mode === 'yes')).map((w) => w.username)
  const note = (users: string[], text: string, tone = '') => users.length > 0 && (
    <span class={`${styles.note} ${tone} ${users.every((u) => here.has(u)) ? '' : styles.away}`}>
      <span class={styles.faces}>{users.slice(0, 4).map((u) => <Avatar key={u} src={person.get(u)?.avatarUrl} size={18} />)}</span>{text}
    </span>
  )
  // Where I am, without what the buttons or the section say.
  const length = i.anime.episodes
  const mine = i.section === 'new' ? `You saw ep ${last}. Keep it on your list?`
    : i.watched.length === 0 ? (length !== null ? `${length} episode${length === 1 ? '' : 's'}` : 'Airing')
    : i.section === 'now' || i.section === 'waiting' && isOut || i.section === 'hold' ? `Up to ep ${last}${length !== null ? ` of ${length}` : ''}`
    : standing(i.anime, i.watched)
  // Who else is in the middle of it: those here, or else a few.
  const others = i.others.filter((u) => here.has(u)).length ? i.others.filter((u) => here.has(u)) : i.section === 'now' ? i.others.slice(0, 2) : []
  const meta = <>
    {note(i.here, `With ${names(i.here)}, who ${i.here.length === 1 ? 'is' : 'are'} here`, styles.ok)}
    {i.behind.length > 0 && <span class={styles.warn}>{i.behind.map((b) => `${name(b.username)} is ${b.by} behind`).join(', ')}</span>}
    {note(i.waiting, `Waiting for ${names(i.waiting)}`, styles.warn)}
    {i.waiting.map((u) => lastEpisode(watchedOf(u))).some((n) => n !== last) && (
      <span class={styles.dim}>{i.waiting.map((u) => `${name(u)} is at ep ${lastEpisode(watchedOf(u))}`).join(', ')}</span>
    )}
    <span class={`${styles.note} ${styles.dim}`}>{i.section === 'waiting' && !isOut && <Icon name="bell" size={14} />}{mine}</span>
    {i.section === 'now' && note(i.ahead, i.ahead.map((u) => `${name(u)} is at ep ${lastEpisode(watchedOf(u))}`).join(', '), styles.dim)}
    {i.section !== 'finished' && note(i.joined, `${names(i.joined)} joined for ep ${last}`, styles.dim)}
    {others.length > 0 && note(others, others.map((u) => `${name(u)} is at ep ${lastEpisode(watchedOf(u))}`).join(', '), styles.dim)}
    {i.section === 'want' && note(i.wanting, `${names(i.wanting)} ${i.wanting.length === 1 ? 'wants' : 'want'} this too`, i.wanting.some((u) => here.has(u)) ? styles.ok : styles.dim)}
    {extra && <span class={styles.dim}>{extra}</span>}
  </>
  return (
    <li class={`${styles.item} ${first ? styles.first : ''} ${playing ? styles.playing : ''}`}>
      {/* The title opens the show too: the cover is for the mouse only. */}
      <button type="button" class={styles.cover} tabIndex={-1} aria-hidden="true" onClick={() => onShow(i.anime)}><Cover anime={i.anime} size={first ? 84 : 60} /></button>
      <div class={styles.body}>
        <button type="button" class={styles.titleButton} title="Show details" onClick={() => onShow(i.anime)}>
          <span class={styles.title}>{i.anime.title}</span>
          {playing && <span class={styles.watching}>Watching now</span>}
        </button>
        <span class={styles.meta}>{meta}</span>
      </div>
      <div class={styles.acts}>
        {i.section === 'new' ? <>
          <Button size="sm" icon="check" onClick={() => onMode(i.anime, 'following')}>Keep</Button>
          <Button size="sm" variant="ghost" aria-label={`No, drop ${i.anime.title}`} title="Drop it: it leaves your list’s way, and what you saw stays" onClick={() => onMode(i.anime, 'dropped')}>No</Button>
        </> : <OpenButton item={i} primary={!!first} {...actions} />}
      </div>
      <Button size="sm" variant="ghost" icon="more" class={styles.more} aria-expanded={menu} aria-label={`More about ${i.anime.title}`} onClick={onMenu} />
      {menu && (
        <div class={styles.menu}>
          <span class={styles.menuLabel}>Watching it with</span>
          <div class={styles.chips} role="group" aria-label="Who you watch it with">
            <button type="button" class={`${styles.chip} ${styles.lock}`} aria-pressed={i.locked} aria-label="Keep it like this"
              title={i.locked ? 'Fixed: nobody is added or taken out by itself' : 'Keep it like this: add or take out nobody by itself'}
              onClick={() => onLock(i.anime, !i.locked)}><Icon name={i.locked ? 'lock' : 'unlock'} size={16} /></button>
            {people.filter((p) => p.username !== self).map((p) => {
              const on = company.includes(p.username)
              return (
                <button key={p.username} type="button" class={`${styles.chip} ${styles.person}`} aria-pressed={on}
                  title={on ? `You wait for ${p.nickname}` : `Wait for ${p.nickname}`} onClick={() => onWith(i.anime, p.username, !on)}>
                  <Avatar src={p.avatarUrl} size={20} />{p.nickname}
                </button>
              )
            })}
            <span class={styles.dim}>{!i.locked ? 'Found by itself when you watch together.' : company.length > 0 ? 'Fixed.' : 'Fixed: on your own.'}</span>
          </div>
          <span class={styles.menuLabel}>On my list as</span>
          <div class={styles.chips} role="group" aria-label="On my list as">
            {modes.map((m) => <button key={m} type="button" class={styles.chip} aria-pressed={i.mode === m} onClick={() => onMode(i.anime, m)}>{modeNames[m]}</button>)}
          </div>
          <span class={styles.menuLabel}>More</span>
          <div class={styles.chips}>
            <Button size="sm" onClick={() => onEpisodes(i.anime)}>Episodes…</Button>
            <Button size="sm" onClick={() => onShow(i.anime)}>Details…</Button>
            <Button size="sm" variant="danger-outline" icon="trash" onClick={() => onRemove(i.anime)}>Remove from my list</Button>
          </div>
        </div>
      )}
    </li>
  )
}

// The next episode where the show is watched: in the room's Firefox, or a
// tab of this browser. Where only the latest one's page is known (the site's
// addresses do not say the episode), that one, whose site leads on; where
// nothing is, the show's window, where the address is set.
function OpenButton({ item: i, primary, onShow, onPlay, links }: ListActions & { item: ListItem; primary: boolean }) {
  if (!onPlay && !links || i.section === 'finished' || i.section === 'dropped' || !aired(i.anime, i.next)) return null
  const latest = latestPage(i.anime)
  const address = episodeAddress(i.anime, i.next)
  const page = address ? { episode: i.next, address } : latest
  if (!page) {
    return <Button size="sm" variant="ghost" icon="link" title="Set the address of an episode’s page, to open the next one from here"
      aria-label={`Where to watch ${i.anime.title}?`} onClick={() => onShow(i.anime)}>Where to watch?</Button>
  }
  const n = page.episode
  const about = address ? '' : `Only episode ${n}’s page is known; the site leads on from there. `
  const text = !address ? `Open ep ${n}` : i.waiting.length > 0 ? `Ep ${n} anyway` : `Ep ${n}`
  // The visible text starts the accessible name.
  const label = `${text}: open ${i.anime.title}${onPlay ? ', for everyone here' : ''}`
  const variant = !address || i.waiting.length > 0 ? 'ghost' : primary ? 'primary' : 'secondary'
  return onPlay
    ? <Button size="sm" icon="play" variant={variant} aria-label={label} title={`${about}Open episode ${n} in the room’s Firefox, for everyone here`} onClick={() => onPlay(i.anime, n)}>{text}</Button>
    : <ButtonLink size="sm" icon="play" variant={variant} aria-label={label} title={`${about}${page.address}`} href={page.address} target="_blank" rel="noreferrer noopener">{text}</ButtonLink>
}
