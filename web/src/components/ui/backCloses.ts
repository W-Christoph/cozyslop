// The Back button closes what is open over the page (windows, menus), as in
// an app, instead of leaving the page. Each open one has an entry in the
// tab's history; closed another way, it takes its entry along.

const open: { close: () => void }[] = []
// Entries of an earlier load of the page do not count.
const session = Math.random().toString(36).slice(2)
let returning = false // on the way back over entries whose windows are closed
let listening = false

function entries(): number {
  const mark = (history.state as { windows?: { session: string; count: number } } | null)?.windows
  return mark?.session === session ? mark.count : 0
}

// Once the page has drawn: a window that gives way to another keeps its entry
// for it, and a link that closed one has its own page there already.
function settle() {
  window.setTimeout(() => {
    if (returning) return
    const count = entries()
    if (count > open.length) { returning = true; history.go(open.length - count) }
    for (let i = count + 1; i <= open.length; i++) history.pushState({ ...history.state, windows: { session, count: i } }, '')
  }, 0)
}

function moved() {
  if (returning) returning = false
  // The last one first. One may refuse, or ask first: it gets a new entry.
  else for (const item of open.slice(entries()).reverse()) item.close()
  settle()
}

// Call when it opens; the function returned, when it has closed.
export function backCloses(close: () => void): () => void {
  if (typeof history === 'undefined') return () => {} // the unit tests
  if (!listening) { listening = true; window.addEventListener('popstate', moved) }
  const item = { close }
  open.push(item)
  settle()
  return () => { open.splice(open.indexOf(item), 1); settle() }
}
