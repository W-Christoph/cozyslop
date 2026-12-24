import { useEffect, useState } from 'preact/hooks'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { Notice } from '../ui/Notice'
import { useRoomStore } from './RoomContext'

export function RestartButton() {
  const store = useRoomStore()
  const [confirm, setConfirm] = useState(false)
  useEffect(() => () => { store.restartError.value = '' }, [store])
  const { admin, trusted } = store.rights.value
  if (!store.restartAvailable.value || (!admin && !trusted)) return null
  const close = () => setConfirm(false)
  const restart = () => {
    store.restart()
    close()
  }
  return <>
    <Button variant="danger-outline" icon="power" onClick={() => setConfirm(true)}>Restart</Button>
    {store.restartError.value && <Notice tone="error">{store.restartError.value}</Notice>}
    {confirm && <Modal size="sm" title="Restart room?" onClose={close} footer={<>
      <Button onClick={close}>Cancel</Button>
      <Button variant="danger" onClick={restart}>Restart</Button>
    </>}>
      <p>The desktop restarts for everyone. The browser reopens its tabs afterwards, but whatever is playing stops and unsaved input in pages is lost.</p>
      <p>Trusted users can restart once per hour per room. Admins can restart at any time.</p>
    </Modal>}
  </>
}
