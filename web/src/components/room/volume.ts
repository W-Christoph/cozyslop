import { preferences, updatePreferences } from '../../app/state'

// Down to zero mutes and keeps the volume to come back to; anything above
// unmutes.
export function setVolume(volume: number) {
  updatePreferences(volume <= 0 ? { muted: true } : { volume: Math.min(100, volume), muted: false })
}

export const isMuted = () => preferences.value.muted || preferences.value.volume === 0

// An older version could keep a volume of zero.
export function toggleMuted() {
  updatePreferences(isMuted() ? { muted: false, volume: preferences.value.volume || 50 } : { muted: true })
}
