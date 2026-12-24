import { useEffect, useRef } from 'preact/hooks'

export const REFRESH_MS = 30_000

// Keeps what a page shows current: calls load when the tab becomes visible
// again, and every so often while it is visible. A hidden tab asks for
// nothing. The first load is the page's own; one that fails here should leave
// what is shown alone.
export function useRefresh(load: () => void, everyMs = REFRESH_MS) {
  const latest = useRef(load)
  latest.current = load
  useEffect(() => {
    let timer: number | undefined
    const start = () => {
      window.clearInterval(timer)
      timer = document.visibilityState === 'visible' ? window.setInterval(() => latest.current(), everyMs) : undefined
    }
    const onVisible = () => {
      if (document.visibilityState === 'visible') latest.current()
      start()
    }
    start()
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      window.clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [everyMs])
}
