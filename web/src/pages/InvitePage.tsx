import { useEffect, useState } from 'preact/hooks'
import { useLocation, useRoute } from 'preact-iso'
import { api, ApiError, errorText } from '../api'
import { me, pendingInvite } from '../app/state'
import { InfoScreen } from '../components/InfoScreen'
import { Button } from '../components/Button'

interface Invite {
  room: string
  temporary: boolean
  used: boolean // by this account, which can still enter
}

// Opening the link uses nothing: joining does.
export function InvitePage() {
  const {
    params: { code },
  } = useRoute()
  const { route } = useLocation()
  const user = me.value
  const [invite, setInvite] = useState<Invite | null>(null),
    [unusable, setUnusable] = useState(''), // why
    [error, setError] = useState(''),
    [busy, setBusy] = useState(false)
  const url = `/api/invites/${encodeURIComponent(code)}`
  useEffect(() => {
    let active = true
    setInvite(null)
    setUnusable('')
    setError('')
    const forget = () => { if (pendingInvite.get() === code) pendingInvite.clear() }
    void api.get<Invite>(url).then((res) => {
      if (!active) return
      if (res.temporary) setUnusable('Invalid invite. This is a temporary access link.')
      else setInvite(res)
      // For the way back here from logging in or signing up.
      if (!res.temporary && !user) pendingInvite.set(code)
      else forget()
    }).catch((e) => {
      if (!active) return
      setUnusable(errorText(e))
      // Refused, not merely unanswered: later logins need not come here.
      if (e instanceof ApiError && (e.status === 404 || e.status === 403)) forget()
    })
    return () => {
      active = false
    }
  }, [code, user?.username])
  async function join(room: string, used: boolean) {
    setBusy(true)
    setError('')
    try {
      // Admins may enter anyway: the invite is left for someone who needs it.
      if (!used && !user?.admin) await api.post(`${url}/redeem`)
      route(`/room/${encodeURIComponent(room)}`, true)
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  const allRooms = (
    <Button size="lg" onClick={() => route('/')}>
      All rooms
    </Button>
  )
  if (unusable) return <InfoScreen icon="alert" message="Invite not usable" submessage={unusable}>{allRooms}</InfoScreen>
  if (!invite) return <InfoScreen busy message="Checking invite" submessage="Please wait" />
  if (!user)
    return (
      <InfoScreen icon="ticket" message="Not logged in" submessage="Please log in to use an invite">
        <Button variant="primary" size="lg" onClick={() => route('/login')}>
          Log in
        </Button>
        <Button size="lg" onClick={() => route('/register')}>
          Sign up
        </Button>
      </InfoScreen>
    )
  return (
    <InfoScreen icon={invite.used ? 'check' : 'ticket'} message={invite.used ? 'You already used this invite' : "You're invited"}
      submessage={error || (invite.used ? `You have access to ${invite.room}.` : `Join to get access to ${invite.room}.`)}>
      <Button variant="primary" size="lg" disabled={busy} onClick={() => join(invite.room, invite.used)}>
        Join {invite.room}
      </Button>
      {allRooms}
    </InfoScreen>
  )
}
