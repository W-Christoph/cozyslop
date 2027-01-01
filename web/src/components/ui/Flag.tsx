import { Icon } from './Icon'
import styles from './Flag.module.css'

// Of country-flag-icons, each loaded when it is shown: Windows has no flags
// among its emoji.
const flags = import.meta.glob<string>('/node_modules/country-flag-icons/3x2/??.svg', { query: '?url&no-inline', import: 'default', eager: true })

// A country's flag ("SE"), next to its name; a globe if it has none.
export function Flag({ country, large }: { country: string; large?: boolean }) {
  const url = flags[`/node_modules/country-flag-icons/3x2/${country}.svg`]
  return <span class={`${styles.flag} ${large ? styles.large : ''}`} aria-hidden="true">
    {url ? <img src={url} alt="" loading="lazy" /> : <Icon name="globe" size={large ? 24 : 18} />}
  </span>
}
