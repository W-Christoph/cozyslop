import { useEffect, useRef, useState } from 'preact/hooks'
import { api, errorText, type ServerSettings } from '../../api'
import { refreshServerSettings, serverSettings } from '../../app/state'
import { AnimeSites } from '../../components/admin/AnimeSites'
import { Button } from '../../components/Button'
import { Field, Textarea } from '../../components/ui/Field'
import { FormActions } from '../../components/ui/FormActions'
import { Section, ToggleRow } from '../../components/ui/Section'
import { Spinner } from '../../components/ui/Spinner'

type Draft = Pick<ServerSettings, 'message' | 'registration' | 'watchlog'>

export function ServerSettingsTab() {
  // Saving replaces all of them, so there is no form until they have loaded:
  // asked for here, as those from the start of the page may be old, or missing.
  const [draft, setDraft] = useState<Draft | null>(null),
    [loadError, setLoadError] = useState('')
  const [error, setError] = useState(''),
    [status, setStatus] = useState(''),
    [busy, setBusy] = useState(false)
  const alive = useRef(true)
  async function load() {
    setLoadError('')
    try {
      await refreshServerSettings()
      const { message, registration, watchlog } = serverSettings.value
      if (alive.current) setDraft({ message, registration, watchlog })
    } catch (e) {
      if (alive.current) setLoadError(errorText(e))
    }
  }
  useEffect(() => {
    void load()
    return () => { alive.current = false }
  }, [])
  function change(update: Partial<Draft>) {
    setDraft((value) => value && { ...value, ...update })
    setStatus('')
  }
  async function save() {
    setBusy(true)
    setError('')
    setStatus('')
    try {
      const saved = await api.put<Draft>('/api/admin/settings', draft)
      serverSettings.value = { ...serverSettings.value, ...saved }
      setStatus('Settings saved.')
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  if (!draft)
    return (
      <Section title="Server settings">
        {loadError ? <FormActions error={loadError}>
          <Button icon="refresh" onClick={load}>Try again</Button>
        </FormActions> : <Spinner label="Loading settings…" />}
      </Section>
    )
  return (
    <Section title="Server settings">
      <form
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <Section title="Announcement" description="Shown to everyone above the list of rooms.">
          <Field label="Message" hint="Leave empty to show nothing.">
            <Textarea
              rows={4}
              maxLength={4096}
              value={draft.message}
              onInput={(e) => change({ message: e.currentTarget.value })}
            />
          </Field>
        </Section>
        <Section title="Registration">
          <ToggleRow title="Invite required to register" description="Only people with an invite link can create an account."
            checked={draft.registration === 'invite'} onChange={(on) => change({ registration: on ? 'invite' : 'open' })} />
        </Section>
        <Section title="Watchlog">
          <ToggleRow title="Track anime" description="Keeps track of which episodes people have watched. Episodes played in VLC or Firefox in a room are noticed and suggested."
            checked={draft.watchlog} onChange={(watchlog) => change({ watchlog })} />
        </Section>
        <FormActions error={error} message={status}>
          <Button variant="primary" type="submit" disabled={busy}>
            {busy ? 'Saving…' : 'Save changes'}
          </Button>
        </FormActions>
      </form>
      {serverSettings.value.watchlog && <AnimeSites />}
    </Section>
  )
}
