import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'

// The watchlog's hooks and components, with hooks that keep their state in
// the fixture of each test and a server that answers when the test says so.
const hooks = `
  const f = () => globalThis.watchlogFixture
  export const useState = (...args) => f().state(...args)
  export const useRef = (...args) => f().ref(...args)
  export const useEffect = (...args) => f().effect(...args)
  export const useLayoutEffect = useEffect
  export const useMemo = (fn) => fn()
  export const useId = () => 'id'
`
const server = await createServer({
  configFile: false,
  server: { middlewareMode: true },
  plugins: [{
    name: 'watchlog-test-hooks',
    enforce: 'pre',
    transform(code, id) { if (id.includes('/src/')) return code.replaceAll(`'preact/hooks'`, `'virtual:hooks'`).replace(/'[./]*\/app\/state'/g, `'virtual:state'`) },
    resolveId(id) { if (id === 'virtual:hooks' || id === 'virtual:state') return `\0${id.slice(8)}` },
    load(id) { return { '\0hooks': hooks, '\0state': 'export const preferences = { value: {} }' }[id] },
  }],
})
let useWatchlog, useWindows, useKept, WatchHistory, HistoryDays, ShowDialog, AnimeSearch, useAniList, escapeClears, WindowError
try {
  ;({ useWatchlog } = await server.ssrLoadModule('/src/components/watchlog/useWatchlog.ts'))
  ;({ useWindows, useKept } = await server.ssrLoadModule('/src/components/watchlog/WatchlogWindows.tsx'))
  ;({ WatchHistory, HistoryDays } = await server.ssrLoadModule('/src/components/watchlog/WatchHistory.tsx'))
  ;({ ShowDialog } = await server.ssrLoadModule('/src/components/watchlog/ShowDialog.tsx'))
  ;({ AnimeSearch, useAniList } = await server.ssrLoadModule('/src/components/watchlog/AnimeSearch.tsx'))
  ;({ escapeClears } = await server.ssrLoadModule('/src/components/watchlog/searchKeys.ts'))
  ;({ WindowError } = await server.ssrLoadModule('/src/components/watchlog/WindowError.tsx'))
} finally { await server.close() }

const settle = () => new Promise((resolve) => setImmediate(resolve))

// Renders once per render(), as often as needed until no effect changes the
// state. Requests wait in calls until the test answers them.
function fixture(t, component) {
  const slots = [], calls = []
  let index = 0, effects = [], changed = false
  const originals = ['document', 'window', 'fetch'].map((key) => [key, Object.getOwnPropertyDescriptor(globalThis, key)])
  const visible = new Set()
  Object.assign(globalThis, {
    document: { visibilityState: 'visible', addEventListener: (type, fn) => type === 'visibilitychange' && visible.add(fn), removeEventListener: (_, fn) => visible.delete(fn) },
    window: { setTimeout: (fn) => setTimeout(fn, 0), clearTimeout, setInterval: () => 0, clearInterval() {} },
    fetch: (path, init) => new Promise((resolve) => {
      const reply = (status, body) => { resolve(new Response(JSON.stringify(body), { status })); return settle() }
      calls.push({ path: String(path), method: init?.method ?? 'GET', ok: (body = {}) => reply(200, body), fail: (error = 'No.') => reply(500, { error }) })
    }),
  })
  const f = {
    calls,
    waiting: (method, path) => { const at = calls.findIndex((c) => c.method === method && c.path.startsWith(path)); return at < 0 ? undefined : calls.splice(at, 1)[0] },
    refresh: () => visible.forEach((fn) => fn()), // the tab becomes visible again
    state(value) {
      const i = index++
      slots[i] ??= { value: typeof value === 'function' ? value() : value }
      return [slots[i].value, (next) => {
        const value = typeof next === 'function' ? next(slots[i].value) : next
        if (value !== slots[i].value) { slots[i].value = value; changed = true }
      }]
    },
    ref(value) { return slots[index++] ??= { current: value } },
    effect(fn, deps) {
      const i = index++
      if (!slots[i] || !deps || deps.some((dep, j) => dep !== slots[i].deps[j])) effects.push(() => { slots[i]?.cleanup?.(); slots[i] = { deps, cleanup: fn() } })
    },
    render(...args) {
      for (let i = 0; i < 10; i++) {
        index = 0; changed = false
        const out = component(...args), pending = effects
        effects = []
        pending.forEach((fn) => fn())
        if (!changed) return out
      }
      throw new Error('renders without end')
    },
  }
  globalThis.watchlogFixture = f
  t.after(() => {
    slots.forEach((slot) => slot.cleanup?.())
    delete globalThis.watchlogFixture
    for (const [key, descriptor] of originals) descriptor ? Object.defineProperty(globalThis, key, descriptor) : delete globalThis[key]
  })
  return f
}
function nodes(node) {
  if (!node || typeof node !== 'object') return []
  if (Array.isArray(node)) return node.flatMap(nodes)
  return [node, ...nodes(node.props?.children)]
}
const text = (node) => (Array.isArray(node) ? node.map(text).join('') : node && typeof node === 'object' ? text(node.props?.children) : typeof node === 'string' || typeof node === 'number' ? String(node) : '')

