package hub

import (
	"cozycast/internal/rights"
	"cozycast/internal/store"
	"cozycast/internal/vpn"
)

// Room WebSocket protocol. Every message is a JSON object with a "type".
// Mirrored in web/src/room/protocol.ts; keep both in sync.

// ---- server -> browser ----------------------------------------------------

// User is a person in the room as everyone else sees them.
type User struct {
	Key       string `json:"key"`      // identity key, "u:<id>" or "a:<anon id>"
	Username  string `json:"username"` // account name; "" for anonymous users
	Nickname  string `json:"nickname"`
	NameColor string `json:"nameColor"`
	AvatarURL string `json:"avatarUrl"`
	Anonymous bool   `json:"anonymous"`
	Admin     bool   `json:"admin"`
	Active    bool   `json:"active"`    // tab visible
	Muted     bool   `json:"muted"`     // not listening to the stream
	Paused    bool   `json:"paused"`    // not listening because the stream is paused; implies Muted
	Listening bool   `json:"listening"` // the sound without the picture; never with Muted
	JoinedAt  int64  `json:"joinedAt"`
	// The account left the watchlog: it is not on it, for anyone.
	WatchlogOff bool `json:"watchlogOff"`
}

// ChatMessage is a chat line as sent to browsers.
type ChatMessage struct {
	ID        int64  `json:"id"`
	Author    string `json:"author"` // identity key
	Nickname  string `json:"nickname"`
	NameColor string `json:"nameColor"`
	AvatarURL string `json:"avatarUrl"`
	Anonymous bool   `json:"anonymous"`
	Type      string `json:"type"` // text | image | video | whisper
	Body      string `json:"body"`
	MediaURL  string `json:"mediaUrl,omitempty"`
	Edited    bool   `json:"edited"`
	Time      int64  `json:"time"` // unix ms
}

type welcomeMsg struct {
	Type     string             `json:"type"` // "welcome"
	ClientID string             `json:"clientId"`
	Self     User               `json:"self"`
	Rights   rights.Rights      `json:"rights"`
	Settings store.RoomSettings `json:"settings"`
	Users    []User             `json:"users"`
	History  []ChatMessage      `json:"history"` // oldest first; replaces what the browser had
	Remote   *string            `json:"remote"`  // identity key of the remote holder
	Restart  bool               `json:"restart"` // the room can be restarted (admins, trusted)
	Desktop  string             `json:"desktop"` // "online" | "offline"
	// Title of the window in front on the desktop; "" if unknown.
	WindowTitle string `json:"windowTitle"`
	// The watchlog's episode playing and its open suggestion; nil if none
	// (or the watchlog is off).
	Playing *WatchPlaying  `json:"playing"`
	Watch   *WatchProposal `json:"watch"`
	Mine    *WatchMine     `json:"watchMine"`
	VPN     *RoomVPN       `json:"vpn"` // nil if there is none to switch to
}

// RoomVPN is what the room's browsing goes through, and what it can be
// switched to (vpn.go).
type RoomVPN struct {
	Choice   string          `json:"choice"`   // a country, "mullvad:SE", or a city, "mullvad:SE/Gothenburg", where a server is picked; or a server's id; "" = no VPN
	State    vpn.State       `json:"state"`    // "connecting" | "up" | "down"; "" without one
	Server   *vpn.ServerInfo `json:"server"`   // the one the choice came to; nil if there is none any more
	Services []vpn.Service   `json:"services"` // their servers: vpn_servers
}

type vpnMsg struct {
	Type string   `json:"type"` // "vpn"
	VPN  *RoomVPN `json:"vpn"`
}

// vpnSwitchedMsg tells the others that someone switched the room's VPN.
type vpnSwitchedMsg struct {
	Type    string `json:"type"`    // "vpn_switched"
	By      string `json:"by"`      // nickname
	Country string `json:"country"` // "" if unknown, or no VPN
	Name    string `json:"name"`    // the server's; "" = the country's best, or no VPN
}

// vpnServersMsg answers a tab's vpn_servers.
type vpnServersMsg struct {
	Type    string           `json:"type"` // "vpn_servers"
	Place   string           `json:"place"`
	Servers []vpn.ServerInfo `json:"servers"`
}

