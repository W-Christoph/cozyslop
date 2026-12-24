import { Button } from '../Button'
import { Notice } from '../ui/Notice'
import styles from './LoadError.module.css'

// In place of what could not be loaded, with a way to try again.
export function LoadError({ error, onRetry }: { error: string; onRetry: () => void }) {
  return (
    <div class={styles.failed}>
      <Notice tone="error">{error}</Notice>
      <Button size="sm" icon="refresh" onClick={onRetry}>Try again</Button>
    </div>
  )
}
