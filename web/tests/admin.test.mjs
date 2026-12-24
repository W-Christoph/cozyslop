import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'

// The accounts and admin pages: components are called with hooks supplied by
// each fixture, as in frontend.test.mjs.
const mocks = {
  'preact/compat': `export const createPortal = (node) => node`,
  'preact-iso': `
    export const useLocation = () => globalThis.fixture.location
    export const useRoute = () => ({ params: globalThis.fixture.params })
  `,
  'preact/hooks': ['State', 'Ref', 'Effect', 'Memo'].map((name) => `export const use${name} = (...args) => globalThis.fixture.${name.toLowerCase()}(...args)`).join('\n') + `
    export const useLayoutEffect = useEffect
    export const useCallback = (fn) => fn
    export const useContext = () => null
    export const useId = () => 'id'
  `,
  'cropperjs': `export default class {
    getCroppedCanvas(options) { globalThis.fixture.crop = options; return { toBlob() {} } }
    destroy() {}
  }`,
  '/app/state': `
    const from = (name) => ({ get value() { return globalThis.fixture[name] }, set value(v) { globalThis.fixture[name] = v } })
    export const me = from('me'), serverSettings = from('settings'), preferences = from('preferences'), settingsOpen = from('settingsOpen')
    export const refreshServerSettings = async () => { serverSettings.value = await globalThis.fixture.api.get('/api/settings') }
    export const pendingInvite = { get: () => globalThis.fixture.pending ?? null, set(code) { globalThis.fixture.pending = code }, clear() { globalThis.fixture.pending = null } }
    export const register = (username, password, inviteCode) => globalThis.fixture.api.post('/api/auth/register', { username, password, inviteCode })
    export const login = async () => {}, logout = async () => {}, refreshMe = async () => {}
    export const resolveTheme = (theme) => theme === 'system' ? 'light' : theme
    export const updatePreferences = (change) => { preferences.value = { ...preferences.value, ...change } }
  `,
}
const server = await createServer({
  configFile: false,
  server: { middlewareMode: true },
  plugins: [{
    name: 'admin-test-fixtures',
    enforce: 'pre',
    transform(code, id) {
      if (!id.includes('/src/')) return
      return code.replace(/(from\s*['"])([^'"]+)(['"])/g, (match, before, path, after) => {
        const key = Object.keys(mocks).find((key) => path === key || path.endsWith(key))
        return key ? `${before}virtual:fixture:${key}${after}` : match
      })
    },
    resolveId(id) { if (id.startsWith('virtual:fixture:')) return `\0${id.slice(8)}` },
    load(id) { if (id.startsWith('\0fixture:')) return mocks[id.slice(9)] },
  }],
})
const load = (path) => server.ssrLoadModule(`/src/${path}`)
let c
try {
  c = Object.assign({}, ...await Promise.all([
    'api.ts', 'components/useRefresh.ts', 'components/ui/CopyField.tsx', 'components/ui/NewPasswordFields.tsx',
    'pages/HomePage.tsx', 'pages/InvitePage.tsx', 'pages/AccessPage.tsx', 'pages/RegisterPage.tsx',
    'pages/admin/AdminPage.tsx', 'pages/admin/ServerSettingsTab.tsx', 'pages/admin/RoomsTab.tsx', 'pages/admin/DiagnosticsTab.tsx',
    'components/admin/InviteList.tsx', 'components/admin/InviteModal.tsx', 'components/admin/PairingRequests.tsx',
    'components/admin/PermissionTable.tsx', 'components/admin/PermissionRow.tsx', 'components/admin/BanDate.tsx', 'components/admin/diagFormat.ts',
    'components/admin/DiagnosticsOverview.tsx', 'components/profile/AvatarChooser.tsx', 'components/settings/AppearanceSection.tsx',
  ].map(async (path) => ({ ...await load(path) }))))
} finally { await server.close() }