// vpnTestedMsg answers a tab's vpn_test, after the vpn and vpn_servers
// messages with what was measured.
type vpnTestedMsg struct {
	Type  string `json:"type"` // "vpn_tested"
	Place string `json:"place"`
}

// vpnCheckMsg answers a tab's vpn_check, some times a second until it is done.
type vpnCheckMsg struct {
	Type   string `json:"type"`   // "vpn_check"
	Server string `json:"server"` // the id of the one that is checked
	vpn.Check
}

// WatchPlaying is the episode VLC plays on the desktop (watch.go).
type WatchPlaying struct {
	AnimeID int64  `json:"animeId"` // 0 = show not recognised
	Title   string `json:"title"`
	// TitleEnglish is "" if the show has none, or was not recognised.
	TitleEnglish string `json:"titleEnglish"`
	Episode      int    `json:"episode"`
	// Linked: the name was linked to the show before, by hand or by a saved
	// suggestion. Otherwise the show is AniList's match, which may be wrong.
	Linked bool `json:"linked"`
	// Site is the site of a web page nobody said is an anime site or not:
	// the page is not matched to a show (AnimeID 0) until someone says it
	// is (watch_site). Pages of sites that are not are not sent at all.
	Site string `json:"site,omitempty"`
}

// WatchProposal suggests marking an episode watched for the ticked viewers.
type WatchProposal struct {
	ID           int64         `json:"id"`
	AnimeID      int64         `json:"animeId"` // 0 = no show: one must be picked
	Title        string        `json:"title"`
	TitleEnglish string        `json:"titleEnglish"` // "" if it has none
	CoverURL     string        `json:"coverUrl"`
	Episodes     *int          `json:"episodes"`
	Episode      int           `json:"episode"`
	File         string        `json:"file"`
	ApplyAt      int64         `json:"applyAt"` // unix ms it is saved by itself; 0 = not without a show, or past its last episode
	Viewers      []WatchViewer `json:"viewers"`
}

type WatchViewer struct {
	Key      string  `json:"key"`
	Nickname string  `json:"nickname"`
	Coverage float64 `json:"coverage"` // share of the episode seen, 0 to 1
	Checked  bool    `json:"checked"`
	Answered bool    `json:"answered"` // they said themselves whether they watched it
	// Earlier is how many of the episodes before this one they have not
	// marked: they may say they saw those too.
	Earlier int `json:"earlier"`
	// EarlierToo: they asked for those to be marked too, with their yes
	// (watch_earlier). Nothing is marked by it alone.
	EarlierToo bool `json:"earlierToo"`
}

// WatchMine is where the episode playing stands for one person: what they
// saw of it, and whether it will be marked for them.
type WatchMine struct {
	Seen   float64 `json:"seen"`   // 0 to 1
	At     float64 `json:"at"`     // from here on it is marked by itself
	Length int     `json:"length"` // seconds; 0 = not known yet
	Mark   string  `json:"mark"`   // "auto", or what they said ahead: "yes" or "no"
}

type watchMineMsg struct {
	Type string     `json:"type"` // "watch_mine"
	Mine *WatchMine `json:"mine"`
}

type playingMsg struct {
	Type    string        `json:"type"` // "playing"
	Playing *WatchPlaying `json:"playing"`
}

type watchMsg struct {
	Type     string         `json:"type"`     // "watch"
	Proposal *WatchProposal `json:"proposal"` // nil = saved or dismissed
}

// desktopMsg says the room's desktop went offline or came back. Offline tabs
// wait for "online" instead of asking for neko tokens.
type desktopMsg struct {
	Type  string `json:"type"`  // "desktop"
	State string `json:"state"` // "online" | "offline"
}

type windowTitleMsg struct {
	Type  string `json:"type"` // "window_title"
	Title string `json:"title"`
}

type nekoMsg struct {
	Type  string `json:"type"` // "neko"
	Token string `json:"token"`
	Path  string `json:"path"`
}

// Answer to preview, sent only to the tab that asked.
type previewMsg struct {
	Type  string `json:"type"`           // "preview"
	Image string `json:"image"`          // JPEG data URL; "" if unavailable
	Time  int64  `json:"time,omitempty"` // capture time, unix ms
}

