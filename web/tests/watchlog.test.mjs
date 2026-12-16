import test from 'node:test'
import assert from 'node:assert/strict'
import { createServer } from 'vite'

const server = await createServer({ configFile: false, server: { middlewareMode: true } })
let episodes, together, mylist, airing, others
try {
  episodes = await server.ssrLoadModule('/src/components/watchlog/episodes.ts')
  airing = await server.ssrLoadModule('/src/components/watchlog/airing.ts')
  mylist = await server.ssrLoadModule('/src/components/watchlog/list.ts')
  others = await server.ssrLoadModule('/src/components/watchlog/others.ts')
  ; ({ together } = await server.ssrLoadModule('/src/components/watchlog/together.ts'))
} finally { await server.close() }

test('ticking and unticking episodes keeps the ranges in order and joined', () => {
  const { withRange } = episodes
  assert.deepEqual(withRange([], 5, 5, true), [[5, 5]])
  assert.deepEqual(withRange([[5, 5]], 1, 3, true), [[1, 3], [5, 5]])
  assert.deepEqual(withRange([[1, 3], [5, 5]], 4, 4, true), [[1, 5]])
  assert.deepEqual(withRange([[1, 5]], 3, 3, false), [[1, 2], [4, 5]])
  assert.deepEqual(withRange([[1, 2], [4, 5]], 1, 9999, false), [])
  assert.deepEqual(withRange([[2, 4], [8, 9]], 1, 8, true), [[1, 9]])
})

test('what is watched, where to go on and what was skipped', () => {
  const { hasEpisode, countEpisodes, nextEpisode, lastEpisode, skipped, rangeText } = episodes
  const watched = [[1, 1], [5, 6], [9, 9]]
  assert.equal(hasEpisode(watched, 5), true)
  assert.equal(hasEpisode(watched, 4), false)
  assert.equal(countEpisodes(watched), 4)
  assert.equal(nextEpisode(watched), 10)
  assert.equal(nextEpisode([[15, 15]]), 16)
  assert.equal(nextEpisode([]), 1)
  assert.equal(lastEpisode(watched), 9)
  assert.deepEqual(skipped(watched).map(rangeText), ['2–4', '7–8'])
  assert.deepEqual(skipped([[1, 12]]), [])
  assert.equal(episodes.finished([[1, 12]], 12), true)
  assert.equal(episodes.finished([[1, 11]], 12), false)
  assert.equal(episodes.finished([[12, 12]], 12), true)
  assert.equal(episodes.finished([[1, 500]], null), false)
})

test('together goes on after the last episode of whoever is least far', () => {
  const anime = { id: 1, title: 'Show', titleEnglish: '', episodes: 12, coverUrl: '' }
  const of = { a: [[1, 5]], b: [[1, 2], [5, 5]], c: [[1, 12]] }
  assert.deepEqual(together(anime, ['a', 'b'], (u) => of[u]), { next: 6, started: true, behind: [] })
  assert.deepEqual(together(anime, ['a', 'e'], (u) => ({ ...of, e: [[1, 2]] })[u]), { next: 3, started: true, behind: [{ username: 'e', by: 3 }] })
  assert.equal(together(anime, ['c'], (u) => of[u]).next, null)
  assert.deepEqual(together(anime, ['a', 'd'], (u) => of[u] ?? []), { next: 1, started: true, behind: [{ username: 'd', by: 5 }] })
  assert.deepEqual(together(anime, [], () => []), { next: null, started: false, behind: [] })
})

// A list's show, as the server tells it. rows: username -> [mode, episodes watched, when]
const DAY = 86400
const show = (id, change = {}) => ({ id, title: `Show ${id}`, titleEnglish: '', episodes: 12, coverUrl: '', addedAt: 1, nextEpisode: null, nextAiringAt: null, ...change })
function log(shows) {
  const now = Date.now() / 1000
  const out = { anime: [], people: [], progress: [], follows: [], with: [], aliases: [] }
  for (const { anime, rows, with: company = {} } of shows) {
    out.anime.push(anime)
    for (const [username, [mode, watched, daysAgo = 1]] of Object.entries(rows)) {
      if (mode) out.follows.push({ username, animeId: anime.id, mode, changedAt: now - daysAgo * DAY, locked: false })
      if (watched.length) out.progress.push({ username, animeId: anime.id, watched, watchedAt: now - daysAgo * DAY })
    }
    for (const [username, mode] of Object.entries(company)) out.with.push({ username, animeId: anime.id, mode })
  }
  return out
}
const listed = (shows, here = []) => Object.fromEntries(mylist.myList(log(shows), 'me', new Set(here)).map((i) => [i.anime.id, i]))