function fixture(t, values = {}) {
  const slots = []
  let index = 0, effects = []
  const changed = (slot, deps) => !slot || !deps || deps.some((dep, i) => !Object.is(dep, slot.deps[i]))
  const f = {
    api: c.api, me: null, settings: { message: '', registration: 'open', sourceUrl: 'src', watchlog: false }, preferences: {},
    routed: [], location: { route: (...args) => f.routed.push(args) }, params: {},
    state(value) {
      const slot = slots[index++] ??= { value: typeof value === 'function' ? value() : value }
      return [slot.value, (next) => { slot.value = typeof next === 'function' ? next(slot.value) : next }]
    },
    ref(value) { return slots[index++] ??= { current: value } },
    memo(fn, deps) {
      const i = index++
      if (changed(slots[i], deps)) slots[i] = { value: fn(), deps }
      return slots[i].value
    },
    effect(fn, deps) {
      const i = index++
      if (changed(slots[i], deps)) effects.push(() => { slots[i]?.cleanup?.(); slots[i] = { deps, cleanup: fn() } })
    },
    render(Component, props = {}) {
      index = 0
      const node = Component(props), pending = effects
      // Elements are there before effects run, as in Preact.
      for (const { ref } of nodes(node)) if (ref) ref.current ??= { focus() {} }
      effects = []
      pending.forEach((fn) => fn())
      return node
    },
    unmount() { slots.forEach((slot) => slot.cleanup?.()) },
    ...values,
  }
  globalThis.fixture = f
  t.after(() => { f.unmount(); delete globalThis.fixture })
  return f
}
function globals(t, values) {
  for (const [key, value] of Object.entries(values)) {
    const before = Object.getOwnPropertyDescriptor(globalThis, key)
    Object.defineProperty(globalThis, key, { configurable: true, writable: true, value })
    t.after(() => { if (before) Object.defineProperty(globalThis, key, before); else delete globalThis[key] })
  }
}
// The page's timers and visibility, moved by hand.
function page(t) {
  const timers = new Map(), listeners = new Set()
  let id = 0
  const p = {
    timers, visibilityState: 'visible',
    tick: () => [...timers.values()].forEach(([fn]) => fn()),
    show(state) { p.visibilityState = state; [...listeners].forEach((fn) => fn()) },
    addEventListener: (_, fn) => listeners.add(fn), removeEventListener: (_, fn) => listeners.delete(fn),
  }
  globals(t, {
    document: p, requestAnimationFrame() {},
    window: { setTimeout: () => 0, clearTimeout() {}, setInterval(fn, ms) { timers.set(++id, [fn, ms]); return id }, clearInterval: (timer) => timers.delete(timer) },
  })
  return p
}
// A server: answer(path, method, body) gives the reply, or [status, reply].
function serve(t, answer) {
  const calls = []
  globals(t, { fetch: async (path, init) => {
    const body = init.body && JSON.parse(init.body)
    calls.push(`${init.method} ${path}`)
    const reply = await answer(path, init.method, body)
    const [status, data] = Array.isArray(reply) && typeof reply[0] === 'number' ? reply : [200, reply]
    return { ok: status < 400, status, json: async () => data, text: async () => data }
  } })
  return calls
}
const settle = () => new Promise((resolve) => setImmediate(resolve))
const nodes = (node) => !node || typeof node !== 'object' ? [] : Array.isArray(node) ? node.flatMap(nodes) : [node, ...nodes(node.props?.children), ...nodes(node.props?.footer), ...nodes(node.props?.actions)]
const all = (node, name) => nodes(node).filter((n) => n.type === name || n.type?.name === name)
const one = (node, name) => all(node, name)[0]
const words = (node) => Array.isArray(node) ? node.map(words).join('') : node && typeof node === 'object' ? words(node.props?.children) : typeof node === 'string' || typeof node === 'number' ? String(node) : ''
const button = (node, text) => all(node, 'Button').find((n) => words(n) === text)
const notice = (node) => words(one(node, 'Notice'))
const gone = [404, { error: 'This invite is invalid or has expired.' }]

