// Room WebSocket protocol. Mirrors server/internal/hub/protocol.go; keep both
// in sync.

export interface Rights {
  admin: boolean
  trusted: boolean
  remote: boolean
  image: boolean
  upload: boolean
}

export type Access = 'public' | 'account' | 'verified' | 'invite'

export interface RoomSettings {
  name: string
  access: Access
  hidden: boolean
  remoteOwnership: boolean
  defaultRemote: boolean
  defaultImage: boolean
  defaultUpload: boolean
  screen: string // "1280x720@30"; "" = the room container's default
  stream: string // capture pipeline viewers watch, e.g. "b2500-s100-veryfast"; "" = neko's default
}

export interface User {
  key: string // identity key, "u:<id>" or "a:<anon id>"
  username: string // account name; "" for anonymous users
  nickname: string
  nameColor: string
  avatarUrl: string
  anonymous: boolean
  admin: boolean
  active: boolean
  muted: boolean // not listening to the stream
  paused: boolean // not listening because the stream is paused; implies muted
  listening: boolean // the sound without the picture; never with muted
  joinedAt: number
  watchlogOff: boolean // left the watchlog: not on it, for anyone
}

export interface ChatMessage {
  id: number // negative for whispers (not stored)
  author: string // identity key
  nickname: string
  nameColor: string
  avatarUrl?: string // available even when the author has left the room
  anonymous: boolean
  type: 'text' | 'image' | 'video' | 'whisper'
  body: string
  mediaUrl?: string
  edited: boolean
  deleted?: boolean // set locally on chat_deleted; history never contains deleted messages
  time: number // unix ms
}

export type KickReason = 'banned' | 'account' | 'verified' | 'invite' | 'kicked' | 'deleted' | 'not_found' | 'session' | 'room_changed'

export type DesktopState = 'online' | 'offline'

// The watchlog: the episode VLC or Firefox plays on the desktop, and the
// suggestion to mark one watched once it ended (server/internal/hub/watch.go).
export interface WatchPlaying {
  animeId: number // 0: the show was not recognised
  title: string
  titleEnglish?: string // "" if it has none
  episode: number
  linked: boolean // its name was linked to the show before; otherwise the show is AniList's guess
  // A web page's site nobody said is an anime site or not: the page is not
  // taken for a show's (animeId 0) until someone says it is one. Pages of
  // sites that are not are not sent.
  site?: string
}

// Where the episode playing stands for me.
export type WatchMark = 'auto' | 'yes' | 'no'
export interface WatchMine {
  seen: number // share of it I saw, 0 to 1
  at: number // from here on it is marked by itself
  length: number // seconds; 0: not known yet
  mark: WatchMark // what I said ahead
}

export interface WatchViewer {
  key: string // identity key
  nickname: string
  coverage: number // share of the episode they saw, 0 to 1
  checked: boolean // gets the episode on save
  answered: boolean // they said so themselves: they are not asked again
  earlier: number // episodes before this one they have not marked; they may have those marked too
  earlierToo: boolean // those are marked with their yes (watch_earlier)
}

export interface WatchProposal {
  id: number
  animeId: number // 0: no show; one must be picked before saving
  title: string
  titleEnglish?: string // "" if it has none
  coverUrl: string
  episodes: number | null
  episode: number
  file: string
  applyAt: number // unix ms it is saved by itself; 0 while there is no show or the episode is past its last
  viewers: WatchViewer[]
}

// What the room's browsing goes through, and what it can be switched to
// (server/internal/hub/vpn.go).
export interface RoomVpn {
  choice: string // a country, "mullvad:SE", or a city, "mullvad:SE/Gothenburg", where a server is picked; or a server's id; "" = no VPN
  state: 'connecting' | 'up' | 'down' | '' // '' without one
  server: VpnServer | null // the one the choice came to; null if there is none any more
  services: VpnService[]
}

export interface VpnService {
  id: string // "mullvad", "proton" or "other"
  servers: number
  countries: VpnCountry[]
  unsorted: VpnServer[] // servers whose country is not known
}

export interface VpnCountry {
  code: string // like "SE"
  servers: number
  cities: string[]
  name: string // its server's, if it has only one
  ping: number // ms, of the nearest measured; 0 = none was
  speed: number // bit/s, of the fastest measured; 0 = none was
}

// How the connection to the VPN's server in use does.
export interface VpnCheck {
  server: string // its id
  packets: number // sent in all
  lost: number[] // in each step that is over, of 40
  ping: number // ms; 0 before it is done
  done: boolean
}