const me = { username: 'me', nickname: 'Me', nameColor: '', avatarUrl: '', admin: true }
const show = (id, change = {}) => ({ id, title: `Show ${id}`, titleEnglish: '', episodes: 12, coverUrl: '', nextEpisode: null, nextAiringAt: null, watchUrl: '', ...change })
const log = (watched = [[1, 2]], change = {}) => ({
  anime: [show(1)], people: [], with: [], aliases: [],
  progress: [{ username: 'me', animeId: 1, watched, watchedAt: 1 }], follows: [{ username: 'me', animeId: 1, mode: 'following', changedAt: 1, locked: false }], ...change,
})
async function loaded(t) {
  const f = fixture(t, (version) => useWatchlog(me, undefined, version))
  f.render()
  await f.waiting('GET', '/api/watchlog').ok(log())
  assert.deepEqual(f.render().watchedOf(1, 'me'), [[1, 2]])
  return f
}

test('a refresh never undoes a change that is on its way', async (t) => {
  const f = await loaded(t)
  // Asked for before the change, answered after it.
  f.refresh()
  const early = f.waiting('GET', '/api/watchlog')
  const done = f.render().setWatched(1, 'me', 3, 3, true)
  await early.ok(log())
  assert.deepEqual(f.render().watchedOf(1, 'me'), [[1, 3]])
  // Meanwhile nothing is asked for: the server may not have the change yet.
  f.refresh()
  assert.equal(f.calls.filter((c) => c.method === 'GET').length, 0)
  await f.waiting('PUT', '/api/watchlog/progress/1/me').ok()
  assert.equal(await done, true)
  // What was left out is asked for now.
  await f.waiting('GET', '/api/watchlog').ok(log([[1, 5]]))
  assert.deepEqual(f.render().watchedOf(1, 'me'), [[1, 5]])
})

test('a change the server refuses is said and taken back, but not while another is on its way', async (t) => {
  const f = await loaded(t)
  const first = f.render().setWatched(1, 'me', 3, 3, true), second = f.render().setFollow(1, 'me', 'casual')
  await f.waiting('PUT', '/api/watchlog/progress').fail('Not now.')
  assert.equal(await first, false)
  assert.equal(f.render().error, 'Not now.')
  assert.equal(f.waiting('GET', '/api/watchlog'), undefined)
  await f.waiting('PUT', '/api/watchlog/follow').ok()
  assert.equal(await second, true)
  await f.waiting('GET', '/api/watchlog').ok(log([[1, 2]], { follows: [{ username: 'me', animeId: 1, mode: 'casual', changedAt: 2, locked: false }] }))
  const now = f.render()
  assert.deepEqual([now.watchedOf(1, 'me'), now.modeOf(1, 'me'), now.error], [[[1, 2]], 'casual', 'Not now.'])
})

