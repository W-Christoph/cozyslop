import { useEffect, useState } from 'preact/hooks'
import { useRoute } from 'preact-iso'
import { api, ApiError, errorText, type PasswordResetCheck } from '../api'
import { AuthLayout } from '../components/PageLayout'
import { InfoScreen } from '../components/InfoScreen'
import { Button } from '../components/Button'
import { NewPasswordFields, useNewPassword } from '../components/ui/NewPasswordFields'
import { Notice } from '../components/ui/Notice'
import formStyles from '../components/ui/Form.module.css'

export function ResetPasswordPage() {
  const { params: { token } } = useRoute()
  const [username, setUsername] = useState(''),
    [checking, setChecking] = useState(true),
    [invalid, setInvalid] = useState(false)
  const fresh = useNewPassword()
  const [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  useEffect(() => {
    let active = true
    setChecking(true)
    setInvalid(false)
    setUsername('')
    fresh.clear()
    setError('')
    void api.post<PasswordResetCheck>('/api/auth/password-reset/check', { token })
      .then((result) => { if (active) setUsername(result.username) })
      .catch((e) => {
        if (!active) return
        if (e instanceof ApiError && e.status === 404) setInvalid(true)
        else setError(errorText(e))
      })
      .finally(() => { if (active) setChecking(false) })
    return () => { active = false }
  }, [token])
  async function save() {
    setError(fresh.error)
    if (fresh.error) return
    setBusy(true)
    try {
      await api.post('/api/auth/password-reset/redeem', { token, password: fresh.password })
      // Reload to clear any revoked session from the app's cached account.
      location.replace('/login?passwordReset=1')
    } catch (e) {
      if (e instanceof ApiError && e.status === 404) setInvalid(true)
      else setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  if (checking) return <InfoScreen busy message="Checking reset link" submessage="Please wait" />
  if (invalid) return <InfoScreen icon="alert" message="Reset link not usable"
    submessage="This link is invalid or has expired. Ask a moderator for a new reset link." />
  if (!username) return <InfoScreen icon="alert" message="Could not check reset link" submessage={error} />
  return (
    <AuthLayout title={`Set a new password for ${username}`}>
      <form class={formStyles.form} onSubmit={(e) => { e.preventDefault(); void save() }}>
        <NewPasswordFields value={fresh} />
        {error && <Notice tone="error">{error}</Notice>}
        <Button variant="primary" size="lg" block type="submit" disabled={busy}>
          {busy ? 'Saving…' : 'Set password'}
        </Button>
      </form>
    </AuthLayout>
  )
}