test('a page refreshes when it is seen again and while it is visible, not while hidden', (t) => {
  const f = fixture(t), p = page(t)
  let count = 0
  f.render(() => c.useRefresh(() => count++))
  assert.equal(count, 0, 'the first load is the page’s own')
  assert.deepEqual([...p.timers.values()].map(([, ms]) => ms), [30_000])
  p.tick(); assert.equal(count, 1)
  p.show('hidden'); assert.equal(count, 1); assert.equal(p.timers.size, 0)
  p.show('visible'); assert.equal(count, 2); assert.equal(p.timers.size, 1)
  f.unmount(); p.show('visible')
  assert.equal(count, 2); assert.equal(p.timers.size, 0)
})

test('the rooms page refreshes quietly, and gets over a failed first load', async (t) => {
  const f = fixture(t), p = page(t)
  let reply = [503, { error: 'Unavailable.' }]
  serve(t, () => reply)
  const render = () => f.render(c.HomePage)
  render(); await settle()
  assert.equal(notice(render()), 'Unavailable.')
  assert.equal(one(render(), 'EmptyState'), undefined)
  reply = [{ name: 'default', access: 'public', userCount: 1, open: true, online: true }]
  p.show('visible'); await settle()
  assert.equal(one(render(), 'Notice'), undefined)
  assert.match(words(render()), /1 watching/)
  reply = [{ ...reply[0], userCount: 4 }]
  p.tick(); await settle()
  assert.match(words(render()), /4 watching/)
  reply = [503, { error: 'Unavailable.' }]
  p.tick(); await settle()
  assert.equal(one(render(), 'Notice'), undefined)
  assert.match(words(render()), /4 watching/)
})

test('server settings cannot be saved before they have loaded; saving asks for nothing else', async (t) => {
  const f = fixture(t), sent = []
  let failed = true
  const calls = serve(t, (path, method, body) => {
    if (method === 'PUT') { sent.push(body); return body }
    return failed ? [503, { error: 'Unavailable.' }] : { message: 'Movie at eight', registration: 'open', watchlog: true, sourceUrl: 'src' }
  })
  const render = () => f.render(c.ServerSettingsTab)
  assert.ok(one(render(), 'Spinner'))
  await settle()
  assert.equal(one(render(), 'form'), undefined)
  assert.equal(one(render(), 'FormActions').props.error, 'Unavailable.')
  failed = false
  button(render(), 'Try again').props.onClick(); await settle()
  assert.equal(one(render(), 'Textarea').props.value, 'Movie at eight')
  one(render(), 'Textarea').props.onInput({ currentTarget: { value: 'Movie at nine' } })
  failed = true // nothing is loaded again: that could fail although it saved
  one(render(), 'form').props.onSubmit({ preventDefault() {} }); await settle()
  assert.deepEqual(sent, [{ message: 'Movie at nine', registration: 'open', watchlog: true }])
  assert.equal(one(render(), 'FormActions').props.message, 'Settings saved.')
  assert.equal(one(render(), 'FormActions').props.error, '')
  assert.deepEqual(f.settings, { message: 'Movie at nine', registration: 'open', watchlog: true, sourceUrl: 'src' })
  assert.deepEqual(calls, ['GET /api/settings', 'GET /api/settings', 'PUT /api/admin/settings'])
})

