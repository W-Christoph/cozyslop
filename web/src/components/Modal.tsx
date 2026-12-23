import type { ComponentChildren } from 'preact'
import { useId } from 'preact/hooks'
import { Dialog } from './ui/Dialog'
import { CloseButton } from './ui/CloseButton'
import styles from './Modal.module.css'

export function Modal({
  title,
  onClose,
  children,
  footer,
  size = 'md',
  sheet = false,
}: {
  title: string
  onClose: () => void
  children: ComponentChildren
  footer?: ComponentChildren // buttons, right-aligned under the content
  size?: 'sm' | 'md' | 'lg' | 'xl'
  sheet?: boolean // on a phone from the bottom, as tall as its content; others fill the screen
}) {
  const id = useId()
  return (
    <Dialog id={id} labelledBy={id} onClose={onClose} class={`${styles.modal} ${styles[size]} ${sheet ? styles.sheet : ''}`}>
      <header class={styles.header}>
        <h2 id={id} class={styles.title}>{title}</h2>
        <CloseButton onClick={onClose} />
      </header>
      <div class={styles.body}>{children}</div>
      {footer && <footer class={styles.footer}>{footer}</footer>}
    </Dialog>
  )
}