type nekoUnavailableMsg struct {
	Type    string `json:"type"` // "neko_unavailable"
	Message string `json:"message"`
}

type userMsg struct {
	Type string `json:"type"` // "user_joined" | "user_updated"
	User User   `json:"user"`
}

type userLeftMsg struct {
	Type string `json:"type"` // "user_left"
	Key  string `json:"key"`
}

type chatMsg struct {
	Type    string      `json:"type"` // "chat"
	Message ChatMessage `json:"message"`
}

// chatSentMsg tells the tab that its chat_send with that ref is in the chat.
type chatSentMsg struct {
	Type string `json:"type"` // "chat_sent"
	Ref  int64  `json:"ref"`
}

type chatEditedMsg struct {
	Type string `json:"type"` // "chat_edited"
	ID   int64  `json:"id"`
	Body string `json:"body"`
}

type chatDeletedMsg struct {
	Type string `json:"type"` // "chat_deleted"
	ID   int64  `json:"id"`
}

type typingMsg struct {
	Type   string `json:"type"` // "typing"
	Key    string `json:"key"`
	Typing bool   `json:"typing"`
}

type rightsMsg struct {
	Type   string        `json:"type"` // "rights"
	Rights rights.Rights `json:"rights"`
}

type settingsMsg struct {
	Type     string             `json:"type"` // "room_settings"
	Settings store.RoomSettings `json:"settings"`
}

type remoteMsg struct {
	Type   string  `json:"type"`   // "remote"
	Holder *string `json:"holder"` // identity key, nil = nobody
}

// Answer to file_delete and file_play, to the tab that asked.
type fileResultMsg struct {
	Type   string `json:"type"`   // "file_result"
	Action string `json:"action"` // "delete" | "play"
	Name   string `json:"name"`
	Error  string `json:"error"` // "" if it worked
}

// The room's desktop is restarting; streams come back by themselves.
type restartingMsg struct {
	Type string `json:"type"` // "restarting"
	By   string `json:"by"`   // nickname of who restarted it
}

// Sent right before the server closes the socket on purpose.
type kickedMsg struct {
	Type        string `json:"type"`   // "kicked"
	Reason      string `json:"reason"` // "banned" | "account" | "verified" | "invite" | "kicked" | "deleted" | "not_found" | "session" | "room_changed"
	BannedUntil *int64 `json:"bannedUntil,omitempty"`
}

type errorMsg struct {
	Type    string `json:"type"` // "error"
	Message string `json:"message"`
	Ref     int64  `json:"ref,omitempty"` // of the message that failed
}

// ---- browser -> server ----------------------------------------------------

// ClientMsg is any message a browser may send. Fields not used by a type are
// ignored.
type ClientMsg struct {
	Type      string `json:"type"`
	Body      string `json:"body"`      // chat_send, chat_edit, whisper
	Ref       int64  `json:"ref"`       // the tab's own number for any message, named in the answer (chat_sent, error); 0 = none wanted
	ID        int64  `json:"id"`        // chat_edit, chat_delete, watch_*: the suggestion
	Choice    string `json:"choice"`    // vpn: as in RoomVPN; vpn_servers: a country; vpn_test: a country, a city or a whole service, "mullvad:"
	Typing    bool   `json:"typing"`    // typing
	Active    bool   `json:"active"`    // activity
	Muted     bool   `json:"muted"`     // muted
	Paused    bool   `json:"paused"`    // muted: because the stream is paused
	Listening bool   `json:"listening"` // muted: the sound without the picture (unmuted only)
	Watching  bool   `json:"watching"`  // watching: the stream runs in this tab, with its picture
	To        string `json:"to"`        // whisper: identity key
	Name      string `json:"name"`      // file_delete, file_play: a file in the desktop's Downloads
	Checked   bool   `json:"checked"`   // watch_answer; watch_site: it is an anime site
	Mark      string `json:"mark"`      // watch_mark: "auto", "yes" or "no"
	Earlier   bool   `json:"earlier"`   // watch_earlier: mark the earlier episodes not marked too, with yes
	Episode   int    `json:"episode"`   // watch_episode, watch_open
	AnimeID   int64  `json:"animeId"`   // watch_anime, watch_link, watch_open: AniList id
}