test('opening an invite uses nothing; joining does, and Back does not return to it', async (t) => {
  for (const admin of [false, true]) {
    const f = fixture(t, { me: { username: 'alice', admin }, params: { code: 'abc' }, pending: 'abc' })
    const calls = serve(t, (path, method) => method === 'POST' ? [204] : { room: 'default', temporary: false })
    const render = () => f.render(c.InvitePage)
    render(); await settle()
    assert.equal(render().props.message, "You're invited")
    assert.deepEqual(calls, ['GET /api/invites/abc'])
    assert.equal(f.pending, null, 'a later login goes to the rooms')
    await button(render(), 'Join default').props.onClick()
    assert.deepEqual(calls.slice(1), admin ? [] : ['POST /api/invites/abc/redeem'], 'an admin may enter without it')
    assert.deepEqual(f.routed, [['/room/default', true]])
    f.unmount()
  }
})

test('an invite lets in who used it before without using it again, and says why others cannot', async (t) => {
  const taken = [403, { error: 'You can no longer enter this room with this invite. Ask an admin for access.' }]
  let reply = { room: 'default', temporary: false, used: true }
  const calls = serve(t, () => reply)
  const f = fixture(t, { me: { username: 'alice' }, params: { code: 'abc' } })
  f.render(c.InvitePage); await settle()
  const page = f.render(c.InvitePage)
  assert.equal(page.props.message, 'You already used this invite')
  await button(page, 'Join default').props.onClick()
  assert.deepEqual(calls, ['GET /api/invites/abc'])
  assert.deepEqual(f.routed, [['/room/default', true]])
  f.unmount()
  for (const [me, answer] of [[{ username: 'bob' }, taken], [{ username: 'bob' }, gone], [null, gone]]) {
    reply = answer
    const g = fixture(t, { me, params: { code: 'abc' }, pending: 'abc' })
    g.render(c.InvitePage); await settle()
    const { message, submessage } = g.render(c.InvitePage).props
    assert.deepEqual([message, submessage], ['Invite not usable', answer[1].error])
    assert.equal(g.pending, null, 'later logins do not land here again')
    g.unmount()
  }
})

test('an invite waits for the login, also when the server could not be asked', async (t) => {
  let reply = { room: 'default', temporary: false }
  serve(t, () => reply)
  const f = fixture(t, { params: { code: 'abc' } })
  f.render(c.InvitePage); await settle()
  assert.equal(f.render(c.InvitePage).props.message, 'Not logged in')
  assert.equal(f.pending, 'abc')
  f.unmount()
  reply = [503, { error: 'Unavailable.' }]
  const g = fixture(t, { params: { code: 'abc' }, pending: 'abc' })
  g.render(c.InvitePage); await settle()
  assert.equal(g.render(c.InvitePage).props.submessage, 'Unavailable.')
  assert.equal(g.pending, 'abc')
})

test('an invite that ran out does not stand in the way of signing up', async (t) => {
  for (const registration of ['open', 'invite']) {
    const f = fixture(t, { pending: 'old', settings: { registration } }), sent = []
    serve(t, (path, method, body) => {
      if (method === 'GET') return gone
      sent.push(body.inviteCode)
      return body.inviteCode ? [400, { error: 'That invite is invalid or has expired.' }] : { user: {} }
    })
    const render = () => f.render(c.RegisterPage)
    const submit = async () => { one(render(), 'form').props.onSubmit({ preventDefault() {} }); await settle(); await settle() }
    const code = () => all(render(), 'Field').find((n) => n.props.label === 'Invite code').props.children.props
    assert.equal(code().value, 'old')
    assert.ok(!code().readOnly)
    await submit()
    assert.equal(f.pending, null)
    assert.match(notice(render()), /invalid or has expired/)
    assert.equal(code().value, registration === 'open' ? '' : 'old')
    if (registration === 'open') {
      await submit()
      assert.deepEqual(sent, ['old', ''])
      assert.equal(f.routed.length, 1)
    }
    f.unmount()
  }
})

test('a refusal for another reason keeps the invite code', async (t) => {
  const f = fixture(t, { pending: 'good' })
  serve(t, (path, method) => method === 'GET' ? { room: 'default', temporary: false } : [400, { error: 'Usernames are 2 to 12 letters.' }])
  f.render(c.RegisterPage)
  one(f.render(c.RegisterPage), 'form').props.onSubmit({ preventDefault() {} }); await settle(); await settle()
  assert.equal(f.pending, 'good')
  assert.equal(notice(f.render(c.RegisterPage)), 'Usernames are 2 to 12 letters.')
})

