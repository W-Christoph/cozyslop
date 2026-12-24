import { useState } from 'preact/hooks'
import { Button } from '../Button'
import { Field, Input, Textarea } from './Field'
import { Notice } from './Notice'
import styles from './CopyField.module.css'

// False where the browser does not allow it: without HTTPS, pages have no
// clipboard.
export async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    return false
  }
}

// A text to take elsewhere, such as a link, and a button that copies it.
// Give it the value as key where that can change, so that "copied" goes away
// with what was copied.
export function CopyField({ label, value, what = label, rows }: {
  label: string
  value: string
  what?: string // what the messages call it
  rows?: number // over several lines, with the button below
}) {
  const [copied, setCopied] = useState<boolean | null>(null)
  const copy = async () => setCopied(await copyText(value))
  const props = { class: styles.code, readOnly: true, value }
  return <>
    {rows ? <>
      <Field label={label}><Textarea {...props} rows={rows} onFocus={(e) => e.currentTarget.select()} /></Field>
      <Button icon="copy" onClick={copy}>Copy {what.toLowerCase()}</Button>
    </> : <Field label={label}>
      <div class={styles.row}>
        <Input {...props} onFocus={(e) => e.currentTarget.select()} />
        <Button icon="copy" onClick={copy}>Copy</Button>
      </div>
    </Field>}
    {copied === true && <Notice tone="success">{`${what} copied.`}</Notice>}
    {copied === false && <Notice tone="error">Could not copy. Select the text and copy it manually.</Notice>}
  </>
}
