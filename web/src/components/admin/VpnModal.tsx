import { useId, useState } from 'preact/hooks'
import { adminVpns, errorText, type AdminVpn, type VpnFile } from '../../api'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { Checkbox, Field, Input, Textarea } from '../ui/Field'
import formStyles from '../ui/Form.module.css'
import { Notice } from '../ui/Notice'
import styles from './VpnModal.module.css'

export type VpnAction = { mode: 'paste' } | { mode: 'pick'; files: VpnFile[] } | { mode: 'rename' | 'remove'; vpn: AdminVpn }

export function VpnModal({ action, onClose, onAdd, onDone }: {
  action: VpnAction
  onClose: () => void
  onAdd: (files: VpnFile[]) => void
  onDone: (message: string) => void
}) {
  const { mode } = action
  const [name, setName] = useState(mode === 'rename' ? action.vpn.name : '')
  const [config, setConfig] = useState('')
  const [filter, setFilter] = useState('')
  const [picked, setPicked] = useState<ReadonlySet<string>>(new Set()) // names
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const form = useId()
  const close = () => { if (!busy) onClose() }
  const files = mode === 'pick' ? action.files : []
  const shown = files.filter((file) => file.name.toLowerCase().includes(filter.trim().toLowerCase()))
  const allShown = shown.length > 0 && shown.every((file) => picked.has(file.name))

  async function save() {
    if (mode === 'paste') return onAdd([{ name: name.trim(), config }])
    if (mode === 'pick') return onAdd(files.filter((file) => picked.has(file.name)))
    setBusy(true)
    setError('')
    try {
      if (mode === 'rename') onDone(`Renamed to ${(await adminVpns.rename(action.vpn.id, name)).name}.`)
      else {
        await adminVpns.remove(action.vpn.id)
        onDone(`${action.vpn.name} removed.`)
      }
    } catch (e) {
      setError(errorText(e))
      setBusy(false)
    }
  }
  function pick(names: string[], on: boolean) {
    const next = new Set(picked)
    for (const n of names) if (on) next.add(n); else next.delete(n)
    setPicked(next)
  }

  const ready = mode === 'paste' ? !!name.trim() && !!config.trim() : mode === 'pick' ? picked.size > 0 : mode === 'rename' ? !!name.trim() : true
  return (
    <Modal title={mode === 'paste' ? 'Paste a config' : mode === 'pick' ? 'Choose the VPNs to add' : `${mode === 'rename' ? 'Rename' : 'Remove'} ${action.vpn.name}`}
      onClose={close} footer={<>
        <Button disabled={busy} onClick={close}>Cancel</Button>
        <Button type="submit" form={form} variant={mode === 'remove' ? 'danger' : 'primary'} disabled={busy || !ready}>
          {mode === 'pick' ? `Add ${picked.size || ''}`.trim() : mode === 'paste' ? 'Add' : mode === 'rename' ? 'Rename' : 'Remove'}</Button>
      </>}>
      <form id={form} class={formStyles.form} noValidate onSubmit={(e) => { e.preventDefault(); if (ready && !busy) void save() }}>
        {error && <Notice tone="error">{error}</Notice>}
        {(mode === 'paste' || mode === 'rename') && <Field label="Name">
          <Input autoComplete="off" maxLength={64} placeholder="Sweden" value={name} disabled={busy} onInput={(e) => setName(e.currentTarget.value)} />
        </Field>}
        {mode === 'paste' && <Field label="WireGuard config">
          <Textarea class={styles.config} rows={10} spellcheck={false} autoComplete="off" placeholder={'[Interface]\nPrivateKey = …'} value={config} onInput={(e) => setConfig(e.currentTarget.value)} />
        </Field>}
        {mode === 'remove' && <p>Rooms can no longer be switched to it.</p>}
        {mode === 'pick' && <>
          <Input type="search" placeholder="Search, like “se-” for Sweden" aria-label="Search configs" value={filter} onInput={(e) => setFilter(e.currentTarget.value)} />
          <label class={styles.all}><Checkbox checked={allShown} disabled={shown.length === 0} onChange={(e) => pick(shown.map((f) => f.name), e.currentTarget.checked)} />
            All {shown.length} {filter.trim() ? 'found' : ''}</label>
          <div class={styles.list}>
            {shown.map((file) => <label key={file.name} class={styles.file}>
              <Checkbox checked={picked.has(file.name)} onChange={(e) => pick([file.name], e.currentTarget.checked)} />{file.name}</label>)}
          </div>
        </>}
      </form>
    </Modal>
  )
}