test('pages that only send people on leave no entry for Back', async (t) => {
  const f = fixture(t, { params: { code: 'abc' } })
  serve(t, () => ({ room: 'default', temporary: true }))
  f.render(c.AccessPage); await settle()
  f.unmount()
  const g = fixture(t)
  g.render(c.AdminPage)
  assert.deepEqual([...f.routed, ...g.routed], [['/room/default?access=abc', true], ['/', true]])
})

test('the invite list tells used up from expired, and has no links to follow by mistake', async (t) => {
  const f = fixture(t), now = Date.now() / 1000
  const invite = { room: 'default', temporary: false, name: '', uses: 0, maxUses: 1, expiresAt: null, valid: false }
  globals(t, { location: { origin: 'https://cozy.test' } })
  serve(t, () => [
    { ...invite, code: 'a', path: '/invite/a', valid: true, expiresAt: now + 600 },
    { ...invite, code: 'b', path: '/invite/b', uses: 1 },
    { ...invite, code: 'c', path: '/invite/c', uses: 1, expiresAt: now + 600 },
    { ...invite, code: 'd', path: '/invite/d', expiresAt: now - 600 },
  ])
  f.render(c.InviteList); await settle()
  const rows = all(f.render(c.InviteList), 'tr')
  const status = (row) => all(row, 'Badge').find((n) => n.props.tone)
  assert.deepEqual(rows.map((row) => words(status(row))), ['Active', 'Used up', 'Used up', 'Expired'])
  assert.deepEqual(rows.map((row) => status(row).props.title.split(' ')[0]), ['Expires', 'Never', 'Expires', 'Expired'])
  assert.equal(all(rows, 'a').length, 0)
  assert.match(words(rows[0]), /https:\/\/cozy\.test\/invite\/a/)
})

test('a link is made for the options shown: they stay put meanwhile, and changing them takes it away', async (t) => {
  const f = fixture(t)
  let answer
  globals(t, { location: { origin: 'https://cozy.test' } })
  serve(t, () => new Promise((resolve) => { answer = resolve }))
  const render = () => f.render(c.InviteModal, { room: 'default', onClose() {} })
  const controls = () => ['RadioCards', 'ToggleRow', 'Select', 'Input'].flatMap((name) => all(render(), name))
  assert.equal(controls().length, 7)
  one(render(), 'form').props.onSubmit({ preventDefault() {} }); await settle()
  assert.ok(controls().every((n) => n.props.disabled))
  answer({ path: '/invite/a' }); await settle()
  assert.ok(controls().every((n) => !n.props.disabled))
  assert.equal(one(render(), 'CopyField').props.value, 'https://cozy.test/invite/a')
  one(render(), 'ToggleRow').props.onChange(true)
  assert.equal(one(render(), 'CopyField'), undefined)
})

test('adding a permission does not replace one that is there', async (t) => {
  const f = fixture(t), row = { ...c.blankPermission('default'), username: 'alice', banned: true }
  let list = []
  const calls = serve(t, (path, method, body) => method === 'PUT' ? { ...row, ...body, username: 'bob' } : path === '/api/rooms' ? [{ name: 'default' }] : list)
  const render = () => f.render(c.PermissionTable)
  render(); await settle()
  list = [row] // banned since the table was loaded
  const create = one(render(), 'PermissionRow').props
  assert.equal(await create.isTaken('default', 'Alice'), true)
  assert.equal(await create.isTaken('default', 'bob'), false)
  const rows = all(one(render(), 'AdminTable'), 'PermissionRow')
  assert.deepEqual(rows.map((n) => n.props.permission), [row], 'the table shows it')
  f.unmount()

  const g = fixture(t), form = () => g.render(c.PermissionRow, create)
  const add = async (username) => {
    one(form(), 'PermissionFields').props.onChange({ username })
    calls.length = 0
    form().props.onSubmit({ preventDefault() {} }); await settle(); await settle()
  }
  await add('alice')
  assert.deepEqual(calls, ['GET /api/admin/permissions?room=default'])
  assert.equal(notice(form()), 'alice already has a permission in default. Change it in the table below.')
  assert.equal(one(form(), 'PermissionFields').props.draft.username, 'alice')
  await add('bob')
  assert.deepEqual(calls, ['GET /api/admin/permissions?room=default', 'PUT /api/admin/permissions/default/bob'])
})