test('a list is its own: others on a show neither hold it up nor add to it', () => {
  const items = listed([
    { anime: show(1), rows: { me: ['following', [[1, 4]]], bob: ['following', [[1, 1]]] } },
    { anime: show(2), rows: { bob: ['following', [[1, 4]]] } },
    { anime: show(3), rows: { me: ['planned', []], bob: ['planned', []] } },
    { anime: show(4), rows: { me: ['new', [[3, 3]]] } },
    { anime: show(5), rows: { me: ['following', [[12, 12]]] } },
    { anime: show(6), rows: { me: ['dropped', [[1, 2]]] } },
    { anime: show(7), rows: { me: ['following', [[15, 15]]] } },
  ])
  assert.deepEqual(Object.entries(items).map(([id, i]) => [Number(id), i.section, i.next]),
    [[1, 'now', 5], [3, 'want', 1], [4, 'new', 4], [5, 'finished', 13], [6, 'dropped', 3], [7, 'finished', 16]])
  assert.deepEqual(items[1].others, ['bob'])
  assert.deepEqual(items[3].wanting, ['bob'])
})

test('what the others want to watch: what I want to as well first, and nothing started', () => {
  const shows = [
    { anime: show(1), rows: { me: ['planned', []], bob: ['planned', []], cat: ['planned', []] } },
    { anime: show(2), rows: { me: ['planned', []], bob: ['planned', [], 3] } },
    { anime: show(3), rows: { bob: ['planned', []], cat: ['planned', [], 2] } },
    { anime: show(4), rows: { cat: ['planned', []] } },
    // Started by them or by me, or dropped by me: left out.
    { anime: show(5), rows: { me: ['planned', []], bob: ['following', [[1, 2]]] } },
    { anime: show(6), rows: { me: ['following', [[1, 2]]], bob: ['planned', []] } },
    { anime: show(7), rows: { me: ['dropped', []], bob: ['planned', []] } },
    { anime: show(8), rows: { me: ['planned', [[1, 1]]], bob: ['planned', []] } },
    { anime: show(9), rows: { bob: ['planned', [[1, 1]]] } },
  ]
  const items = others.othersList(log(shows), 'me', new Set())
  assert.deepEqual(items.map((i) => [i.anime.id, i.section, i.people.map((p) => p.username)]), [
    [1, 'both', ['bob', 'cat']], [2, 'both', ['bob']], [3, 'theirs', ['bob', 'cat']], [4, 'theirs', ['cat']],
  ])
  // Who is here comes first, and so do their shows.
  const here = others.othersList(log(shows), 'me', new Set(['cat']))
  assert.deepEqual(here.map((i) => i.anime.id), [1, 2, 3, 4])
  assert.deepEqual(here[0].people.map((p) => p.username), ['cat', 'bob'])
  assert.deepEqual(here.filter((i) => i.section === 'theirs').map((i) => i.anime.id), [3, 4])
  // One person's only.
  assert.deepEqual(others.othersList(log(shows), 'me', new Set(), new Set(['cat'])).map((i) => [i.anime.id, i.section]), [[1, 'both'], [4, 'theirs'], [3, 'theirs']])
})

test('a show waits for who it is watched with, unless they are here or have seen the next episode', () => {
  const one = (bob, here = [], company = { bob: 'auto' }) => listed([{ anime: show(1), rows: { me: ['following', [[1, 4]]], bob }, with: company }], here)[1]
  const brief = (i) => [i.section, i.next, i.here, i.waiting]
  assert.deepEqual(brief(one(['following', [[1, 4]]])), ['waiting', 5, [], ['bob']])
  assert.deepEqual(brief(one(['following', [[1, 4]]], ['bob'])), ['now', 5, ['bob'], []])
  assert.deepEqual(brief(one(['following', [[1, 4]]], [], { bob: 'yes' })), ['waiting', 5, [], ['bob']])
  assert.deepEqual(brief(one(['following', [[1, 4]]], [], { bob: 'no' })), ['now', 5, [], []])
  // Picked by hand, they need not have started it, nor have it on their list.
  for (const row of [['planned', []], [null, []]]) {
    assert.deepEqual(brief(one(row, [], { bob: 'yes' })), ['waiting', 5, [], ['bob']], JSON.stringify(row))
    assert.deepEqual(brief(one(row, ['bob'], { bob: 'yes' })), ['now', 1, ['bob'], []])
    assert.deepEqual(brief(one(row, [], { bob: 'auto' })), ['now', 5, [], []])
  }
  assert.deepEqual(listed([{ anime: show(1), rows: { me: ['following', []] }, with: { bob: 'yes' } }])[1].waiting, ['bob'])
  // Ahead: nothing to wait for. Behind and here: from their episode.
  assert.deepEqual(one(['following', [[1, 9]]]).ahead, ['bob'])
  assert.deepEqual(brief(one(['following', [[1, 2]]], ['bob'])), ['now', 3, ['bob'], []])
  assert.deepEqual(one(['following', [[1, 2]]], ['bob']).behind, [{ username: 'bob', by: 2 }])
  // Who paused, dropped or finished it, or left it alone, is not waited for.
  for (const row of [['hold', [[1, 4]]], ['dropped', [[1, 4]]], ['casual', [[1, 4]]], ['following', [[1, 12]]], ['following', [[1, 3]], 70]]) {
    assert.equal(one(row).section, 'now', JSON.stringify(row))
  }
})

