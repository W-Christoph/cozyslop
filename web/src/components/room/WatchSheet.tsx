import { useEffect, useState } from 'preact/hooks'
import { watchlog, type WatchMode } from '../../api'
import { me } from '../../app/state'
import type { WatchMine, WatchPlaying } from '../../room/protocol'
import { AnimeSearch } from '../watchlog/AnimeSearch'
import { useRoomStore, watchlogWanted } from './RoomContext'
import styles from './WatchSheet.module.css'

export const percent = (share: number) => `${Math.round(share * 100)}%`
// Down, so that 70% is said only once it is reached.
export const seenPercent = (mine: WatchMine | null) => Math.floor((mine?.seen ?? 0) * 100 + 1e-6)
export const willMark = (mine: WatchMine) => mine.mark === 'yes' || (mine.mark === 'auto' && mine.seen >= mine.at)

// About the episode that plays, for me: how much of it I saw and whether it
// will be marked, to say so ahead; and the show on my list, which confirms
// AniList's guess. Who said so is not asked when it ends, and need not stay
// for it.
export function WatchSheet({ playing, mine }: { playing: WatchPlaying; mine: WatchMine | null }) {
  const store = useRoomStore()
  const known = playing.animeId !== 0
  const [linking, setLinking] = useState(!known)
  const seen = seenPercent(mine)
  const left = mine && mine.length > 0 ? Math.max(1, Math.ceil(((mine.at - mine.seen) * mine.length) / 60)) : 0
  return <>
    {mine && <>
      <div>
        <div class={styles.sheetLine}>
          <strong>You’ve seen {seen}%</strong>
          <span class={willMark(mine) ? styles.good : styles.muted}>
            {willMark(mine) ? 'Will be marked when it ends' : mine.mark === 'no' ? 'Won’t be marked or asked' : left ? `Marked after ${left} more min` : `Marked from ${percent(mine.at)} on`}
          </span>
        </div>
        <div class={styles.meter}>
          <span class={willMark(mine) ? styles.full : ''} style={{ width: `${seen}%` }} />
          <i style={{ left: percent(mine.at) }}><span>{percent(mine.at)}</span></i>
        </div>
      </div>
      <Segments label={`Mark episode ${playing.episode}?`} value={mine.mark} main onPick={(m) => store.markWatch(m)}
        options={[['auto', `At ${percent(mine.at)}`], ['yes', 'Yes'], ['no', 'No']]} />
    </>}
    {known && <SheetMode animeId={playing.animeId} onConfirm={playing.linked ? undefined : () => store.linkWatch(playing.animeId)} />}
    {linking && !playing.linked && <AnimeSearch placeholder="Which show is it? Search AniList…" onPick={(anime) => { store.linkWatch(anime.id); setLinking(false) }} />}
    {known && <div class={styles.sheetLine}>
      <button type="button" class={styles.link} title="Who has watched what, and where it’s watched"
        onClick={() => { watchlogWanted.value = { animeId: playing.animeId } }}>Open the show</button>
      {!playing.linked && (
        <button type="button" class={styles.link} aria-expanded={linking} title="The show is AniList’s guess. Pick the right one; its other episodes are then recognised."
          onClick={() => setLinking(!linking)}>Wrong show?</button>
      )}
    </div>}
  </>
}

// How the show that plays is on my list. Putting it there says AniList's
// guess is right (onConfirm): its address is saved, to open its episodes
// from the list later; dropping it does not.
function SheetMode({ animeId, onConfirm }: { animeId: number; onConfirm?: () => void }) {
  const user = me.value
  const [mode, setMode] = useState<WatchMode | null>(null)
  const [error, setError] = useState('')
  const [onServer, setOnServer] = useState<boolean | null>(null) // null: not known yet
  useEffect(() => {
    let current = true
    watchlog.get().then((d) => {
      if (!current) return
      setOnServer(d.anime.some((a) => a.id === animeId))
      setMode(d.follows.find((f) => f.animeId === animeId && f.username === user?.username)?.mode ?? null)
    }).catch((e) => { if (current) setError(e instanceof Error ? e.message : 'Something went wrong.') })
    return () => { current = false }
  }, [animeId, user?.username])
  if (!user) return null
  // A show nobody has watched yet is not on the server until it is saved.
  async function pick(next: WatchMode) {
    if (next !== 'dropped') onConfirm?.()
    const before = mode
    setMode(next)
    setError('')
    try {
      if (!onServer) {
        await watchlog.add(animeId)
        setOnServer(true)
      }
      await watchlog.setFollow(animeId, user!.username, next)
    } catch (e) {
      setMode(before)
      setError(e instanceof Error ? e.message : 'Something went wrong.')
    }
  }
  return <>
    <Segments label="This show" value={mode} disabled={onServer === null} onPick={(m) => { void pick(m) }}
      options={[['planned', 'Want to watch'], ['following', 'Watching'], ['casual', 'Casually'], ['dropped', 'Drop']]} />
    {onConfirm && <span class={styles.muted}>Putting it on your list confirms the show and saves where it’s watched.</span>}
    {error && <span class={styles.error} role="alert">{error}</span>}
  </>
}

function Segments<T extends string>({ label, value, options, main, disabled, onPick }: {
  label: string
  value: string | null
  options: [T, string][]
  main?: boolean
  disabled?: boolean
  onPick: (value: T) => void
}) {
  return (
    <div class={styles.group}>
      <span class={styles.groupLabel}>{label}</span>
      <div class={`${styles.segments} ${main ? styles.main : ''}`} role="group" aria-label={label}>
        {options.map(([id, text]) => <button key={id} type="button" aria-pressed={value === id} disabled={disabled} onClick={() => onPick(id)}>{text}</button>)}
      </div>
    </div>
  )
}