test('a half-typed ban date is not saved as forever', async (t) => {
  const f = fixture(t), permission = { ...c.blankPermission('default'), username: 'alice', banned: true }
  const calls = serve(t, () => permission)
  const render = () => f.render(c.PermissionRow, { permission, rooms: [], onSaved() {}, onDeleted() {} })
  one(render(), 'PermissionFields').props.onUntil('', true)
  button(render(), 'Save').props.onClick(); await settle()
  assert.deepEqual(calls, [])
  assert.match(notice(render()), /incomplete/)
  one(render(), 'PermissionFields').props.onUntil('', false)
  assert.equal(button(render(), 'Save').props.disabled, true, 'as it was')
})

test('the ban date editor stays open while the date is half typed; Escape drops it', (t) => {
  const f = fixture(t), props = { banned: true, until: '2026-11-01T12:30', incomplete: false, busy: false, name: 'alice' }
  props.onUntil = (until, incomplete) => Object.assign(props, { until, incomplete })
  const render = () => f.render(c.BanDate, props)
  const chip = () => one(render(), 'button'), field = () => one(render(), 'Input')?.props
  const typed = (value, badInput) => ({ currentTarget: { value, validity: { badInput } } })
  chip().props.onClick()
  field().onInput(typed('', true))
  assert.equal(words(chip()), 'Date incomplete')
  button(render(), 'Done').props.onClick(); chip().props.onClick()
  assert.ok(field(), 'closed, nobody would see why')
  one(render(), 'div').props.children[1].props.onKeyDown({ key: 'Escape', preventDefault() {}, stopPropagation() {} })
  assert.equal(field(), undefined)
  assert.equal(words(chip()), '2026-11-01 12:30')
  // The first parts of a date, and deleting the last, are no input event.
  Object.assign(props, { until: '' })
  chip().props.onClick()
  field().onKeyUp(typed('', true)); assert.equal(props.incomplete, true)
  field().onBlur(typed('', false)); assert.equal(props.incomplete, false)
  assert.equal(words(chip()), 'Forever')
})

test('a cropped avatar is no larger than the server needs', (t) => {
  const f = fixture(t)
  globals(t, { URL: { createObjectURL: () => 'blob:', revokeObjectURL() {} } })
  const render = () => f.render(c.AvatarChooser, { avatar: '', disabled: false, onCrop() {} })
  one(render(), 'input').props.onChange({ currentTarget: { files: [new Blob([], { type: 'image/png' })] } })
  render()
  button(render(), 'Crop').props.onClick()
  assert.equal(f.crop.maxWidth, 512)
  assert.equal(f.crop.maxHeight, 512)
})

