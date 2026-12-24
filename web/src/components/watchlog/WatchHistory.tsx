import { useEffect, useRef, useState } from 'preact/hooks'
import { errorText, watchlog, type WatchAnime, type WatchEntry, type WatchPerson } from '../../api'
import { Button } from '../Button'
import { useRefresh } from '../useRefresh'
import { Notice } from '../ui/Notice'
import { Spinner } from '../ui/Spinner'
import { Cover } from './AnimeSearch'
import { rangeText } from './episodes'
import { LoadError } from './LoadError'
import { titleOf } from './titles'
import styles from './WatchHistory.module.css'

// "Today", "Yesterday", "Saturday" of the last week, or the date.
export function dayName(at: number, now = Date.now()) {
  const day = (t: number) => { const d = new Date(t); return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime() }
  const days = Math.round((day(now) - day(at * 1000)) / 86400000)
  const date = new Date(at * 1000)
  return days <= 0 ? 'Today' : days === 1 ? 'Yesterday' : days < 7 ? date.toLocaleDateString(undefined, { weekday: 'long' })
    : date.toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long', ...(date.getFullYear() !== new Date(now).getFullYear() && { year: 'numeric' }) })
}

export const entryText = (e: WatchEntry) => (e.count === e.to - e.from + 1 ? `Ep ${rangeText([e.from, e.to])}` : `${e.count} episodes`)

// What I watched, latest first, by day; each can be taken back.
export function WatchHistory({ anime, people, version, heading, onShow, onUndo }: {
  anime: WatchAnime[]
  people: WatchPerson[]
  version?: unknown // asks again when it changes
  heading?: 'h2' | 'h3'
  onShow: (anime: WatchAnime) => void
  onUndo: (entry: WatchEntry) => Promise<boolean>
}) {
  const [entries, setEntries] = useState<WatchEntry[] | null>(null)
  const [more, setMore] = useState(false)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false) // older ones are being asked for
  const shown = useRef(entries)
  shown.current = entries
  const asked = useRef(0) // the latest request for the first page; answers to others are dropped
  async function load() {
    const at = ++asked.current
    try {
      const h = await watchlog.history()
      if (at !== asked.current) return
      const kept = olderThan(shown.current, h)
      setEntries([...h.entries, ...kept])
      if (kept.length === 0) setMore(h.more)
      setError('')
    } catch (e) {
      // What is shown already stays.
      if (at === asked.current && !shown.current) setError(errorText(e))
    }
  }
  useEffect(() => {
    void load()
    return () => { asked.current++ }
  }, [version])
  useRefresh(() => { void load() })
  async function older() {
    const last = entries?.at(-1)
    if (!last || busy) return
    setBusy(true)
    setError('')
    try {
      const h = await watchlog.history(last.watchedAt)
      // Loaded anew or already added to meanwhile: these don't go on from it.
      const now = shown.current?.at(-1)
      if (!now || keyOf(now) !== keyOf(last)) return
      setEntries((all) => all && [...all, ...h.entries])
      setMore(h.more)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  if (!entries) return error ? <LoadError error={error} onRetry={() => { setError(''); void load() }} /> : <Spinner label="Loading what you watched…" />
  return <>
    <HistoryDays entries={entries} anime={anime} people={people} heading={heading} onShow={onShow} busy={busy}
      onUndo={async (e) => { if (await onUndo(e)) setEntries((all) => all && all.filter((x) => keyOf(x) !== keyOf(e))) }} onMore={more ? () => { void older() } : undefined} />
    {error && <Notice tone="error" class={styles.error}>{error}</Notice>}
  </>
}

const keyOf = (e: WatchEntry) => `${e.animeId} ${e.watchedAt} ${e.from} ${e.inRoom}`

// What "Show older" brought stays under a first page loaded anew, unless so
// much is new that something between the two would be missing.
function olderThan(entries: WatchEntry[] | null, first: { entries: WatchEntry[]; more: boolean }) {
  if (!entries || !first.more) return []
  const end = first.entries[first.entries.length - 1].watchedAt
  const older = entries.filter((e) => e.watchedAt < end)
  return older.length < entries.length ? older : []
}

export function HistoryDays({ entries, anime, people, heading: Heading = 'h2', busy, onShow, onUndo, onMore }: {
  entries: WatchEntry[]
  anime: WatchAnime[]
  people: WatchPerson[]
  heading?: 'h2' | 'h3'
  busy?: boolean // older ones are being asked for
  onShow: (anime: WatchAnime) => void
  onUndo: (entry: WatchEntry) => void
  onMore?: () => void
}) {
  const [sure, setSure] = useState('') // undoing many was clicked once: the entry's key
  const shows = new Map(anime.map((a) => [a.id, a]))
  const name = new Map(people.map((p) => [p.username, p.nickname]))
  const days: { name: string; entries: WatchEntry[] }[] = []
  for (const e of entries) {
    if (!shows.has(e.animeId)) continue
    const day = dayName(e.watchedAt)
    if (days[days.length - 1]?.name === day) days[days.length - 1].entries.push(e)
    else days.push({ name: day, entries: [e] })
  }
  if (days.length === 0) return <p class={styles.nothing}>Nothing yet. What you watch in a room shows up here.</p>
  return <>
    {days.map((d) => (
      <section key={d.name} class={styles.day} aria-label={d.name}>
        <Heading class={styles.heading}>{d.name}</Heading>
        <ul class={styles.list}>
          {d.entries.map((e) => {
            const a = shows.get(e.animeId)!
            const along = e.with.map((u) => name.get(u) ?? u).join(', ')
            return (
              <li key={keyOf(e)} class={styles.item}>
                <Cover anime={a} size={44} />
                <div class={styles.body}>
                  <button type="button" class={styles.title} title="Show details" onClick={() => onShow(a)}>{titleOf(a)}</button>
                  <span class={styles.meta}><b>{entryText(e)}</b>{along && <span>with {along}</span>}{!e.inRoom && <span>ticked by hand</span>}</span>
                </div>
                <span class={styles.time}>{new Date(e.watchedAt * 1000).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })}</span>
                {e.count === e.to - e.from + 1
                  ? <Button size="sm" variant={sure === keyOf(e) ? 'danger' : 'ghost'} title="Not watched after all" aria-label={`Undo ${entryText(e)} of ${titleOf(a)}${sure === keyOf(e) ? ', really' : ''}`}
                    onClick={() => (e.count > 3 && sure !== keyOf(e) ? setSure(keyOf(e)) : onUndo(e))}>{sure === keyOf(e) ? `Really undo ${e.count}?` : 'Undo'}</Button>
                  : <span />}
              </li>
            )
          })}
        </ul>
      </section>
    ))}
    {onMore && <Button size="sm" disabled={busy} onClick={onMore}>{busy ? 'Loading…' : 'Show older'}</Button>}
  </>
}
