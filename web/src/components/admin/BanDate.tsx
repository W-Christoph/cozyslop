import { useRef, useState } from 'preact/hooks'
import { Button } from '../Button'
import { Field, Input } from '../ui/Field'
import styles from './BanDate.module.css'

// incomplete: only part of a date is typed in. The browser gives such a date
// as empty, which would mean forever.
export function BanDate({ banned, until, incomplete, busy, name, onUntil }: {
  banned: boolean
  until: string
  incomplete: boolean
  busy: boolean
  name: string
  onUntil: (value: string, incomplete: boolean) => void
}) {
  const [open, setOpen] = useState(false)
  const trigger = useRef<HTMLButtonElement>(null)
  const before = useRef('') // the date when the editor opened
  const closing = useRef(false)
  // Closed, nobody would see that the date is not finished.
  const toggle = () => {
    if (incomplete) return
    before.current = until
    closing.current = false
    setOpen((value) => !value)
  }
  function close() {
    closing.current = true
    setOpen(false)
    trigger.current?.focus()
  }
  // Typing the first parts of a date, or deleting the last, is no input to the
  // browser.
  function check({ value, validity }: HTMLInputElement) {
    if (!closing.current && validity.badInput !== incomplete) onUntil(value, validity.badInput)
  }
  return <div class={styles.date}>
    <button type="button" class={styles.chip} ref={trigger} disabled={busy}
      aria-label={`Ban date for ${name}`} aria-expanded={open}
      onClick={toggle}>
      {incomplete ? 'Date incomplete' : !banned ? 'No ban' : until ? until.replace('T', ' ') : 'Forever'}
    </button>
    {open && <div class={styles.editor} onKeyDown={(e) => {
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); if (incomplete) onUntil(before.current, false); close() }
    }}>
      <Field label="Banned until" hint={incomplete ? 'Fill in the whole date and time, or empty it.' : 'Empty means forever.'}>
        <Input compact type="datetime-local" aria-label={`Banned until for ${name} (empty means forever)`}
          value={until} disabled={busy} autoFocus
          onInput={(e) => onUntil(e.currentTarget.value, e.currentTarget.validity.badInput)}
          onKeyUp={(e) => check(e.currentTarget)} onBlur={(e) => check(e.currentTarget)} />
      </Field>
      <Button size="sm" variant="ghost" disabled={busy} onClick={() => { if (!incomplete) close() }}>Done</Button>
    </div>}
  </div>
}
