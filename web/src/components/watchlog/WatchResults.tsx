import { useEffect, useState } from 'preact/hooks'
import { watchlog, type WatchAnime, type WatchLink, type WatchPerson, type Watchlog } from '../../api'
import { Button } from '../Button'
import { Notice } from '../ui/Notice'
import { LoadingIndicator } from '../ui/Spinner'
import { Cover, useAniList } from './AnimeSearch'
import { modeNames } from './FollowSelect'
import { WatchListLine, type ListActions } from './WatchListLine'
import { dayName } from './WatchHistory'
import { matches, myList } from './list'
import { otherTitle, titleOf } from './titles'
import styles from './WatchResults.module.css'

type Props = ListActions & {
  text: string
  log: Watchlog
  people: WatchPerson[]
  self: string
  here: ReadonlySet<string>
  busy: boolean // a show is being added
  heading?: 'h2' | 'h3'
  onAdd: (anime: WatchAnime, mode: 'planned' | 'following') => void
}

// What the watchlog's search finds: shows on my list, wherever they are on
// it, with when I watched them last; and shows to add, those on the server
// first, then AniList's.
export function WatchResults({ text, ...props }: Props) {
  const { results, busy, error } = useAniList(text)
  return <ResultsView text={text} {...props} found={results} searching={busy} error={error} />
}

export function ResultsView({ text, log, people, self, here, busy, heading: Heading = 'h2', found, searching, error, onAdd, ...actions }: Props & { found: WatchAnime[]; searching: boolean; error: string }) {
  const [menu, setMenu] = useState(0) // the show whose menu is open
  const all = myList(log, self, here)
  const onList = new Set(all.map((i) => i.anime.id))
  const mine = all.filter((i) => matches(i.anime, text))
    .sort((a, b) => (b.watchedAt || b.changedAt) - (a.watchedAt || a.changedAt))
  const known = new Map(log.anime.filter((a) => matches(a, text)).map((a) => [a.id, a]))
  const others = [...known.values(), ...found.filter((a) => !known.has(a.id))].filter((a) => !onList.has(a.id))
  const name = new Map(people.map((p) => [p.username, p.nickname]))
  const about = (a: WatchAnime) => {
    const watching = log.follows.filter((f) => f.animeId === a.id && f.username !== self && f.mode === 'following').map((f) => name.get(f.username) ?? f.username)
    return [otherTitle(a), a.year, a.episodes && `${a.episodes} episodes`,
      watching.length > 0 && `${watching.join(', ')} ${watching.length === 1 ? 'is' : 'are'} watching this`].filter(Boolean).join(' · ')
  }
  return <>
    {mine.length > 0 && (
      <section class={styles.section}>
        <Heading class={styles.heading}>On your list</Heading>
        <ul class={styles.list}>
          {mine.map((i) => <WatchListLine key={i.anime.id} item={i} log={log} people={people} self={self} here={here} menu={menu === i.anime.id}
            onMenu={() => setMenu(menu === i.anime.id ? 0 : i.anime.id)} {...actions}
            extra={[i.section !== 'now' && i.section !== 'waiting' && i.section !== 'finished' && modeNames[i.mode], i.watchedAt > 0 && `Watched ${dayName(i.watchedAt).replace(/^(Today|Yesterday)$/, (d) => d.toLowerCase())}`].filter(Boolean).join(' · ')} />)}
        </ul>
      </section>
    )}
    <section class={styles.section}>
      <Heading class={styles.heading}>Add to your list {searching && <LoadingIndicator />}</Heading>
      {error && <Notice tone="error" compact>{error}</Notice>}
      {others.length > 0 ? (
        <ul class={styles.list}>
          {others.map((a) => (
            <li key={a.id} class={styles.item}>
              <Cover anime={a} size={60} />
              <div class={styles.body}><span class={styles.title}>{titleOf(a)}</span><span class={styles.meta}>{about(a)}</span></div>
              <div class={styles.acts}>
                <Button size="sm" icon="plus" variant="primary" disabled={busy} aria-label={`Want to watch ${titleOf(a)}`} onClick={() => onAdd(a, 'planned')}>Want to watch</Button>
                <Button size="sm" variant="ghost" disabled={busy} aria-label={`Watching ${titleOf(a)}`} onClick={() => onAdd(a, 'following')}>Watching</Button>
              </div>
            </li>
          ))}
        </ul>
      ) : !searching && !error && <p class={styles.message}>{text.length < 2 ? 'Type a little more.' : 'Nothing else found.'}</p>}
    </section>
  </>
}