test('a first load that fails can be tried again; a later one that fails leaves what is shown', async (t) => {
  const f = fixture(t, () => useWatchlog(me))
  f.render()
  await f.waiting('GET', '/api/watchlog').fail('Down.')
  assert.equal(f.render().loadError, 'Down.')
  f.render().reload()
  assert.equal(f.render().loadError, '')
  await f.waiting('GET', '/api/watchlog').ok(log())
  f.refresh()
  await f.waiting('GET', '/api/watchlog').fail('Down.')
  const now = f.render()
  assert.deepEqual([now.loadError, now.error, now.data.anime.length], ['', '', 1])
})

test('removing answers whether it went through, and shows it only then', async (t) => {
  const f = await loaded(t)
  const refused = f.render().remove(1, true)
  assert.equal(f.render().data.anime.length, 1)
  await f.waiting('DELETE', '/api/watchlog/anime/1').fail()
  assert.equal(await refused, false)
  await f.waiting('GET', '/api/watchlog').ok(log())
  const removed = f.render().remove(1, true)
  await f.waiting('DELETE', '/api/watchlog/anime/1').ok()
  assert.equal(await removed, true)
  assert.equal(f.render().data.anime.length, 0)
})

test('a show whose place on the list was refused is not added, and its address not saved', async (t) => {
  const f = await loaded(t)
  const added = f.render().add(show(1), 'planned', { url: 'https://site.example/1', episode: 1 })
  assert.equal(f.render().busy, true)
  await f.waiting('PUT', '/api/watchlog/follow').fail('No.')
  assert.equal(await added, false)
  assert.equal(f.waiting('PUT', '/api/watchlog/anime'), undefined)
  assert.deepEqual([f.render().busy, f.render().error], [false, 'No.'])
})

test('windows forget an old error, stay for a show gone elsewhere, and close once it is removed here', (t) => {
  let cleared = 0
  const f = fixture(t, (found) => {
    const windows = useWindows(() => cleared++, 1)
    return { windows, kept: useKept(found, windows.show) }
  })
  assert.equal(f.render('show').kept, 'show')
  assert.equal(f.render(undefined).kept, 'show')
  f.render().windows.set({ removing: { anime: show(1), everyone: true } })
  assert.equal(cleared, 1)
  f.render().windows.closeAbout(2)
  assert.equal(f.render().windows.any, true)
  f.render().windows.closeAbout(1)
  assert.deepEqual([f.render().windows.any, f.render().kept], [false, undefined])
  assert.equal(WindowError({ error: '' }), null)
  assert.equal(text(WindowError({ error: 'No.' })), 'No.')
})

const entry = (n) => ({ animeId: 1, from: n, to: n, count: 1, watchedAt: n, inRoom: true, with: [] })
test('what I watched: an error stays beside the list and goes, and older ones are added once', async (t) => {
  const f = fixture(t, (version) => WatchHistory({ anime: [show(1)], people: [], version, onShow() {}, onUndo: async () => true }))
  const days = () => nodes(f.render(0)).find((n) => n.type === HistoryDays).props
  const said = () => text(nodes(f.render(0)).find((n) => n.props?.tone === 'error'))
  const listed = () => days().entries.map((e) => e.from)
  f.render(0)
  await f.waiting('GET', '/api/watchlog/history').fail('Down.')
  nodes(f.render(0)).find((n) => n.props?.onRetry).props.onRetry()
  await f.waiting('GET', '/api/watchlog/history').ok({ entries: [entry(9), entry(8)], more: true })
  assert.deepEqual(listed(), [9, 8])
  days().onMore()
  assert.equal(days().busy, true)
  await f.waiting('GET', '/api/watchlog/history?before=8').fail('Down.')
  assert.deepEqual([listed(), said()], [[9, 8], 'Down.'])
  // Two clicks before anything is drawn again.
  const { onMore } = days()
  onMore(); onMore()
  await f.waiting('GET', '/api/watchlog/history?before=8').ok({ entries: [entry(7), entry(6)], more: false })
  f.render(0)
  await f.waiting('GET', '/api/watchlog/history?before=8')?.ok({ entries: [entry(7), entry(6)], more: false })
  assert.deepEqual([listed(), said(), days().onMore], [[9, 8, 7, 6], '', undefined])
  // A refresh brings what is new and leaves the older ones.
  f.refresh()
  await f.waiting('GET', '/api/watchlog/history').ok({ entries: [entry(10), entry(9)], more: true })
  assert.deepEqual([listed(), days().onMore], [[10, 9, 8, 7, 6], undefined])
  // So much is new that some between would be missing.
  f.refresh()
  await f.waiting('GET', '/api/watchlog/history').ok({ entries: [entry(30), entry(29)], more: true })
  assert.deepEqual([listed(), !!days().onMore], [[30, 29], true])
})

