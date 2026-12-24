import type { SettingsSection } from '../../app/state'
import type { IconName } from '../ui/Icon'

export interface SettingsPage {
  id: SettingsSection
  label: string
  icon: IconName
}
// The pages of the settings window, in the order of its navigation.
export const settingsPages: { label: string; pages: SettingsPage[] }[] = [
  { label: 'General', pages: [
    { id: 'account', label: 'My account', icon: 'user' },
    { id: 'appearance', label: 'Appearance', icon: 'palette' },
    { id: 'watchlog', label: 'Watchlog', icon: 'film' },
  ] },
  { label: 'In a room', pages: [
    { id: 'stream', label: 'Stream', icon: 'monitor' },
    { id: 'chat', label: 'Chat', icon: 'message' },
    { id: 'people', label: 'People', icon: 'users' },
    { id: 'subtitles', label: 'Subtitle cover', icon: 'text' },
    { id: 'controls', label: 'Controls', icon: 'keyboard' },
  ] },
]

// What is there to find depends on who looks, and where.
export interface SearchContext {
  user: boolean // logged in
  watchlog: boolean // the server keeps one
  room: boolean // the window was opened in a room
  restart: boolean // which the user may restart
  cover: boolean // the subtitle cover is on, and with it its options
  coverDetection: boolean
  coverBlur: boolean
}

export interface Setting {
  name: string // data-setting on the page: what the search leads to
  page: SettingsSection
  title: string
  tags: string // other words people look for it with
  when?: (context: SearchContext) => boolean
}

export const settingsIndex: Setting[] = [
  { name: 'profile', page: 'account', title: 'Profile', tags: 'nickname username display name colour color avatar profile picture photo image pfp icon', when: (c) => c.user },
  { name: 'password', page: 'account', title: 'Password', tags: 'change password security login sign in credentials', when: (c) => c.user },

  { name: 'theme', page: 'appearance', title: 'Theme', tags: 'dark mode light mode night black midnight graphite onyx colours colors design skin' },
  { name: 'deviceTheme', page: 'appearance', title: 'Same theme as device', tags: 'system automatic auto dark mode light mode night day phone computer' },
  { name: 'accent', page: 'appearance', title: 'Accent colour', tags: 'color highlight buttons orange blurple blue teal green pink red' },
  { name: 'titleNameInFront', page: 'appearance', title: 'CozyCast first in the tab title', tags: 'browser tab name window title order' },

  { name: 'englishTitles', page: 'watchlog', title: 'Titles of shows', tags: 'anime english original japanese romaji names language', when: (c) => c.watchlog },
  { name: 'takePart', page: 'watchlog', title: 'Take part in the watchlog', tags: 'anime tracking track history privacy watched episodes anilist opt out disable', when: (c) => c.watchlog && c.user },

  { name: 'audioOnly', page: 'stream', title: 'Sound only', tags: 'audio only music listen no picture no video data usage bandwidth traffic save slow connection mobile' },
  { name: 'connectionNow', page: 'stream', title: 'Connection right now', tags: 'network status quality packet loss udp tcp ping undo', when: (c) => c.room },
  { name: 'autoTcp', page: 'stream', title: 'Switch to TCP when data gets lost', tags: 'automatic network packet loss dropped packets udp connection wifi wlan crackling sound broken picture artifacts reconnect opt out' },
  { name: 'autoBuffer', page: 'stream', title: 'Buffer more when the stream stutters', tags: 'automatic network buffering stutter lag jitter freeze freezing hang choppy opt out' },
  { name: 'streamBuffer', page: 'stream', title: 'Stream buffer', tags: 'buffering delay latency lag jitter stutter smooth seconds behind live sync playback' },
  { name: 'tcpOnly', page: 'stream', title: 'Always connect over TCP', tags: 'network packet loss dropped packets udp connection firewall vpn wifi wlan crackling force' },
  { name: 'chatViewOnPause', page: 'stream', title: "Chat takes the stream's place", tags: 'pause paused chat view big wide chat stop' },
  { name: 'streamPreview', page: 'stream', title: 'Preview of the desktop', tags: 'pause paused thumbnail picture still screenshot corner interval seconds' },
  { name: 'restart', page: 'stream', title: 'Restart the room', tags: 'reset reboot desktop browser stuck frozen crashed', when: (c) => c.restart },

  { name: 'chatStyle', page: 'chat', title: 'Message display', tags: 'chat style look layout classic modern compact bubbles density' },
  { name: 'chatAvatars', page: 'chat', title: 'Profile pictures in chat', tags: 'avatar avatars icons pfp names only photos' },
  { name: 'chatScale', page: 'chat', title: 'Text size', tags: 'font size bigger larger smaller zoom scale letters readable accessibility' },
  { name: 'chatWidth', page: 'chat', title: 'Chat width', tags: 'size wide narrow sidebar column' },
  { name: 'showLeaveJoinMsg', page: 'chat', title: 'Join and leave messages', tags: 'joined left enter exit people notices system messages' },
  { name: 'manualLoadMedia', page: 'chat', title: 'Load pictures and videos on click', tags: 'images gif gifs media autoload autoplay data usage slow connection hide' },
  { name: 'chatMediaHeight', page: 'chat', title: 'Picture height', tags: 'images gif media size big small tall full size' },
  { name: 'messageSound', page: 'chat', title: 'Message sound', tags: 'notification notifications ping alert beep noise audio mute silent mention mentions' },
  { name: 'transparentChat', page: 'chat', title: 'See-through chat in fullscreen', tags: 'transparent overlay opacity fade full screen' },

  { name: 'userlistOnLeft', page: 'people', title: 'User list position', tags: 'users viewers left below bottom side strip' },
  { name: 'showUsernames', page: 'people', title: 'Show names', tags: 'nickname nicknames usernames user list labels' },
  { name: 'outlineNames', page: 'people', title: 'Outline names over the stream', tags: 'fullscreen readable shadow border text contrast' },
  { name: 'smallPfp', page: 'people', title: 'Small profile pictures', tags: 'avatar avatars size user list icons pfp space' },
  { name: 'showMuted', page: 'people', title: 'See who is muted, paused or listening', tags: 'icon icons status others sound off' },
  { name: 'shareMuted', page: 'people', title: 'Show others when I am muted, paused or listening', tags: 'privacy hide status share icon sound off' },

  { name: 'subtitleCover', page: 'subtitles', title: 'Subtitle cover button', tags: 'hide subtitles subs captions block box language learning' },
  { name: 'subtitleCoverDetection', page: 'subtitles', title: 'Subtitle detection', tags: 'detect automatic region presence experimental always cover subs captions', when: (c) => c.cover },
  { name: 'subtitleCoverDetectionInterval', page: 'subtitles', title: 'Detection interval', tags: 'subtitles speed milliseconds cpu performance', when: (c) => c.cover && c.coverDetection },
  { name: 'subtitleCoverTwoBoxes', page: 'subtitles', title: 'Two cover boxes', tags: 'subtitles second box top bottom', when: (c) => c.cover },
  { name: 'subtitleCoverStyle', page: 'subtitles', title: 'Cover look', tags: 'subtitles blur black style', when: (c) => c.cover },
  { name: 'subtitleCoverBlur', page: 'subtitles', title: 'Blur strength', tags: 'subtitles cover blurry', when: (c) => c.cover && c.coverBlur },
  { name: 'subtitleCoverFeather', page: 'subtitles', title: 'Feather edges', tags: 'subtitles cover soft fade border', when: (c) => c.cover && c.coverBlur },

  { name: 'askBeforePaste', page: 'controls', title: 'Ask before pasting into the desktop', tags: 'clipboard copy paste ctrl v confirm confirmation remote' },
  { name: 'shortcuts', page: 'controls', title: 'Keyboard shortcuts', tags: 'hotkeys keys keyboard keybinds bindings fullscreen mute unmute pause play volume chat user list' },
]

