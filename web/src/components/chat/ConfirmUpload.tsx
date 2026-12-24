import { useEffect, useRef, useState } from 'preact/hooks'
import { api, errorText } from '../../api'
import { Button } from '../Button'
import { Modal } from '../Modal'
import { fileSize } from '../room/fileSize'
import { Notice } from '../ui/Notice'
import { useRoomStore } from '../room/RoomContext'
import { useObjectUrl } from './useObjectUrl'
import styles from './ConfirmUpload.module.css'

// Closing it, in any way, also stops an upload on its way.
export function ConfirmUpload({ file, screenshot, onClose, onUploaded }: {
  file: File
  screenshot: boolean
  onClose: () => void
  onUploaded: () => void
}) {
  const store = useRoomStore()
  const source = useObjectUrl(file)
  const [sending, setSending] = useState(false)
  const [error, setError] = useState('')
  const upload = useRef<AbortController | null>(null)
  useEffect(() => () => upload.current?.abort(), [])
  async function send() {
    if (upload.current || !store.rights.peek().image) return
    upload.current = new AbortController()
    const { signal } = upload.current
    setSending(true)
    setError('')
    const form = new FormData()
    form.append('file', file)
    try {
      await api.post(`/api/rooms/${encodeURIComponent(store.room)}/media`, form, signal)
      if (!signal.aborted) onUploaded()
    } catch (e) {
      if (signal.aborted) return
      setError(errorText(e))
      setSending(false)
      upload.current = null
    }
  }
  return <Modal title="Upload this file?" size={screenshot ? 'lg' : 'sm'} onClose={onClose} footer={<>
    <Button onClick={onClose}>Cancel</Button>
    <Button variant="primary" icon="upload" disabled={sending || !store.rights.value.image || store.server.value !== 'connected'} onClick={() => { void send() }}>{sending ? 'Uploading…' : 'Upload'}</Button>
  </>}>
    <div class={styles.frame}>
      {source && (file.type.startsWith('video/')
        ? <video class={styles.preview} src={source} autoplay loop muted playsInline />
        : <img class={styles.preview} src={source} alt="Upload preview" />)}
    </div>
    <div class={styles.file}><span class={styles.name}>{file.name}</span><span>{fileSize(file.size)}</span></div>
    {error && <Notice tone="error">{error}</Notice>}
  </Modal>
}