test('the pairing answer says when its request is gone, and does not come back', async (t) => {
  const f = fixture(t), p = page(t), request = { id: 'r1', name: 'home', code: 'K7F2', ip: '203.0.113.7', createdAt: Date.now(), expiresAt: 0 }
  let list = [request]
  serve(t, () => list)
  const render = () => f.render(c.PairingRequests, { rooms: [], onAccepted() {} })
  const poll = async () => { p.tick(); await settle() }
  render(); await settle()
  button(render(), 'Accept').props.onClick()
  assert.equal(one(render(), 'PairingAnswer').props.gone, false)
  list = []; await poll()
  assert.equal(one(render(), 'Section'), undefined)
  const answer = one(render(), 'PairingAnswer')
  assert.equal(answer.props.gone, true)
  answer.props.onClose()
  assert.equal(render(), null)
  list = [{ ...request, id: 'r2' }]; await poll()
  assert.equal(one(render(), 'PairingAnswer'), undefined)
  f.unmount()
  const g = fixture(t), modal = g.render(c.PairingAnswer, { ...answer.props, mode: 'accept', request })
  assert.match(notice(modal), /This request is gone/)
  assert.equal(button(modal, 'Accept').props.disabled, true)
})

const entry = (id) => ({ id, time: id, kind: 'event', level: 'INFO', msg: `entry ${id}` })
function diagnostics(t) {
  const f = fixture(t), asked = []
  page(t)
  const summary = { enabled: true, boots: [], counts: {}, samples: [], anilist: [] }
  const source = {
    summary: async () => summary, stalls: async () => [], rooms: async () => ['default'],
    entries: (filter, before) => new Promise((resolve) => asked.push({ filter, before, resolve })),
  }
  return { asked, render: () => f.render(c.DiagnosticsTab, { source }) }
}

test('diagnostics drop older entries of a filter that is no longer set', async (t) => {
  const { asked, render } = diagnostics(t)
  render(); await settle()
  asked[0].resolve(Array.from({ length: 100 }, (_, i) => entry(200 - i))); await settle()
  const list = () => one(render(), 'DiagEntryList').props
  assert.equal(list().more, true)
  list().onMore(); await settle()
  assert.equal(asked[1].before, 101)
  list().onFilter({ level: 'error' }); render(); await settle()
  asked[1].resolve([entry(1)]); await settle()
  assert.equal(list().entries.length, 100)
  assert.equal(list().loading, true, 'the new list is still on its way')
  asked[2].resolve([entry(7)]); await settle()
  assert.deepEqual(list().entries.map((e) => e.id), [7])
  assert.equal(list().loading, false)
})

test('a number in diagnostics leads to what it counted, whatever was searched before', async (t) => {
  const { render } = diagnostics(t)
  render(); await settle()
  const search = () => one(render(), 'DiagEntryList').props.onFilter({ text: 'disk', room: 'default' })
  const shown = () => { const { groups, level, text, room } = one(render(), 'DiagEntryList').props.filter; return { groups, level, text, room } }
  search()
  one(render(), 'DiagnosticsOverview').props.onPick('errors')
  assert.deepEqual(shown(), { groups: ['log'], level: 'error', text: '', room: '' })
  search()
  one(render(), 'DiagnosticsOverview').props.onPick('requests')
  assert.deepEqual(shown(), { groups: ['requests'], level: '', text: '', room: '' })
  search()
  one(render(), 'Incidents').props.onAround(1_000_000)
  assert.deepEqual({ ...shown(), groups: 0 }, { groups: 0, level: '', text: '', room: '' })
})

test('a room removed while the list is on its way stays removed; a failed refresh is said', async (t) => {
  const f = fixture(t), p = page(t), room = { name: 'extra', source: 'registered', connected: true, userCount: 0 }
  const asked = []
  serve(t, () => new Promise((resolve) => asked.push(resolve)))
  const render = () => f.render(c.RoomsTab)
  const rooms = () => all(one(render(), 'AdminTable'), 'tr').length
  render(); await settle()
  asked[0]([room]); await settle()
  assert.equal(rooms(), 1)
  p.tick(); await settle()
  button(render(), 'Remove').props.onClick()
  one(render(), 'RoomModal').props.onRemoved('extra')
  asked[1]([room]); await settle()
  assert.equal(rooms(), 0)
  assert.equal(asked.length, 3, 'asked again')
  asked[2]([]); await settle()
  p.tick(); await settle()
  asked[3]([503, { error: 'Unavailable.' }]); await settle()
  assert.equal(notice(render()), 'Unavailable.')
  p.tick(); await settle()
  asked[4]([room]); await settle()
  assert.equal(rooms(), 1)
  assert.notEqual(notice(render()), 'Unavailable.')
})

