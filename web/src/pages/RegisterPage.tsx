import { useState } from 'preact/hooks'
import { useLocation } from 'preact-iso'
import { api, ApiError, errorText } from '../api'
import { me, pendingInvite, register, serverSettings } from '../app/state'
import { AuthLayout } from '../components/PageLayout'
import { Button, ButtonLink } from '../components/Button'
import { Field, Input } from '../components/ui/Field'
import formStyles from '../components/ui/Form.module.css'
import { NewPasswordFields, useNewPassword } from '../components/ui/NewPasswordFields'
import { Notice } from '../components/ui/Notice'

async function inviteGone(code: string) {
  try {
    await api.get(`/api/invites/${encodeURIComponent(code)}`)
    return false
  } catch (e) {
    return e instanceof ApiError && e.status === 404
  }
}

export function RegisterPage() {
  const { route } = useLocation()
  const [invited] = useState(() => !!pendingInvite.get())
  const [inviteCode, setInviteCode] = useState(() => pendingInvite.get() ?? '')
  const [username, setUsername] = useState('')
  const fresh = useNewPassword()
  const [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const inviteOnly = serverSettings.value.registration === 'invite' && !invited
  async function submit() {
    setError(fresh.error)
    if (fresh.error) return
    setBusy(true)
    try {
      await register(username, fresh.password, inviteCode)
      pendingInvite.clear()
      route('/')
    } catch (e) {
      setError(errorText(e))
      // A code that has run out would stand in the way of every try from here.
      if (inviteCode && e instanceof ApiError && e.status === 400 && await inviteGone(inviteCode)) {
        if (pendingInvite.get() === inviteCode) pendingInvite.clear()
        if (serverSettings.value.registration === 'open') {
          setInviteCode('')
          setError(`${errorText(e)} You can sign up without one.`)
        }
      }
    } finally {
      setBusy(false)
    }
  }
  if (me.value)
    return (
      <AuthLayout title="You're logged in" subtitle={`Signed in as ${me.value.username}.`}>
        <ButtonLink variant="primary" size="lg" block href="/">
          Go to rooms
        </ButtonLink>
      </AuthLayout>
    )
  const footer = <>Already have an account? <a href="/login">Log in</a></>
  if (inviteOnly)
    return (
      <AuthLayout title="Invite required" subtitle="Registration requires an invite." footer={footer}>
        <Notice>Ask an admin of this server for an invite link, then open it to create your account.</Notice>
      </AuthLayout>
    )
  return (
    <AuthLayout title="Create an account" subtitle="Join movie night on CozyCast" footer={footer}>
      <form
        class={formStyles.form}
        onSubmit={(e) => {
          e.preventDefault()
          void submit()
        }}
      >
        <Field label="Username" hint="2 to 12 characters.">
          <Input
            autoComplete="username"
            autoFocus
            required
            minLength={2}
            maxLength={12}
            value={username}
            onInput={(e) => setUsername(e.currentTarget.value)}
          />
        </Field>
        <NewPasswordFields value={fresh} label="Password" />
        <Field label="Invite code" hint={inviteCode && inviteCode === pendingInvite.get() ? 'From your invite link.'
          : serverSettings.value.registration === 'open' ? 'Optional.' : undefined}>
          <Input
            value={inviteCode}
            onInput={(e) => setInviteCode(e.currentTarget.value)}
          />
        </Field>
        {error && <Notice tone="error">{error}</Notice>}
        <Button variant="primary" size="lg" block type="submit" disabled={busy}>
          {busy ? 'Creating account…' : 'Sign up'}
        </Button>
      </form>
    </AuthLayout>
  )
}