export interface VpnServer {
  id: string
  service: string // as in VpnService
  name: string
  country: string // "" if unknown
  city: string // "" if unknown
  line: number // Gbit/s it is connected to the internet with; 0 = unknown
  ping: number // ms; 0 = not measured
  speed: number // bit/s; 0 = not measured
}

export type ServerMessage =
  | {
      type: 'welcome'
      clientId: string
      self: User
      rights: Rights
      settings: RoomSettings
      users: User[]
      history: ChatMessage[] // oldest first; replaces what we had
      remote: string | null
      restart: boolean
      desktop: DesktopState
      windowTitle: string // of the window in front on the desktop; "" if unknown
      playing?: WatchPlaying | null
      watch?: WatchProposal | null
      watchMine?: WatchMine | null
      vpn?: RoomVpn | null // null: there is none to switch to
    }
  | { type: 'neko'; token: string; path: string }
  | { type: 'neko_unavailable'; message: string }
  // The desktop went offline (after a few seconds without it) or came back.
  | { type: 'desktop'; state: DesktopState }
  | { type: 'user_joined' | 'user_updated'; user: User }
  | { type: 'user_left'; key: string }
  | { type: 'chat'; message: ChatMessage }
  | { type: 'chat_sent'; ref: number } // that chat_send is in the chat
  | { type: 'chat_edited'; id: number; body: string }
  | { type: 'chat_deleted'; id: number }
  | { type: 'typing'; key: string; typing: boolean }
  | { type: 'rights'; rights: Rights }
  | { type: 'room_settings'; settings: RoomSettings }
  | { type: 'remote'; holder: string | null }
  | { type: 'window_title'; title: string }
  | { type: 'playing'; playing: WatchPlaying | null }
  | { type: 'watch_mine'; mine: WatchMine | null }
  | { type: 'watch'; proposal: WatchProposal | null } // null: saved or dismissed
  // A small still of the desktop, answering preview; image "" when there is none.
  | { type: 'preview'; image: string; time?: number }
  | { type: 'restarting'; by: string }
  | { type: 'vpn'; vpn: RoomVpn | null }
  | { type: 'vpn_switched'; by: string; country: string; name: string } // by someone else; name: the server's, "" = any of the country's; both "": no VPN
  | { type: 'vpn_servers'; place: string; servers: VpnServer[] } // answers vpn_servers
  | { type: 'vpn_tested'; place: string } // answers vpn_test; what was measured came before it
  | ({ type: 'vpn_check' } & VpnCheck) // answers vpn_check, some times a second until it is done
  | { type: 'file_result'; action: 'delete' | 'play'; name: string; error: string } // error "" if it worked
  | { type: 'kicked'; reason: KickReason; bannedUntil?: number | null }
  | { type: 'error'; message: string; ref?: number } // ref: of the message that failed, if it had one

// ref: this tab's own number for a message, named in the error if it fails.
export type ClientMessage =
  | { type: 'chat_send'; body: string; ref: number }
  | { type: 'chat_edit'; id: number; body: string; ref: number }
  | { type: 'chat_delete'; id: number }
  | { type: 'typing'; typing: boolean }
  | { type: 'activity'; active: boolean }
  | { type: 'muted'; muted: boolean; paused: boolean; listening: boolean }
  | { type: 'watching'; watching: boolean } // for the watchlog: the stream runs here, with its picture and sound
  | { type: 'whisper'; to: string; body: string }
  | { type: 'remote_reset' }
  | { type: 'restart'; ref: number }
  | { type: 'vpn'; choice: string; ref: number } // switch the room to it, as in RoomVpn
  | { type: 'vpn_servers'; choice: string } // list a country's servers
  | { type: 'vpn_test'; choice: string; ref: number } // ping the servers of a country, a city or a service, "mullvad:"
  | { type: 'vpn_check'; ref: number } // count the packets the VPN in use loses
  | { type: 'neko_token' }
  | { type: 'preview' } // a still of the desktop, for the chat view while paused
  | { type: 'file_delete' | 'file_play'; name: string; ref: number } // a file in the desktop's Downloads
  | { type: 'watch_mark'; mark: WatchMark } // whether the episode playing is marked for me when it ends
  | { type: 'watch_answer'; id: number; checked: boolean } // whether I watched it
  | { type: 'watch_earlier'; id: number; earlier: boolean } // mark the earlier episodes I have not marked too, with my yes
  | { type: 'watch_episode'; id: number; episode: number }
  | { type: 'watch_anime'; id: number; animeId: number } // AniList id
  | { type: 'watch_link'; animeId: number } // the show of what plays, remembered for its name
  | { type: 'watch_site'; checked: boolean } // whether the site of the page that plays is an anime site
  | { type: 'watch_open'; animeId: number; episode: number } // opens the episode in the desktop's Firefox, at the show's address
