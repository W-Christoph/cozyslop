import { useEffect, useState } from 'preact/hooks'
import styles from './SettingsSearch.module.css'

// Brings a setting the search led to into view and lights it up for a
// moment. The focus goes to it, not to its control, which on a phone could
// open the keyboard; Tab leads on to the control.
export function useFoundSetting() {
  const [found, setFound] = useState<{ name: string } | null>(null)
  useEffect(() => {
    const element = found && document.querySelector<HTMLElement>(`[role="dialog"] [data-setting="${found.name}"]`)
    if (!element) return
    element.scrollIntoView({ block: 'center' })
    element.tabIndex = -1
    element.focus({ preventScroll: true })
    element.classList.add(styles.found)
    const timer = window.setTimeout(() => element.classList.remove(styles.found), 2_500)
    return () => {
      window.clearTimeout(timer)
      element.classList.remove(styles.found)
    }
  }, [found])
  return (name: string) => setFound({ name })
}
