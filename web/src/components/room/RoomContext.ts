import { createContext } from 'preact'
import { signal } from '@preact/signals'
import { useContext } from 'preact/hooks'
import type { RoomStore } from '../../room/store'

// One show's window of the watchlog, alone.
export interface WatchlogFocus { animeId: number }

// Set by a part of the room that wants a window of the watchlog opened; the
// room page opens it and clears this.
export const watchlogWanted = signal<WatchlogFocus | null>(null)

export const RoomContext = createContext<RoomStore | null>(null)

export function useRoomStore(): RoomStore {
  const store = useContext(RoomContext)
  if (!store) throw new Error('Room components must be inside RoomContext')
  return store
}