test('durations never have 60 of the smaller unit, and long ones are in hours', () => {
  const shown = [340, 999.7, 1000, 7400, 9990, 40_000, 59_700, 60_000, 90_000, 119_800, 900_000, 3_599_900, 3_600_000, 5_400_000, 540 * 60_000].map(c.duration)
  assert.deepEqual(shown, ['340 ms', '1 s', '1 s', '7.4 s', '10 s', '40 s', '1 min', '1 min', '1 min 30 s', '2 min', '15 min', '1 h', '1 h', '1 h 30 min', '9 h'])
})

test('the theme the device has chosen can be chosen for good', (t) => {
  const f = fixture(t, { preferences: { theme: 'system', accent: 'orange' } })
  const render = () => f.render(c.AppearanceSection)
  const cards = nodes(render()).find((n) => n.type === 'div' && one(n, 'RadioCards') && n.props.onClick)
  cards.props.onClick({ target: { value: 'dark' } })
  cards.props.onClick({ target: {} })
  assert.equal(f.preferences.theme, 'system', 'another card is a change, not only a click')
  cards.props.onClick({ target: { value: 'light' } })
  assert.equal(f.preferences.theme, 'light')
})

test('a copied text says so, and says what to do where copying is not allowed', async (t) => {
  const f = fixture(t), copied = []
  let allowed = true
  globals(t, { navigator: { clipboard: { writeText: async (text) => { if (!allowed) throw new Error('no'); copied.push(text) } } } })
  const render = (props) => f.render(c.CopyField, { label: 'Token', value: 'secret', ...props })
  await button(render(), 'Copy').props.onClick()
  assert.equal(notice(render()), 'Token copied.')
  assert.equal(one(render(), 'Input').props.readOnly, true)
  const rows = { label: 'Container environment', what: 'Environment', value: 'A=1\nB=2', rows: 3 }
  await button(render(rows), 'Copy environment').props.onClick()
  assert.equal(one(render(rows), 'Textarea').props.value, rows.value)
  assert.deepEqual(copied, ['secret', rows.value])
  allowed = false
  await button(render(), 'Copy').props.onClick()
  assert.equal(one(render(), 'Notice').props.tone, 'error')
  assert.match(notice(render()), /Select the text/)
})

test('a new password is typed twice', (t) => {
  const f = fixture(t), use = () => f.render(() => c.useNewPassword())
  const inputs = () => all(c.NewPasswordFields({ value: use() }), 'Input')
  inputs()[0].props.onInput({ currentTarget: { value: 'longenough' } })
  assert.equal(use().error, 'Passwords do not match')
  inputs()[1].props.onInput({ currentTarget: { value: 'longenough' } })
  assert.equal(use().error, '')
  use().clear()
  assert.deepEqual([use().password, use().confirmation], ['', ''])
  assert.deepEqual(all(c.NewPasswordFields({ value: use(), label: 'Password' }), 'Field').map((n) => n.props.label), ['Password', 'Confirm password'])
})

test('text answers handle errors like the others', async (t) => {
  const lost = []
  c.setUnauthorizedHandler((path) => lost.push(path))
  t.after(() => c.setUnauthorizedHandler(() => {}))
  let reply = 'memory: 1 GB'
  serve(t, () => reply)
  assert.equal(await c.adminDiagnostics.snapshot(), reply)
  reply = [401, { error: 'Log in first.' }]
  await assert.rejects(c.adminDiagnostics.snapshot(), { status: 401, message: 'Log in first.' })
  assert.deepEqual(lost, ['/api/admin/diagnostics/snapshot'])
})
