import { useEffect, useState } from 'preact/hooks'
import { watchlog, type WatchSite } from '../../api'
import { Button } from '../Button'
import { Badge } from '../ui/Badge'
import { Input } from '../ui/Field'
import { Notice } from '../ui/Notice'
import { Section } from '../ui/Section'
import { Spinner } from '../ui/Spinner'
import styles from './AnimeSites.module.css'

// The sites said to be anime sites, or not. A page in a room's Firefox is
// taken for an episode only on an anime site, or a subdomain of one; on a
// site not listed, the room asks whether it is one, and the answer is added
// here. Setting a show's address adds its site too. Adding a site makes it
// an anime site; removing one has rooms ask again.
export function AnimeSites() {
  const [sites, setSites] = useState<WatchSite[] | null>(null)
  const [host, setHost] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const fail = (e: unknown) => setError(e instanceof Error ? e.message : 'Something went wrong.')
  useEffect(() => {
    let current = true
    watchlog.sites().then((s) => { if (current) setSites(s) }).catch((e) => { if (current) fail(e) })
    return () => { current = false }
  }, [])
  async function add() {
    setBusy(true)
    setError('')
    try {
      setSites(await watchlog.addSite(host.trim()))
      setHost('')
    } catch (e) {
      fail(e)
    } finally {
      setBusy(false)
    }
  }
  async function remove(site: string) {
    setBusy(true)
    setError('')
    try {
      await watchlog.removeSite(site)
      setSites((list) => list && list.filter((s) => s.host !== site))
    } catch (e) {
      fail(e)
    } finally {
      setBusy(false)
    }
  }
  return (
    <Section title="Anime sites" description="Videos in a room’s Firefox count as episodes only on anime sites and their subdomains, so a video elsewhere isn’t taken for an anime. On a site not listed here, the room asks whether it’s an anime site, and the answer is added. Setting a show’s address adds its site too. Remove a site to have rooms ask again.">
      <form class={styles.add} onSubmit={(e) => { e.preventDefault(); void add() }}>
        <Input class={styles.input} value={host} placeholder="site.example" aria-label="Site to add" onInput={(e) => setHost(e.currentTarget.value)} />
        <Button type="submit" icon="plus" disabled={busy || !host.trim()}>Add</Button>
      </form>
      {error && <Notice tone="error" compact>{error}</Notice>}
      {!sites && !error && <Spinner label="Loading the sites…" />}
      {sites && (sites.length > 0 ? (
        <ul class={styles.list}>
          {sites.map((s) => (
            <li key={s.host} class={styles.site}>
              <span class={styles.host}>{s.host}{!s.anime && <Badge>Not anime</Badge>}</span>
              <span class={styles.added}>Added {new Date(s.addedAt * 1000).toLocaleDateString()}</span>
              <Button size="sm" variant="danger-ghost" icon="trash" aria-label={`Remove ${s.host}`} title="Remove" disabled={busy} onClick={() => { void remove(s.host) }} />
            </li>
          ))}
        </ul>
      ) : <p class={styles.empty}>None yet: rooms ask about each site where a video with an episode number plays.</p>)}
    </Section>
  )
}
