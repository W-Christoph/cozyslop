import { me } from '../app/state'
import { ButtonLink } from '../components/Button'
import { PageLayout } from '../components/PageLayout'
import { WatchlogView } from '../components/watchlog/WatchlogView'
import { Notice } from '../components/ui/Notice'
import styles from './WatchlogPage.module.css'

export function WatchlogPage() {
  const user = me.value
  return (
    <div class={styles.page}>
      <PageLayout wide title="Watchlog" subtitle="What you can watch, what you are waiting for, and what you have seen.">
        {user?.watchlogOff ? <Notice>You left the watchlog. Take part again in the settings, under Room.</Notice>
          : user ? <WatchlogView user={user} /> : <>
          <Notice>Log in to see the watchlog.</Notice>
          <div class={styles.login}><ButtonLink variant="primary" href="/login">Log in</ButtonLink></div>
        </>}
      </PageLayout>
    </div>
  )
}
