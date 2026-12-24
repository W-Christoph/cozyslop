import { useEffect, useRef, useState } from 'preact/hooks'
import { errorText, type WatchAnime, type WatchMode, type WatchPerson, type WatchRange } from '../../api'
import { Button, ButtonLink } from '../Button'
import { Modal } from '../Modal'
import { Avatar } from '../ui/Avatar'
import { Badge } from '../ui/Badge'
import { Input } from '../ui/Field'
import { Icon } from '../ui/Icon'
import { Notice } from '../ui/Notice'
import { Cover } from './AnimeSearch'
import { aired, airsIn, airsOn, latestPage, standing } from './airing'
import { CoverModal } from './CoverModal'
import { EpisodeBar } from './EpisodeBar'
import { FollowSelect, modeNames } from './FollowSelect'
import { countEpisodes, finished, nextEpisode } from './episodes'
import { otherTitle, titleOf } from './titles'
import { WindowError } from './WindowError'
import styles from './ShowDialog.module.css'

// One show with everything to do about it: who has watched how far, with
// the next episode to tick and how they follow it for each person one may
// change;
// when its next episode airs, its latest episode to open (as the list opens
// the next) and where it is watched; and, under the cover, the show itself,
// to bring up to date from AniList or, for admins, remove for everyone.
export function ShowDialog({ anime, people, self, playing, busy, error, watchedOf, modeOf, mayChange, mayRemove, names, links, onUnlink, onEpisodes, onSet, onFollow, onAddress, onPlay, onRefresh, onRemove, onClose }: {
  anime: WatchAnime
  people: WatchPerson[] // me, and everyone who has it on their list
  self: string // my username
  playing: boolean // the room is watching it
  busy: boolean // AniList is being asked
  error?: string // what a change here ran into
  watchedOf: (username: string) => readonly WatchRange[]
  modeOf: (username: string) => WatchMode | null
  mayChange: (username: string) => boolean
  mayRemove: boolean // for everyone: admins
  names: string[] // what plays under these names is recognised as this show
  links?: boolean // without onPlay, an episode opens in a tab of this browser
  onUnlink?: (name: string) => void // admins: forget one linked by mistake
  onEpisodes: (person: WatchPerson) => void
  onSet: (username: string, episode: number) => void // ticks one episode
  onFollow: (username: string, mode: WatchMode) => void
  onAddress: (url: string) => Promise<string> // where it is watched: answers it as it was saved, throws what is wrong with it
  onPlay?: (episode: number) => void // opens the episode in the room's Firefox
  onRefresh: () => void
  onRemove: () => void
  onClose: () => void
}) {
  // A second click right after the first is not meant for the next episode.
  const last = useRef(0)
  const tick = (username: string, episode: number) => {
    if (Date.now() - last.current < 600) return
    last.current = Date.now()
    onSet(username, episode)
  }
  const known = anime.watchUrl ?? ''
  const [address, setAddress] = useState(known)
  const [enlarged, setEnlarged] = useState(false)
  const [saving, setSaving] = useState(false)
  const [saved, setSaved] = useState(false) // says so until something else is typed
  const [addressError, setAddressError] = useState('')
  // Learned in a room meanwhile; what someone is typing stays.
  const before = useRef(known)
  useEffect(() => {
    if (address.trim() === before.current) setAddress(known)
    before.current = known
  }, [known])
  async function saveAddress(e: Event) {
    e.preventDefault()
    setSaving(true)
    setSaved(false)
    setAddressError('')
    try {
      // As the server writes it, which may be what was saved already.
      setAddress(await onAddress(address.trim()))
      setSaved(true)
    } catch (err) {
      setAddressError(errorText(err))
    } finally {
      setSaving(false)
    }
  }
  const airs = anime.nextEpisode !== null && anime.nextAiringAt !== null ? { episode: anime.nextEpisode, at: anime.nextAiringAt } : null
  const latest = onPlay || links ? latestPage(anime) : null
  const site = latest ? hostOf(latest.address) : ''
  return (
    <Modal title={titleOf(anime)} size="lg" onClose={onClose}>
      <div class={`${styles.layout} ${people.length === 1 ? styles.alone : ''}`}>
        <div class={styles.side}>
          {anime.coverUrl
            ? <button type="button" class={styles.cover} title="Enlarge the cover" aria-label="Enlarge the cover" onClick={() => setEnlarged(true)}><Cover anime={anime} size={300} large class={styles.coverImage} /></button>
            : <span class={styles.cover}><Cover anime={anime} size={300} class={styles.coverImage} /></span>}
          <div class={styles.manage}>
            <ButtonLink size="sm" variant="ghost" icon="link" href={`https://anilist.co/anime/${anime.id}`} target="_blank" rel="noreferrer noopener">Open on AniList</ButtonLink>
            <Button size="sm" variant="ghost" icon="refresh" disabled={busy} title="Fetch the title, cover and number of episodes again" onClick={onRefresh}>{busy ? 'Updating…' : 'Update from AniList'}</Button>
            {mayRemove && <Button size="sm" variant="danger-ghost" icon="trash" onClick={onRemove}>Remove for everyone</Button>}
          </div>
        </div>
        <div class={styles.main}>
          <div class={styles.about}>
            {otherTitle(anime) && <span class={styles.other}>{otherTitle(anime)}</span>}
            <span class={styles.facts}>
              <span>{anime.episodes !== null ? `${anime.episodes} episode${anime.episodes === 1 ? '' : 's'}` : 'Length not known yet (still airing)'}</span>
              {airs && (
                <span class={styles.airs}>
                  <Icon name="bell" size={14} />
                  {airs.at * 1000 > Date.now() ? <span>Episode {airs.episode} airs {airsOn(airs.at)} · {airsIn(airs.at)}</span> : <span>Episode {airs.episode} is out</span>}
                </span>
              )}
              {playing && <Badge tone="accent" icon="play">Watching now</Badge>}
            </span>
            {latest && (
              <span class={styles.latest}>
                {onPlay
                  ? <Button size="sm" icon="play" title={`Open episode ${latest.episode} in the room’s Firefox, for everyone here`} onClick={() => onPlay(latest.episode)}>Open ep {latest.episode}</Button>
                  : <ButtonLink size="sm" icon="play" title={latest.address} href={latest.address} target="_blank" rel="noreferrer noopener">Open ep {latest.episode}</ButtonLink>}
                <span class={styles.site} title={latest.address}>on {site}</span>
              </span>
            )}
          </div>
          <div class={styles.watchers}>
            <h3 class={styles.label}>Who has watched what</h3>
            <ul class={styles.people}>
              {people.map((p) => {
                const watched = watchedOf(p.username), count = countEpisodes(watched), next = nextEpisode(watched)
                const done = finished(watched, anime.episodes), mode = modeOf(p.username), dropped = mode === 'dropped', editable = mayChange(p.username)
                const me = p.username === self
                return (
                  <li key={p.username} class={`${styles.person} ${dropped && !done ? styles.dropped : ''}`}>
                    <Avatar src={p.avatarUrl} size={32} />
                    <div class={styles.who}>
                      <span class={styles.name}>
                        <span style={{ color: p.nameColor }}>{me ? 'You' : p.nickname}</span>
                        {done ? <Badge tone="success" icon="check">Finished</Badge> : !editable && mode !== null && mode !== 'following' ? <Badge>{modeNames[mode]}</Badge> : null}
                        {editable && !done && <FollowSelect mode={mode} who={me ? 'you' : p.nickname} onChange={(m) => onFollow(p.username, m)} />}
                      </span>
                      <span class={styles.count}>{standing(anime, watched)}{count > 0 && ` · ${count}${anime.episodes !== null ? ` / ${anime.episodes}` : ''} watched`}</span>
                    </div>
                    <div class={styles.actions}>
                      {editable && !done && aired(anime, next) && <Button size="sm" icon="check" class={styles.watched} title={`Mark episode ${next} as watched for ${me ? 'you' : p.nickname}`} aria-label={`Mark ep ${next}: as watched for ${me ? 'you' : p.nickname}`} onClick={() => tick(p.username, next)}>Mark ep {next}</Button>}
                      <Button size="sm" variant="ghost" title={editable ? 'Tick and untick single episodes' : 'See which episodes'} onClick={() => onEpisodes(p)}>Episodes</Button>
                    </div>
                    <EpisodeBar watched={watched} episodes={anime.episodes} class={styles.bar} />
                  </li>
                )
              })}
            </ul>
          </div>
        </div>
        <div class={styles.where}>
          <h3 class={styles.label}>Where to watch</h3>
          <form class={styles.address} onSubmit={(e) => { void saveAddress(e) }}>
            <Input type="url" value={address} placeholder="https://…/show-episode-{ep}" aria-label="Address of an episode’s page" readOnly={saving}
              onInput={(e) => { setAddress(e.currentTarget.value); setSaved(false) }} />
            <Button type="submit" disabled={saving || address.trim() === known}>{saving ? 'Saving…' : 'Save'}</Button>
          </form>
          {addressError && <Notice tone="error" compact class={styles.addressNotice}>{addressError}</Notice>}
          {saved && <Notice tone="success" compact class={styles.addressNotice}>Saved.</Notice>}
          <p class={styles.note}>
            {!anime.watchUrl && anime.pageUrl
              ? 'This site’s addresses don’t say the episode, so only the page of the latest one played is known.'
              : <>The page of any episode, or one with <code>{'{ep}'}</code> for the number. Playing one in a room’s Firefox fills it in.</>}
          </p>
          {names.length > 0 && <div class={styles.recognised}>
            <h4 class={styles.subLabel} title="A file or page that plays under one of these names counts as this show.">Recognised as</h4>
            <ul class={styles.names}>
              {names.map((name) => (
                <li key={name} class={styles.linked}>
                  <span class={styles.linkedName}>{name}</span>
                  {onUnlink && <button type="button" class={styles.unlink} title="Unlink: forget this name, what plays under it is matched anew" aria-label={`Unlink ${name}`} onClick={() => onUnlink(name)}><Icon name="x" size={14} /></button>}
                </li>
              ))}
            </ul>
          </div>}
        </div>
      </div>
      <WindowError error={error} />
      {enlarged && <CoverModal anime={anime} onClose={() => setEnlarged(false)} />}
    </Modal>
  )
}

// The site of an address: "site.example".
function hostOf(address: string) {
  try {
    return new URL(address).host
  } catch {
    return address
  }
}
