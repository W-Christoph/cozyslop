import { EmptyState } from '../ui/EmptyState'
import { Icon } from '../ui/Icon'
import { pageLabel, type Setting } from './settingsIndex'
import styles from './SettingsSearch.module.css'

const LIST = 'settings-search-results'
const optionId = (index: number) => `${LIST}-${index}`

// The search field above the navigation. The arrow keys move through the
// results, Enter opens the one marked, Escape empties the field first.
export function SettingsSearchField({ query, results, active, onQuery, onActive, onOpen }: {
  query: string
  results: Setting[]
  active: number
  onQuery: (query: string) => void
  onActive: (index: number) => void
  onOpen: (setting: Setting) => void
}) {
  const keyDown = (e: KeyboardEvent) => {
    if (e.isComposing || !query) return
    const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
    if (step && results.length) onActive((active + step + results.length) % results.length)
    else if (e.key === 'Enter' && results[active]) onOpen(results[active])
    else if (e.key === 'Escape') onQuery('')
    else return
    e.preventDefault()
    e.stopPropagation()
  }
  return (
    <div class={styles.field}>
      <Icon name="search" size={16} class={styles.icon} />
      <input class={styles.input} type="search" role="combobox" list={undefined} aria-label="Search settings" placeholder="Search settings"
        aria-autocomplete="list" aria-expanded={results.length > 0} aria-controls={LIST}
        aria-activedescendant={query && results.length ? optionId(active) : undefined}
        autocomplete="off" autocapitalize="off" spellcheck={false} enterkeyhint="go"
        value={query} onInput={(e) => onQuery(e.currentTarget.value)} onKeyDown={keyDown} />
      {query && <button type="button" class={styles.clear} aria-label="Clear the search" onClick={(e) => {
        onQuery('')
        e.currentTarget.parentElement?.querySelector('input')?.focus()
      }}><Icon name="x" size={16} /></button>}
    </div>
  )
}

// What the search found, in the place of a page.
export function SettingsSearchResults({ query, results, active, onOpen }: {
  query: string
  results: Setting[]
  active: number
  onOpen: (setting: Setting) => void
}) {
  return <>
    <div role="status" class={styles.count}>{results.length ? `${results.length} ${results.length === 1 ? 'setting' : 'settings'} for “${query.trim()}”` : ''}</div>
    <ul id={LIST} role="listbox" aria-label="Settings found" class={styles.results}>
      {results.map((setting, index) => (
        <li key={setting.name} id={optionId(index)} role="option" aria-selected={index === active}
          class={`${styles.result} ${index === active ? styles.active : ''}`}
          ref={(el) => { if (index === active) el?.scrollIntoView?.({ block: 'nearest' }) }}
          // Keeps the focus in the field.
          onMouseDown={(e) => e.preventDefault()} onClick={() => onOpen(setting)}>
          <span class={styles.title}>{setting.title}</span>
          <span class={styles.page}>{pageLabel(setting.page)}</span>
        </li>
      ))}
    </ul>
    {!results.length && <EmptyState icon="search" title={`Nothing found for “${query.trim()}”`}>
      <p>Try another word, like “lag”, “font” or “notification”.</p>
    </EmptyState>}
  </>
}
