import { useEffect, useRef, useState } from 'preact/hooks'
import { adminDiagnostics, DIAG_GROUPS, DIAG_PAGE, errorText, type DiagEntry, type DiagFilter, type DiagnosticsSource, type DiagSummary } from '../../api'
import { Button } from '../../components/Button'
import { Modal } from '../../components/Modal'
import { DiagEntryList } from '../../components/admin/DiagEntryList'
import { DiagnosticsCharts } from '../../components/admin/DiagnosticsCharts'
import { DiagnosticsOverview, type Tile } from '../../components/admin/DiagnosticsOverview'
import { Incidents } from '../../components/admin/Incidents'
import { SnapshotModal } from '../../components/admin/SnapshotModal'
import { diagnosticsText } from '../../components/admin/diagExport'
import { fileTime, saveText } from '../../components/admin/diagFormat'
import { EmptyState } from '../../components/ui/EmptyState'
import { Select } from '../../components/ui/Field'
import { Notice } from '../../components/ui/Notice'
import { Section, SectionLabel } from '../../components/ui/Section'
import { Spinner } from '../../components/ui/Spinner'
import styles from './DiagnosticsTab.module.css'

const RANGES = [[6, 'Last 6 hours'], [24, 'Last 24 hours'], [72, 'Last 3 days'], [168, 'Last 7 days']] as const
// Room helpers poll every few seconds: shown when asked for.
const USUAL = DIAG_GROUPS.map((g) => g.id).filter((id) => id !== 'helpers')
const AROUND = 10 * 60_000
const EXPORT_PAGE = 1000, EXPORT_MAX = 10_000 // log entries in an export

type Shown = Omit<DiagFilter, 'since' | 'until'>

