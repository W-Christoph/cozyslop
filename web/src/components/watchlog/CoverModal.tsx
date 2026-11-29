import { createPortal } from 'preact/compat'
import { useId, useState } from 'preact/hooks'
import type { WatchAnime } from '../../api'
import { useDialogFocus } from '../ui/useDialogFocus'
import { Cover } from './AnimeSearch'
import { titleOf } from './titles'
import styles from './CoverModal.module.css'

// A show's cover, as large as the screen allows. A click anywhere closes it.
export function CoverModal({ anime, onClose }: { anime: WatchAnime; onClose: () => void }) {
  const dialog = useDialogFocus(useId(), onClose)
  const [container] = useState(() => document.fullscreenElement ?? document.body)
  return createPortal(
    <div class={styles.backdrop} role="dialog" aria-modal="true" ref={dialog} tabIndex={-1} aria-label={`Cover of ${titleOf(anime)}`} onClick={onClose}>
      <Cover anime={anime} size={650} large class={styles.cover} />
    </div>, container)
}
