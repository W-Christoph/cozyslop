import { useState } from 'preact/hooks'
import { api, errorText } from '../../api'
import { Button } from '../Button'
import { Field, Input } from '../ui/Field'
import { NewPasswordFields, useNewPassword } from '../ui/NewPasswordFields'
import { Notice } from '../ui/Notice'
import formStyles from '../ui/Form.module.css'
import styles from './ChangePassword.module.css'

export function ChangePassword() {
  const [current, setCurrent] = useState('')
  const fresh = useNewPassword()
  const [error, setError] = useState(''),
    [message, setMessage] = useState(''),
    [busy, setBusy] = useState(false)
  async function save() {
    setError(fresh.error)
    setMessage('')
    if (fresh.error) return
    setBusy(true)
    try {
      await api.post('/api/me/password', { current, new: fresh.password })
      setCurrent('')
      fresh.clear()
      setMessage('Password changed. Other devices have been logged out.')
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <form
      class={formStyles.form}
      onSubmit={(e) => {
        e.preventDefault()
        void save()
      }}
    >
      <Field label="Current password">
        <Input
          required
          type="password"
          autoComplete="current-password"
          maxLength={72}
          value={current}
          onInput={(e) => setCurrent(e.currentTarget.value)}
        />
      </Field>
      <div class={styles.pair}>
        <NewPasswordFields value={fresh} />
      </div>
      {error && <Notice tone="error">{error}</Notice>}
      {message && <Notice tone="success">{message}</Notice>}
      <div class={styles.actions}>
        <Button disabled={busy} type="submit">
          Change password
        </Button>
      </div>
    </form>
  )
}
