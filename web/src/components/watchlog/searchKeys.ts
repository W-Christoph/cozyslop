// Escape empties a search field first; only from an empty one it goes on, to
// the window around it, which it closes.
export function escapeClears(e: KeyboardEvent, text: string, clear: () => void) {
  if (e.key !== 'Escape' || !text) return
  e.preventDefault()
  e.stopPropagation()
  clear()
}
