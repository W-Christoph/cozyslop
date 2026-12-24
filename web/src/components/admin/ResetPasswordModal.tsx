import { useId, useState } from 'preact/hooks'
import { api, errorText } from '../../api'
import { Modal } from '../Modal'
import { Button } from '../Button'
import { NewPasswordFields, useNewPassword } from '../ui/NewPasswordFields'
import { Notice } from '../ui/Notice'
import formStyles from '../ui/Form.module.css'

export function ResetPasswordModal({
  username,
  onClose,
  onSaved,
}: {
  username: string
  onClose: () => void
  onSaved: () => void
}) {
  const fresh = useNewPassword()
  const [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const form = useId()
  async function save() {
    setError(fresh.error)
    if (fresh.error) return
    setBusy(true)
    try {
      await api.post(
        `/api/admin/users/${encodeURIComponent(username)}/password`,
        { password: fresh.password },
      )
      onSaved()
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal size="sm" title={`Reset password: ${username}`} onClose={onClose} footer={<>
      <Button onClick={onClose}>Cancel</Button>
      <Button variant="primary" type="submit" form={form} disabled={busy}>
        Reset password
      </Button>
    </>}>
      <form
        id={form}
        class={formStyles.form}
        onSubmit={(e) => {
          e.preventDefault()
          void save()
        }}
      >
        <Notice>{username} is logged out everywhere and removed from rooms.</Notice>
        <NewPasswordFields value={fresh} />
        {error && <Notice tone="error">{error}</Notice>}
      </form>
    </Modal>
  )
}
