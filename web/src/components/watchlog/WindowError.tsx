import { Notice } from '../ui/Notice'
import styles from './WindowError.module.css'

// What went wrong in a window, as its last element: it stays in sight at the
// lower edge however far the window is scrolled, and moves nothing above it.
export function WindowError({ error }: { error?: string }) {
  if (!error) return null
  return <div class={styles.error}><Notice tone="error">{error}</Notice></div>
}