// Admin > Diagnostics. source is where the data comes from (made up in
// the snapshots).
export function DiagnosticsTab({ source = adminDiagnostics }: { source?: DiagnosticsSource }) {
  const [hours, setHours] = useState(24),
    [refresh, setRefresh] = useState(0),
    [summary, setSummary] = useState<DiagSummary | null>(null),
    [stalls, setStalls] = useState<DiagEntry[]>([]),
    [rooms, setRooms] = useState<string[]>([]),
    [error, setError] = useState(''),
    [loading, setLoading] = useState(true)
  const [shown, setShown] = useState<Shown>({ groups: USUAL, level: '', text: '', room: '' }),
    [around, setAround] = useState<{ from: number; to: number } | null>(null),
    [text, setText] = useState(''), // the search, once typing paused
    [entries, setEntries] = useState<DiagEntry[]>([]),
    [entriesLoading, setEntriesLoading] = useState(true),
    [entriesError, setEntriesError] = useState(''),
    [more, setMore] = useState(false)
  const [snapshot, setSnapshot] = useState(false),
    [exporting, setExporting] = useState(false),
    [clearing, setClearing] = useState(false),
    [busy, setBusy] = useState(false),
    [status, setStatus] = useState('')
  const query = useRef(0) // counts what the list was asked for: an answer to an earlier question is dropped
  const incidentsRef = useRef<HTMLDivElement>(null), logRef = useRef<HTMLDivElement>(null)
  const range = (): Pick<DiagFilter, 'since' | 'until'> =>
    around ? { since: around.from, until: around.to } : { since: Date.now() - hours * 3_600_000 }

  useEffect(() => {
    let active = true
    setLoading(true)
    setError('')
    void Promise.all([source.summary(hours), source.stalls(Date.now() - hours * 3_600_000)]).then(([s, st]) => {
      if (active) { setSummary(s); setStalls(st) }
    }).catch((e) => {
      if (active) setError(errorText(e))
    }).finally(() => {
      if (active) setLoading(false)
    })
    return () => { active = false }
  }, [hours, refresh])

  useEffect(() => { void source.rooms().then(setRooms).catch(() => {}) }, [])

  useEffect(() => {
    const timer = window.setTimeout(() => setText(shown.text), 300)
    return () => window.clearTimeout(timer)
  }, [shown.text])

  useEffect(() => {
    const at = ++query.current
    setEntriesLoading(true)
    setEntriesError('')
    void source.entries({ ...shown, text, ...range() }).then((list) => {
      if (at === query.current) { setEntries(list); setMore(list.length === DIAG_PAGE) }
    }).catch((e) => {
      if (at === query.current) setEntriesError(errorText(e))
    }).finally(() => {
      if (at === query.current) setEntriesLoading(false)
    })
    return () => { query.current++ }
  }, [hours, refresh, shown.groups, shown.level, shown.room, text, around])

  async function older() {
    const at = query.current
    setEntriesLoading(true)
    setEntriesError('')
    try {
      const list = await source.entries({ ...shown, text, ...range() }, entries.at(-1)?.id)
      if (at !== query.current) return
      setEntries((e) => [...e, ...list])
      setMore(list.length === DIAG_PAGE)
    } catch (e) {
      if (at === query.current) setEntriesError(errorText(e))
    } finally {
      if (at === query.current) setEntriesLoading(false)
    }
  }

  // The page as text: the counts, what went wrong, every chart's values,
  // and every log entry the filters select (not only those loaded).
  async function exportPage() {
    if (!summary) return
    setExporting(true)
    setError('')
    try {
      const filter = { ...shown, text, ...range() }
      const log: DiagEntry[] = []
      for (let page: DiagEntry[] = []; log.length < EXPORT_MAX; log.push(...page)) {
        page = await source.entries(filter, log.at(-1)?.id, EXPORT_PAGE)
        if (page.length < EXPORT_PAGE) { log.push(...page); break }
      }
      const more = log.length >= EXPORT_MAX
      saveText(diagnosticsText({ summary, stalls, log: log.slice(0, EXPORT_MAX), filter, more }), `cozycast-diagnostics-${fileTime()}.txt`)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setExporting(false)
    }
  }

  const toLog = () => requestAnimationFrame(() => logRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' }))
  // What a number counted, or a time: whatever was searched for before would
  // hide some of it.
  function show(groups: string[], level: Shown['level'] = '') {
    setText('')
    setShown({ groups, level, text: '', room: '' })
    toLog()
  }
  function pick(tile: Tile) {
    if (tile === 'stalls') {
      incidentsRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' })
      return
    }
    setAround(null)
    if (tile === 'errors') show(['log'], 'error')
    else show([tile])
  }
  function showAround(time: number) {
    setAround({ from: time - AROUND, to: time + AROUND })
    show(DIAG_GROUPS.map((g) => g.id))
  }

  async function clear() {
    setBusy(true)
    try {
      await source.clear()
      setClearing(false)
      setStatus('Everything was deleted. The server keeps recording from now on.')
      setRefresh((r) => r + 1)
    } catch (e) {
      setError(errorText(e))
      setClearing(false)
    } finally {
      setBusy(false)
    }
  }

  const off = summary && !summary.enabled
  return (
    <Section title="Diagnostics"
      description="What the server kept to find out why it went down, got stuck or was slow. It names no one: no accounts, addresses, pages or shows."
      actions={<>
        {!off && <>
          <Select compact aria-label="Time" value={String(hours)} onChange={(e) => { setAround(null); setHours(Number(e.currentTarget.value)) }}>
            {RANGES.map(([h, label]) => <option key={h} value={h}>{label}</option>)}
          </Select>
          <Button icon="refresh" disabled={loading} onClick={() => { setStatus(''); setRefresh((r) => r + 1) }}>Refresh</Button>
          <Button icon="download" disabled={!summary || loading || exporting} onClick={exportPage}
            title="Save what this page shows, as numbers, and the log as filtered, as a text file">{exporting ? 'Exporting…' : 'Export'}</Button>
        </>}
        <Button icon="copy" onClick={() => setSnapshot(true)}>Snapshot</Button>
      </>}>
      {error && <Notice tone="error">{error}</Notice>}
      {status && <Notice tone="success">{status}</Notice>}
      {off ? <EmptyState icon="activity" title="Diagnostics are off">
        Set <code>DIAGNOSTICS=true</code> in <code>.env</code> and restart the server to keep them.
      </EmptyState> : <div class={styles.blocks}>
        {!summary && loading && <Spinner label="Loading diagnostics…" />}
        {summary && <div class={`${styles.blocks} ${loading ? styles.stale : ''}`}>
          <DiagnosticsOverview summary={summary} onPick={pick}
            actions={<Button size="sm" variant="danger-ghost" icon="trash" disabled={loading} onClick={() => setClearing(true)}>Delete all</Button>} />
          <div ref={incidentsRef} class={styles.anchor}>
            <SectionLabel>What went wrong</SectionLabel>
            <div class={styles.below}>
              <Incidents stalls={stalls} boots={summary.boots} loadDump={source.dump} onAround={showAround} />
            </div>
          </div>
          <DiagnosticsCharts summary={summary} />
        </div>}
        <div ref={logRef} class={styles.anchor}>
          <SectionLabel>Everything kept</SectionLabel>
          <div class={styles.below}>
            {entriesError && <Notice tone="error">{entriesError}</Notice>}
            <DiagEntryList entries={entries} rooms={rooms} loading={entriesLoading} more={more} onMore={older}
              filter={{ ...shown, ...range(), ...(around ? {} : { until: undefined }) }}
              onFilter={(change) => {
                if ('until' in change && change.until === undefined) setAround(null)
                const { since: _s, until: _u, ...rest } = change
                if (Object.keys(rest).length) setShown((s) => ({ ...s, ...rest }))
              }} />
          </div>
        </div>
      </div>}
      {snapshot && <SnapshotModal load={source.snapshot} onClose={() => setSnapshot(false)} />}
      {clearing && <Modal title="Delete all diagnostics?" size="sm" onClose={() => { if (!busy) setClearing(false) }} footer={<>
        <Button disabled={busy} onClick={() => setClearing(false)}>Cancel</Button>
        <Button variant="danger" disabled={busy} onClick={clear}>{busy ? 'Deleting…' : 'Delete all'}</Button>
      </>}>
        <p class={styles.confirm}>Every entry and dump is deleted for good. The server keeps recording from now on.</p>
      </Modal>}
    </Section>
  )
}