test('someone who joined for an episode holds nobody up', () => {
  // 1 to 4 with mika, 5 with tobi too.
  const shows = [{ anime: show(1), rows: { me: ['following', [[1, 5]]], mika: ['following', [[1, 5]]], tobi: ['new', [[5, 5]]] }, with: { mika: 'auto', tobi: 'joined' } }]
  const withMika = listed(shows, ['mika'])[1]
  assert.deepEqual([withMika.section, withMika.next, withMika.here, withMika.joined, withMika.others], ['now', 6, ['mika'], ['tobi'], []])
  assert.deepEqual(listed(shows)[1].waiting, ['mika'])
  // With both here it is the same episode for all.
  assert.equal(listed(shows, ['mika', 'tobi'])[1].next, 6)
})

test('what is left alone is put away, unless it has to air', () => {
  const now = Date.now() / 1000
  const items = listed([
    { anime: show(1), rows: { me: ['following', [[1, 4]], 70] } },
    { anime: show(2, { nextEpisode: 5, nextAiringAt: now + DAY }), rows: { me: ['following', [[1, 4]], 70] } },
    { anime: show(3), rows: { me: ['following', [[1, 4]], 50] } },
    { anime: show(4), rows: { me: ['planned', [], 500] } },
    { anime: show(5), rows: { me: ['casual', [[1, 4]]], bob: ['following', [[1, 4]]] } },
  ])
  assert.deepEqual(Object.values(items).map((i) => i.section), ['hold', 'waiting', 'now', 'want', 'casual'])
  // Casually: along with whoever watches it and is here.
  assert.equal(listed([{ anime: show(5), rows: { me: ['casual', [[1, 4]]], bob: ['following', [[1, 4]]] } }], ['bob'])[5].section, 'now')
})

test('the list starts with who is here, then what was watched last', () => {
  const now = Date.now() / 1000
  const shows = [
    { anime: show(1), rows: { me: ['following', [[1, 4]], 3] } },
    { anime: show(2), rows: { me: ['following', [[1, 4]], 1] } },
    { anime: show(3), rows: { me: ['following', [[1, 4]], 9], bob: ['following', [[1, 4]], 9] }, with: { bob: 'auto' } },
    { anime: show(4, { nextEpisode: 5, nextAiringAt: now + 5 * DAY }), rows: { me: ['following', [[1, 4]]] } },
    { anime: show(5, { nextEpisode: 5, nextAiringAt: now + DAY }), rows: { me: ['following', [[1, 4]]] } },
  ]
  const order = (here) => mylist.myList(log(shows), 'me', new Set(here)).map((i) => i.anime.id)
  assert.deepEqual(order(['bob']), [3, 2, 1, 5, 4])
  assert.deepEqual(order([]), [2, 1, 3, 5, 4])
  assert.equal(mylist.matches({ title: 'Sousou no Frieren', titleEnglish: 'Beyond' }, 'frie  beyond'), true)
  assert.equal(mylist.matches({ title: 'Sousou no Frieren', titleEnglish: '' }, 'frie beyond'), false)
})

test('what has aired, when the next does, and where someone is', () => {
  const now = Date.now() / 1000
  const show = (id, nextEpisode, inHours) => ({ id, title: `Show ${id}`, titleEnglish: '', episodes: null, coverUrl: '', addedAt: id,
    nextEpisode, nextAiringAt: nextEpisode === null ? null : now + inHours * 3600 })
  const later = show(1, 8, 48), soon = show(2, 8, 2), out = show(3, 8, -1)
  assert.equal(airing.aired(later, 7), true)
  assert.equal(airing.aired(later, 8), false)
  assert.equal(airing.aired(out, 8), true)
  assert.equal(airing.aired(out, 9), false)
  assert.equal(airing.aired(show(5, null), 99), true)
  assert.equal(airing.airsIn(now + 2 * 86400 + 5 * 3600 + 1), 'in 2d 5h')
  assert.equal(airing.airsIn(now + 3 * 3600 + 20 * 60), 'in 3h 20m')
  assert.equal(airing.airsIn(now + 60 * 12), 'in 12m')
  assert.equal(airing.episodeAddress({ watchUrl: 'https://site/show?ep={ep}' }, 9), 'https://site/show?ep=9')
  assert.equal(airing.episodeAddress({ watchUrl: '' }, 9), '')

  const { standing } = airing
  assert.equal(standing(soon, []), 'Not started')
  assert.equal(standing(soon, [[5, 5]]), 'Up to ep 5')
  assert.equal(standing(soon, [[1, 7]]), 'Up to date')
  assert.equal(standing(soon, [[1, 8]]), 'Up to date')
  assert.equal(standing({ ...show(5, null), episodes: 28 }, [[1, 28]]), 'Finished')
  assert.equal(standing({ ...show(5, null), episodes: 28 }, [[15, 28]]), 'Finished · eps 1–14 not marked')
  assert.equal(standing({ ...show(5, null), episodes: 28 }, [[1, 3], [5, 28]]), 'Finished · ep 4 not marked')
})
