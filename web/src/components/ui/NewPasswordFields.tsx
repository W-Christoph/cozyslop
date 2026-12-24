import { useState } from 'preact/hooks'
import { Field, Input } from './Field'

// A new password, typed twice. error says why it cannot be sent yet.
export function useNewPassword() {
  const [password, setPassword] = useState(''),
    [confirmation, setConfirmation] = useState('')
  return {
    password, setPassword, confirmation, setConfirmation,
    error: password === confirmation ? '' : 'Passwords do not match',
    clear() { setPassword(''); setConfirmation('') },
  }
}

export function NewPasswordFields({ value, label = 'New password' }: { value: ReturnType<typeof useNewPassword>; label?: string }) {
  return <>
    <Field label={label} hint="At least 8 characters.">
      <Input required type="password" autoComplete="new-password" minLength={8} maxLength={72}
        value={value.password} onInput={(e) => value.setPassword(e.currentTarget.value)} />
    </Field>
    <Field label={`Confirm ${label.toLowerCase()}`}>
      <Input required type="password" autoComplete="new-password" maxLength={72}
        value={value.confirmation} onInput={(e) => value.setConfirmation(e.currentTarget.value)} />
    </Field>
  </>
}
