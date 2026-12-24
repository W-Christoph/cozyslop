import { useEffect, useState } from 'preact/hooks'
import { useLocation, useRoute } from 'preact-iso'
import { api, errorText } from '../api'
import { InfoScreen } from '../components/InfoScreen'
import { Button } from '../components/Button'

export function AccessPage() {
  const {
    params: { code },
  } = useRoute()
  const { route } = useLocation()
  const [error, setError] = useState('')
  useEffect(() => {
    let active = true
    setError('')
    void api
      .get<{ room: string; temporary: boolean }>(
        `/api/invites/${encodeURIComponent(code)}`,
      )
      .then((invite) => {
        if (!active) return
        if (!invite.temporary) {
          setError('Invalid access link')
          return
        }
        route(
          `/room/${encodeURIComponent(invite.room)}?access=${encodeURIComponent(code)}`,
          true, // Back must not come here, only to be sent on again
        )
      })
      .catch((e) => {
        if (active)
          setError(errorText(e))
      })
    return () => {
      active = false
    }
  }, [code])
  return (
    <InfoScreen
      message={error ? 'Access link not usable' : 'Checking access'}
      submessage={error || 'Please wait'}
      busy={!error}
      icon="alert"
    >
      {error && (
        <Button size="lg" onClick={() => route('/')}>
          All rooms
        </Button>
      )}
    </InfoScreen>
  )
}