// Whether a search is the address of a page, pasted.
export const isAddress = (text: string) => /^https?:\/\/\S+$/i.test(text)

// The episode a pasted address is saved for: the one it says, or the first.
export const linkEpisode = (link: WatchLink) => link.episode || 1

type LinkProps = {
  log: Watchlog
  self: string
  busy: boolean // a show is being added
  heading?: 'h2' | 'h3'
  onAdd: (anime: WatchAnime, mode: 'planned' | 'following', link: WatchLink) => void
  onSave: (anime: WatchAnime, link: WatchLink) => void // the address, for a show on my list
}

// What a pasted address of an episode's page is: the show it may be, to put
// on my list with the address, so that its episodes open from the list
// before anyone watched one; asked once typing pauses.
export function LinkResults({ url, ...props }: LinkProps & { url: string }) {
  const [link, setLink] = useState<WatchLink | null>(null)
  const [searching, setSearching] = useState(true)
  const [error, setError] = useState('')
  useEffect(() => {
    let current = true
    setLink(null)
    setError('')
    setSearching(true)
    const timer = window.setTimeout(() => {
      watchlog.link(url)
        .then((found) => { if (current) setLink(found) })
        .catch((e) => { if (current) setError(e instanceof Error ? e.message : 'Something went wrong.') })
        .finally(() => { if (current) setSearching(false) })
    }, 300)
    return () => { current = false; window.clearTimeout(timer) }
  }, [url])
  return <LinkView link={link} searching={searching} error={error} {...props} />
}

export function LinkView({ link, searching, error, log, self, busy, heading: Heading = 'h2', onAdd, onSave }: LinkProps & { link: WatchLink | null; searching: boolean; error: string }) {
  const listed = new Set(log.follows.filter((f) => f.username === self).map((f) => f.animeId))
  return (
    <section class={styles.section}>
      <Heading class={styles.heading}>Add from an episode’s address {searching && <LoadingIndicator />}</Heading>
      {error && <Notice tone="error" compact>{error}</Notice>}
      {link && <>
        <p class={`${styles.message} ${styles.said}`}>
          The address says <strong class={styles.title}>{link.title}</strong>{link.episode ? <>, episode {link.episode}</> : <>, but not the episode: it’s saved as episode 1’s page</>}.
          Pick the show, and its episodes open from your list.
        </p>
        {link.results.length > 0 ? (
          <ul class={styles.list}>
            {link.results.map((a) => (
              <li key={a.id} class={styles.item}>
                <Cover anime={a} size={60} />
                <div class={styles.body}><span class={styles.title}>{titleOf(a)}</span><span class={styles.meta}>{[listed.has(a.id) && 'On your list', otherTitle(a), a.year, a.episodes && `${a.episodes} episodes`].filter(Boolean).join(' · ')}</span></div>
                <div class={styles.acts}>
                  {listed.has(a.id)
                    ? <Button size="sm" icon="link" variant="primary" disabled={busy} aria-label={`Save the address for ${titleOf(a)}`} onClick={() => onSave(a, link)}>Save address</Button>
                    : <>
                      <Button size="sm" icon="plus" variant="primary" disabled={busy} aria-label={`Want to watch ${titleOf(a)}`} onClick={() => onAdd(a, 'planned', link)}>Want to watch</Button>
                      <Button size="sm" variant="ghost" disabled={busy} aria-label={`Watching ${titleOf(a)}`} onClick={() => onAdd(a, 'following', link)}>Watching</Button>
                    </>}
                </div>
              </li>
            ))}
          </ul>
        ) : <p class={styles.message}>AniList found nothing. Search for the show by name, and set the address in its window.</p>}
      </>}
    </section>
  )
}
