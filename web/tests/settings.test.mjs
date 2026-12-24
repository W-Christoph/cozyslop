import assert from 'node:assert/strict'
import { readdirSync, readFileSync } from 'node:fs'
import test from 'node:test'
import { createServer } from 'vite'

const server = await createServer({ configFile: false, server: { middlewareMode: true, ws: false } })
let searchSettings, settingsIndex, settingsPages
try { ({ searchSettings, settingsIndex, settingsPages } = await server.ssrLoadModule('/src/components/settings/settingsIndex.ts')) }
finally { await server.close() }

const everything = { user: true, watchlog: true, room: true, restart: true, cover: true, coverDetection: true, coverBlur: true }
const names = (query, context = everything) => searchSettings(query, context).map((setting) => setting.name)

test('every setting on a page is in the search index, and leads to that page', () => {
  const pages = {
    AccountSection: 'account', AppearanceSection: 'appearance', WatchlogSection: 'watchlog', StreamSection: 'stream', ConnectionNow: 'stream',
    ChatSection: 'chat', PeopleSection: 'people', SubtitleCoverSection: 'subtitles', ControlsSection: 'controls',
  }
  const dir = new URL('../src/components/settings/', import.meta.url)
  const onPages = []
  for (const file of readdirSync(dir).filter((name) => name.endsWith('.tsx'))) {
    const source = readFileSync(new URL(file, dir), 'utf8')
    for (const [, name] of source.matchAll(/(?:<(?:Section|SettingRow|ToggleRow) name|data-setting)="(\w+)"/g)) onPages.push(`${pages[file.slice(0, -4)]} ${name}`)
    if (pages[file.slice(0, -4)]) assert.doesNotMatch(source, /<ToggleRow (?!name=)/, `${file}: a setting the search does not find`)
  }
  assert.deepEqual(onPages.sort(), settingsIndex.map(({ page, name }) => `${page} ${name}`).sort())
  assert.equal(new Set(settingsIndex.map(({ name }) => name)).size, settingsIndex.length)
  assert.deepEqual([...new Set(settingsIndex.map(({ page }) => page))].sort(), settingsPages.flatMap(({ pages }) => pages.map(({ id }) => id)).sort())
})

test('settings are found by the words people use', () => {
  for (const [query, name] of [
    ['tcp', 'autoTcp'], ['packet loss', 'autoTcp'], ['lag', 'autoBuffer'], ['delay', 'streamBuffer'], ['font', 'chatScale'], ['dark mode', 'theme'],
    ['notification', 'messageSound'], ['avatar', 'profile'], ['hotkeys', 'shortcuts'], ['clipboard', 'askBeforePaste'], ['privacy', 'shareMuted'],
    ['gif', 'manualLoadMedia'], ['nickname', 'profile'], ['captions', 'subtitleCover'], ['COLOUR', 'accent'], ['thème', 'theme'],
  ]) assert.ok(names(query).includes(name), `${query} finds ${name}, got ${names(query)}`)
  assert.equal(names('stream buffer')[0], 'streamBuffer')
  assert.equal(names('text size')[0], 'chatScale')
  assert.equal(names('password')[0], 'password')
})

test('more words narrow the search; words that fit nothing do not empty it', () => {
  assert.ok(names('chat').length > names('chat width').length)
  assert.equal(names('chat width')[0], 'chatWidth')
  assert.ok(names('turn off the message sound please').includes('messageSound'))
  assert.deepEqual(names('zzzz'), [])
  assert.deepEqual(names('  '), [])
})

test('only what is there is found', () => {
  const nothing = Object.fromEntries(Object.keys(everything).map((key) => [key, false]))
  assert.deepEqual(names('password', nothing), [])
  assert.deepEqual(names('restart', nothing), [])
  assert.deepEqual(names('anilist', nothing), [])
  assert.ok(!names('blur', nothing).includes('subtitleCoverBlur'))
  assert.ok(names('subtitles', nothing).includes('subtitleCover'))
})
