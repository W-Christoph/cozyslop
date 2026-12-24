import { useState } from 'preact/hooks'
import { api, errorText, type PasswordResetLink } from '../../api'
import { Modal } from '../Modal'
import { Button } from '../Button'
import { CopyField } from '../ui/CopyField'
import { Notice } from '../ui/Notice'
import formStyles from '../ui/Form.module.css'

export function ResetLinkModal({ username, onClose }: {
  username: string
  onClose: () => void
}) {
  const [link, setLink] = useState(''),
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  async function generate() {
    setBusy(true)
    setError('')
    try {
      const reset = await api.post<PasswordResetLink>(
        `/api/admin/users/${encodeURIComponent(username)}/password-reset`,
      )
      setLink(location.origin + reset.path)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Modal title={`Reset link: ${username}`} onClose={onClose} footer={<>
      <Button onClick={onClose}>{link ? 'Done' : 'Cancel'}</Button>
      <Button variant="primary" disabled={busy} onClick={generate}>
        {link ? 'Generate another' : 'Generate link'}
      </Button>
    </>}>
      <div class={formStyles.form}>
        <Notice>The link is valid for 24 hours, works once, and replaces earlier links. Send it privately to {username}. Using it logs them out everywhere.</Notice>
        {link && <CopyField key={link} label="Link" value={link} />}
        {error && <Notice tone="error">{error}</Notice>}
      </div>
    </Modal>
  )
}
