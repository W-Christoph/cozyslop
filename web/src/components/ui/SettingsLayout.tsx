import type { ComponentChildren } from 'preact'
import { useEffect, useId, useRef } from 'preact/hooks'
import { Dialog } from './Dialog'
import { CloseButton } from './CloseButton'
import { Icon, type IconName } from './Icon'
import styles from './SettingsLayout.module.css'

export interface NavItem {
  id: string
  label: string
  icon: IconName
  href?: string // a link instead of onSelect
  danger?: boolean
}
export interface NavGroup {
  label?: string
  items: NavItem[]
}

interface Props {
  nav: NavGroup[]
  current: string
  onSelect?: (id: string) => void
  title?: string // instead of the current section's name
  navHeader?: ComponentChildren // above the navigation
  navSearch?: ComponentChildren // a field under it, on phones too
  navFooter?: ComponentChildren // below it
  wide?: boolean // tables: let the content use the whole width
  left?: boolean // no centring: for windows where some sections are wide
  children: ComponentChildren
}

// Navigation on the left, the chosen section on the right: the frame of the
// settings windows and of the admin area.
export function SettingsLayout({ nav, current, title, onSelect, navHeader, navSearch, navFooter, wide, left, children, titleId, onClose, page }: Props & {
  titleId?: string
  onClose?: () => void
  page?: boolean
}) {
  const heading = title ?? nav.flatMap((group) => group.items).find((item) => item.id === current)?.label ?? ''
  // On phones the navigation is a strip to swipe: keep the current item in it.
  const groups = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const item = groups.current?.querySelector<HTMLElement>('[aria-current]')
    if (item && groups.current) groups.current.scrollLeft = item.offsetLeft - (groups.current.clientWidth - item.offsetWidth) / 2
  }, [current])
  // Opening a window puts the focus on its first control. On a phone that must
  // not be the search field, which would bring up the keyboard.
  const focusCurrent = !!navSearch && matchMedia('(pointer: coarse)').matches
  return (
    <div class={`${styles.layout} ${page ? styles.page : ''} ${left ? styles.left : ''}`} data-page={page || undefined}>
      <nav class={styles.nav} aria-label="Sections">
        {navHeader && <div class={styles.navHeader}>{navHeader}</div>}
        {navSearch && <div class={styles.navSearch}>{navSearch}</div>}
        <div class={styles.groups} ref={groups}>
          {nav.map((group, index) => (
            <div class={styles.group} key={group.label ?? index}>
              {group.label && <div class={styles.groupLabel}>{group.label}</div>}
              {group.items.map((item) => {
                const className = `${styles.item} ${item.id === current ? styles.current : ''} ${item.danger ? styles.danger : ''}`
                const content = <><Icon name={item.icon} /><span>{item.label}</span></>
                return item.href
                  ? <a key={item.id} class={className} href={item.href} aria-current={item.id === current ? 'page' : undefined}>{content}</a>
                  : <button key={item.id} type="button" class={className} aria-current={item.id === current ? 'true' : undefined}
                    autofocus={focusCurrent && item.id === current}
                    onClick={() => onSelect?.(item.id)}>{content}</button>
              })}
            </div>
          ))}
        </div>
        {navFooter && <div class={styles.navFooter}>{navFooter}</div>}
      </nav>
      <div class={styles.main}>
        <header class={styles.header}>
          <h2 id={titleId} class={styles.title}>{heading}</h2>
          {onClose && <CloseButton onClick={onClose} />}
        </header>
        <div class={styles.scroll}>
          <div class={`${styles.content} ${wide ? styles.wide : ''}`}>{children}</div>
        </div>
      </div>
    </div>
  )
}

export function SettingsWindow({ onClose, ...props }: Props & { onClose: () => void }) {
  const id = useId()
  return (
    <Dialog id={id} labelledBy={id} onClose={onClose} class={styles.window}>
      <SettingsLayout {...props} titleId={id} onClose={onClose} />
    </Dialog>
  )
}
