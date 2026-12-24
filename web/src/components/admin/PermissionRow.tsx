import { useEffect, useState } from 'preact/hooks'
import { api, errorText, type Permission, type RoomInfo } from '../../api'
import { Button } from '../Button'
import { PermissionFields } from './PermissionFields'
import { Notice } from '../ui/Notice'
import styles from './PermissionRow.module.css'

export function blankPermission(room = ''): Permission {
  return {
    room,
    username: '',
    remote: false,
    image: false,
    upload: false,
    trusted: false,
    invited: false,
    banned: false,
    inviteName: '',
    bannedUntil: null,
  }
}
function datetime(timestamp: number | null) {
  if (timestamp === null) return ''
  const date = new Date(timestamp * 1000)
  return new Date(date.getTime() - date.getTimezoneOffset() * 60000)
    .toISOString()
    .slice(0, 16)
}

export function PermissionRow({
  permission,
  room,
  rooms,
  creating = false,
  isTaken,
  onSaved,
  onDeleted,
}: {
  permission: Permission
  room?: string
  rooms: RoomInfo[]
  creating?: boolean
  isTaken?: (room: string, username: string) => Promise<boolean> // creating: whether there is one already
  onSaved: (permission: Permission) => void
  onDeleted: () => void
}) {
  const [draft, setDraft] = useState(permission),
    [until, setUntil] = useState(datetime(permission.bannedUntil)),
    [incomplete, setIncomplete] = useState(false) // the ban date is half typed
  const [error, setError] = useState(''),
    [status, setStatus] = useState(''),
    [busy, setBusy] = useState(false)
  useEffect(() => {
    setDraft(permission)
    setUntil(datetime(permission.bannedUntil))
    setIncomplete(false)
  }, [permission])
  function change(update: Partial<Permission>) {
    setDraft((value) => ({ ...value, ...update }))
    setStatus('')
  }
  async function save() {
    setError('')
    setStatus('')
    if (!draft.room || !draft.username.trim()) {
      setError('Please choose a room and enter a username.')
      return
    }
    if (incomplete) {
      setError('The ban date is incomplete.')
      return
    }
    const bannedUntil =
      draft.banned && until
        ? Math.floor(new Date(until).getTime() / 1000)
        : null
    if (bannedUntil !== null && !Number.isFinite(bannedUntil)) {
      setError('Please enter a valid ban date and time.')
      return
    }
    const { remote, image, upload, trusted, invited, banned, inviteName } =
      draft
    setBusy(true)
    try {
      // Saving replaces the whole permission, a ban included.
      if (creating && await isTaken?.(draft.room, draft.username.trim())) {
        setError(`${draft.username.trim()} already has a permission in ${draft.room}. Change it in the table below.`)
        return
      }
      const result = await api.put<Permission>(
        `/api/admin/permissions/${encodeURIComponent(draft.room)}/${encodeURIComponent(draft.username.trim())}`,
        {
          remote,
          image,
          upload,
          trusted,
          invited,
          banned,
          inviteName,
          bannedUntil,
        },
      )
      onSaved(result)
      setDraft(creating ? blankPermission(room ?? rooms[0]?.name) : result)
      setUntil(creating ? '' : datetime(result.bannedUntil))
      setStatus(creating ? 'Permission added.' : 'Saved.')
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const dirty = (creating && !!draft.username.trim()) || incomplete || until !== datetime(permission.bannedUntil) ||
    (Object.keys(draft) as (keyof Permission)[]).some((key) => key !== 'bannedUntil' && draft[key] !== permission[key])
  async function remove() {
    setBusy(true)
    setError('')
    setStatus('')
    try {
      await api.del(
        `/api/admin/permissions/${encodeURIComponent(draft.room)}/${encodeURIComponent(draft.username)}`,
      )
      onDeleted()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const Container = creating ? 'form' : 'tr'
  const Actions = creating ? 'div' : 'td'
  return (
    <Container class={creating ? styles.creating : undefined} aria-label={creating ? 'Add permission' : undefined}
      onSubmit={creating ? (e) => { e.preventDefault(); void save() } : undefined}>
      <PermissionFields
        draft={draft}
        room={room}
        rooms={rooms}
        creating={creating}
        busy={busy}
        until={until}
        incomplete={incomplete}
        onChange={change}
        onUntil={(value, incomplete) => {
          setUntil(value)
          setIncomplete(incomplete)
          setStatus('')
        }}
      />
      <Actions>
        <div class={styles.actions}>
          <Button size="sm" variant={dirty ? 'primary' : 'ghost'} disabled={busy || !dirty} type={creating ? 'submit' : 'button'} onClick={creating ? undefined : save}>
            {creating ? 'Add' : 'Save'}
          </Button>
          {creating ? (
            <Button
              size="sm"
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setDraft(blankPermission(room ?? rooms[0]?.name))
                setUntil('')
                setIncomplete(false)
                setError('')
                setStatus('')
              }}
            >
              Clear
            </Button>
          ) : (
            <Button
              size="sm"
              variant="danger-ghost"
              icon="trash"

              aria-label={`Delete the permission of ${draft.username}`}
              title="Delete"
              disabled={busy}
              onClick={remove}
            />
          )}
        </div>
        {error && <Notice compact tone="error">{error}</Notice>}
        {status && <Notice compact tone="success">{status}</Notice>}
      </Actions>
    </Container>
  )
}