const words = (text: string) => text.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').split(/[^\p{L}\p{N}]+/u).filter(Boolean)
// Say nothing about which setting is meant, next to words that do.
const fillers = new Set(words('a an and the to of for in on off is my i me how do can turn set setting settings option change enable disable please'))
const pageLabels = new Map(settingsPages.flatMap(({ pages }) => pages.map((page) => [page.id, page.label])))
export const pageLabel = (page: SettingsSection) => pageLabels.get(page) ?? ''

// How well a word fits: in the title or among the tags, and in the page's
// name on top; at the start of a word before its middle. 0: not at all.
function fit(word: string, { title, tags, page }: Setting): number {
  const within = (text: string, start: number, middle: number) => {
    const list = words(text)
    return list.some((other) => other.startsWith(word)) ? start : word.length > 2 && list.some((other) => other.includes(word)) ? middle : 0
  }
  return (within(title, 6, 4) || within(tags, 3, 1)) + within(pageLabel(page), 2, 1)
}

// The settings that fit the query, best first: those every word fits, or
// else as many words as possible ("turn off the sound" finds the sound).
export function searchSettings(query: string, context: SearchContext): Setting[] {
  const typed = words(query), telling = typed.filter((word) => !fillers.has(word))
  const wanted = telling.length ? telling : typed
  if (!wanted.length) return []
  const found = settingsIndex
    .filter((setting) => !setting.when || setting.when(context))
    .map((setting) => {
      const fits = wanted.map((word) => fit(word, setting)).filter(Boolean)
      const phrase = words(setting.title).join(' ').includes(wanted.join(' ')) ? 5 : 0
      return { setting, words: fits.length, score: fits.reduce((sum, value) => sum + value, phrase) }
    })
  const most = Math.max(...found.map(({ words }) => words))
  return found
    .filter(({ words }) => words > 0 && words === most)
    .sort((a, b) => b.score - a.score)
    .map(({ setting }) => setting)
}
