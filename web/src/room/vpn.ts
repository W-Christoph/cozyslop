import type { VpnChoice } from './protocol'

const regions = typeof Intl !== 'undefined' && 'DisplayNames' in Intl ? new Intl.DisplayNames('en', { type: 'region' }) : null

// "Sweden" for "SE"; '' if it is not known.
export function countryName(code: string) {
  if (!/^[A-Z]{2}$/.test(code)) return ''
  const name = regions?.of(code)
  return name && name !== code ? name : ''
}

// What a VPN is called where one is picked: by its country, as far as that
// is known and its name does not say it already. note is the rest.
export function vpnLabel({ name, country }: Pick<VpnChoice, 'name' | 'country'>): { label: string; note: string } {
  const where = countryName(country)
  return where && !name.toLowerCase().includes(where.toLowerCase()) ? { label: where, note: name } : { label: name, note: '' }
}
