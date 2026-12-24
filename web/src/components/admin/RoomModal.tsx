import { useId, useState } from 'preact/hooks'
import { adminRooms, errorText, type AdminRoom } from '../../api'
import { Modal } from '../Modal'
import { Button } from '../Button'
import { CopyField } from '../ui/CopyField'
import { Field, Input } from '../ui/Field'
import { Notice } from '../ui/Notice'
import { nekoUrlError, roomNameError } from './roomValidation'
import formStyles from '../ui/Form.module.css'

export type RoomAction = { mode: 'add' } | { mode: 'address' | 'token' | 'remove' | 'stop'; room: AdminRoom }

export function RoomModal({ action, onClose, onSaved, onRemoved }: {
  action: RoomAction
  onClose: () => void
  onSaved: (room: AdminRoom) => void
  onRemoved: (name: string) => void
}) {
  const { mode } = action
  const [name, setName] = useState(mode === 'add' ? '' : action.room.name),
    [nekoUrl, setNekoUrl] = useState('')
  const [token, setToken] = useState(''),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const form = useId()
  const editing = mode === 'add' || mode === 'address'
  const environment = `COZYCAST_ROOM=${name}\nCOZYCAST_NEKO_TOKEN=${token}`
  const close = () => { if (!busy) onClose() }
  async function save() {
    if (busy || token) return
    setError('')
    if (editing) {
      const invalid = (mode === 'add' ? roomNameError(name) : '') || nekoUrlError(nekoUrl)
      if (invalid) { setError(invalid); return }
    }
    setBusy(true)
    try {
      if (mode === 'remove') {
        await adminRooms.remove(name)
        onRemoved(name)
        onClose()
      } else {
        const room = mode === 'add' ? await adminRooms.create(name, nekoUrl)
          : mode === 'address' ? await adminRooms.changeAddress(name, nekoUrl)
          : mode === 'stop' ? await adminRooms.stop(name)
          : await adminRooms.newToken(name)
        // Do not pass the issuance response (and its token) into table state.
        onSaved({ name: room.name, source: room.source, connected: room.connected, userCount: room.userCount,
          ...(room.container ? { container: room.container } : {}),
          ...(room.offlineSince ? { offlineSince: room.offlineSince } : {}),
          ...(room.hibernating ? { hibernating: true } : {}) })
        if ('nekoToken' in room && typeof room.nekoToken === 'string') setToken(room.nekoToken)
        else onClose()
      }
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const title = token ? `Room token: ${name}` : mode === 'add' ? 'Add room'
    : mode === 'address' ? `Change address: ${name}` : mode === 'token' ? `New token: ${name}`
    : mode === 'stop' ? `Stop room: ${name}` : `Remove room: ${name}`
  const submit = mode === 'add' ? 'Add room' : mode === 'address' ? 'Save address' : mode === 'token' ? 'New token' : mode === 'stop' ? 'Stop' : 'Remove'
  return (
    <Modal title={title} onClose={close} footer={<>
      <Button disabled={busy} onClick={close}>{token ? 'Done' : 'Cancel'}</Button>
      {!token && <Button variant={mode === 'remove' || mode === 'stop' ? 'danger' : 'primary'} disabled={busy}
        type={editing ? 'submit' : 'button'} form={editing ? form : undefined}
        onClick={editing ? undefined : save}>{submit}</Button>}
    </>}>
      {token ? <div class={formStyles.form}>
        <Notice>The token will not be shown again; you can replace it with “New token”.</Notice>
        <p>{mode === 'token' ? 'Restart the room’s container with the new token and the environment below.'
          : 'Set the environment below on the room’s container, then start or restart it.'}</p>
        <CopyField label="Token" value={token} />
        <CopyField label="Container environment" what="Environment" rows={3} value={environment} />
      </div> : editing ? <form id={form} class={formStyles.form} noValidate onSubmit={(e) => { e.preventDefault(); void save() }}>
        {mode === 'add' && <Field label="Name" hint="Letters, digits, underscores or hyphens.">
          <Input required autoComplete="off" value={name} disabled={busy} onInput={(e) => setName(e.currentTarget.value)} />
        </Field>}
        <Field label="Neko URL" hint="Where the server reaches the room's neko (http or https, optionally with a path). Only the server uses it; it is not shown again.">
          <Input required type="url" placeholder="http://10.0.0.2:8080" value={nekoUrl} disabled={busy} onInput={(e) => setNekoUrl(e.currentTarget.value)} />
        </Field>
        {mode === 'address' && <Notice>Changing the address disconnects people in the room. They can reopen it to reconnect.</Notice>}
      </form> : mode === 'token' ? <>
        <p>Replace the token for {name}? The current token will stop working and people in the room are disconnected.</p>
        <p>The room’s container must be restarted with the new token.</p>
      </> : mode === 'stop' ? <p>Stop {name}? Its desktop shuts down: what is open in it is lost, and viewers see the room as offline until it is started again.</p> : <>
        <p>Remove {name}? People in the room are disconnected.{action.room.source === 'paired' && ' Its computer is cut off and has to pair again.'}</p>
        <p>Chat history, settings and permissions are kept and return if a room with this name is added again.</p>
      </>}
      {error && <Notice tone="error">{error}</Notice>}
    </Modal>
  )
}
