import { useEffect, useState } from 'preact/hooks'
import { api, errorText } from '../../../api'
import type { RoomSettings } from '../../../room/protocol'
import { useRoomStore } from '../RoomContext'

// The room's settings with what this form changed of them and has not saved.
// Those changes stay when the settings come in anew: another admin saved, or
// the connection was lost for a moment.
export function useRoomSettingsForm() {
  const store = useRoomStore()
  const settings = store.settings.value
  const [base, setBase] = useState(settings)
  const [edits, setEdits] = useState<Partial<RoomSettings>>({})
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [message, setMessage] = useState('')
  useEffect(() => { setBase(settings) }, [settings])

  function change<K extends keyof RoomSettings>(field: K, value: RoomSettings[K]) {
    setEdits((current) => ({ ...current, [field]: value }))
    setError('')
    setMessage('')
  }

  async function save() {
    const current = store.settings.value
    if (busy || !current || !store.rights.value.admin) return
    setBusy(true)
    setError('')
    setMessage('')
    try {
      // The server replaces all of them: the latest of every other setting,
      // including screen, goes along.
      const saved = await api.put<RoomSettings>(
        `/api/admin/rooms/${encodeURIComponent(store.room)}/settings`,
        { ...current, ...edits },
      )
      // The room_settings push updates the store for all viewers.
      setBase(saved)
      setEdits((now) => Object.fromEntries(Object.entries(now).filter(([field, value]) => value !== edits[field as keyof RoomSettings])))
      setMessage('Settings saved.')
    } catch (e) {
      setError(errorText(e))
    } finally {
      setBusy(false)
    }
  }
  return { draft: base && { ...base, ...edits }, change, save, busy, error, message }
}