test('an address is shown as the server keeps it and said to be saved, and typing survives a refresh', async (t) => {
  const kept = 'https://site.example/show-{ep}'
  const f = fixture(t, (watchUrl) => ShowDialog({ anime: show(1, { watchUrl }), people: [me], self: 'me', names: [], watchedOf: () => [], modeOf: () => null, mayChange: () => true, onAddress: async () => kept }))
  const field = (url = kept) => nodes(f.render(url)).find((n) => n.props?.type === 'url').props
  const save = () => nodes(f.render(kept)).find((n) => n.props?.type === 'submit').props
  const saved = () => nodes(f.render(kept)).some((n) => n.props?.tone === 'success')
  field().onInput({ currentTarget: { value: 'https://site.example/show-5' } })
  assert.equal(save().disabled, false)
  nodes(f.render(kept)).find((n) => n.type === 'form').props.onSubmit({ preventDefault() {} })
  await settle()
  assert.deepEqual([field().value, save().disabled, saved()], [kept, true, true])
  assert.equal(field('https://other.example/{ep}').value, 'https://other.example/{ep}')
  field('https://other.example/{ep}').onInput({ currentTarget: { value: 'https://ty' } })
  assert.deepEqual([field().value, saved()], ['https://ty', false])
})

test('the show search stops its spinner when its text goes, and can keep what it found until then', async (t) => {
  const f = fixture(t, (query) => useAniList(query, true))
  f.render('fri')
  assert.equal(f.render('fri').busy, true)
  await new Promise((resolve) => setTimeout(resolve, 5))
  const first = f.waiting('GET', '/api/watchlog/search')
  assert.equal(f.render('').busy, false)
  await first.ok([show(1)])
  assert.deepEqual([f.render('').busy, f.render('').results], [false, []])
  f.render('fri')
  await new Promise((resolve) => setTimeout(resolve, 5))
  await f.waiting('GET', '/api/watchlog/search').ok([show(1)])
  assert.deepEqual([f.render('fri').results.length, f.render('frie').results.length, f.render('frie').busy], [1, 1, true])
})

test('Escape in a search field closes its results, then empties it, then goes on to the window', (t) => {
  const f = fixture(t, () => AnimeSearch({ onPick() {} }))
  const field = () => nodes(f.render()).find((n) => n.type === 'input').props
  const escape = () => {
    const e = { key: 'Escape', preventDefault() {}, stopPropagation() { e.stopped = true } }
    field().onKeyDown(e)
    return [!!e.stopped, field().value]
  }
  // As preact/compat names the field's onFocus and onInput.
  field().onfocusin()
  field().oninput({ currentTarget: { value: 'fri' } })
  assert.deepEqual([escape(), escape(), escape()], [[true, 'fri'], [true, ''], [false, '']])
  // Other keys go on: the room's shortcuts leave text fields alone themselves.
  escapeClears({ key: 'm', stopPropagation() { assert.fail() } }, 'fri', () => assert.fail())
})
