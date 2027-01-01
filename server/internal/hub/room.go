package hub

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"cozycast/internal/auth"
	"cozycast/internal/diag"
	"cozycast/internal/neko"
	"cozycast/internal/ratelimit"
	"cozycast/internal/rights"
	"cozycast/internal/store"
)

var (
	ErrNotPresent         = errors.New("hub: user is not in the room")
	ErrNotAllowed         = errors.New("hub: not allowed")
	ErrRateLimited        = errors.New("hub: sending too fast")
	ErrNoContainerControl = errors.New("hub: container control disabled")
)

// DeniedError is returned by Join when the identity may not enter.
type DeniedError struct{ Denial rights.Denial }

func (e *DeniedError) Error() string { return "hub: join denied: " + e.Denial.Reason }

type Room struct {
	Source string // immutable runtime source
	Name   string

	removed       context.Context
	removeCancel  context.CancelFunc
	hub           *Hub
	neko          *neko.Client
	log           *slog.Logger
	done          chan struct{} // all background work has ended
	cancel        context.CancelFunc
	ready         chan struct{} // closed once neko is up and cleaned
	defaultScreen string

	inbound  *ratelimit.Limiter // per person: every message type
	chatUser *ratelimit.Limiter // per person: new chat messages
	chatAnon *ratelimit.Limiter
	// Anonymous people together, per IP: a new cookie makes someone a new
	// person. Wide enough for a few behind one address.
	inboundIP   *ratelimit.Limiter
	chatIP      *ratelimit.Limiter
	whisperID   atomic.Int64
	restart     func(ctx context.Context) error // nil = container control disabled
	start, stop func(ctx context.Context) error
	running     func(ctx context.Context) (bool, error)

	// chatMu orders writes to the room's chat: each is stored and then
	// broadcast before the next, and Join reads the history between them.
	// The database is written under chatMu, not mu, which every message
	// and join needs: a busy database delays the chat, not the room.
	// Taken before mu, never while holding it.
	chatMu diag.Mutex

	// refreshMu lets one change of accounts, permissions or settings at a
	// time be read and applied: an older read never lands on a newer one.
	// Taken before mu, never while holding it.
	refreshMu sync.Mutex

	// nekoSettingsMu is held from reading the settings neko enforces until
	// neko has them, so that neko ends with the newest. Taken before mu,
	// never while holding it.
	nekoSettingsMu sync.Mutex

	mu       diag.Mutex
	settings store.RoomSettings
	// accessGen counts what may have taken someone's access (a ban, an
	// ended session, changed rights), after it is in the database. A join
	// that read the database before the latest one reads it again.
	accessGen uint64
	members   map[string]*member // by identity key
	clients   map[string]*Client // by client id
	tokens    map[string]*Client // by the neko session token issued to the tab
	hostID    string             // neko session id (= client id) holding the remote
	// Who holds the remote once neko has handled the request or release
	// last passed on to it ("" = nobody); counts until neko reports that,
	// or claimUntil. See NekoControl.
	claim      string
	claimUntil time.Time

	lastRestart time.Time // for the trusted-user cooldown
	streams     []string  // capture pipelines neko offers, the default first

	titleURL string // set before run
	title    string // of the window in front on the desktop

	// The room container's memory (memory.go); memoryURL is set before run.
	memoryURL string
	memory    memoryGauge

	// vpnSent is what the tabs were last told of the room's VPN (vpn.go);
	// proxied is set before run.
	proxied   bool
	vpnSent   *RoomVPN
	vpnSwitch *ratelimit.Limiter // the room's: each switch ends all its connections
	vpnTest   *ratelimit.Limiter // the room's
	vpnCheck  *ratelimit.Limiter // the room's

	playURL, playToken string // the desktop's helper that plays files; set before run
	openURL            string // the same helper, to open a page in Firefox
	zoneURL            string // and to set the time zone websites see (zone.go)
	zoneDue            chan struct{}

	// The watchlog (watch.go). statusURL asks the play helper what VLC
	// plays; set before run. watch is the episode playing, proposal the
	// open suggestion to mark one watched.
	statusURL   string
	watch       *watching
	refused     refusal // who said no to the episode that ended last
	watchMisses int     // only the polling goroutine uses it
	proposal    *proposal
	proposalSeq int64
	showLimit   *ratelimit.Limiter // per person: shows picked, which may ask AniList

	// The desktop's helper that pauses its programs (hibernate.go); set
	// before run. sleep is one of the sleep constants; idleGen cancels a
	// pending hibernation when the room empties again.
	hibernateURL string
	sleep        int
	idleGen      int
	sleepMu      sync.Mutex // serializes pausing and continuing; not held with mu
	freezeFailed bool       // the last time; guarded by sleepMu

	// The desktop as tabs were told: offline once neko has been gone for
	// offlineGrace. offlineSince is when it was lost (or the room started);
	// offlineGen cancels a pending announcement.
	offline      bool
	offlineSince time.Time
	offlineGen   int
	// Not nil while neko is gone and the tabs have not been told; closed
	// when it is back or they are told. Token requests wait for it.
	lost chan struct{}

	preview       *previewShot    // shared cached still; guarded by mu
	previewFlight *previewRequest // at most one capture in flight
}

// member is one person in the room, with all their tabs.
type member struct {
	key       string
	user      *store.User // nil for anonymous
	anonID    string
	anonColor string // name colour while they are here; "" with an account
	perm      store.Permission
	grant     *rights.Grant // from a temporary access invite
	given     rights.Grant  // by an admin to an anonymous person; gone when they leave
	rights    rights.Rights
	joinedAt  int64 // unix ms
	clients   map[string]*Client
}

// Client is one browser tab.
type Client struct {
	ID   string
	send func(any) // must not block
	kill func()    // closes the connection; Leave follows

	sessionHash []byte
	ip          string
	joinedAt    time.Time

	// guarded by Room.mu
	m         *member
	active    bool
	muted     bool
	paused    bool
	listening bool      // sound without the picture; never while muted
	watching  bool      // the stream runs in this tab, with its picture; for the watchlog, told to nobody
	typing    time.Time // last typing broadcast, for throttling

	nekoToken   string                 // the tab's current neko session token
	tokenBusy   bool                   // a request for a new one is being answered
	previewBusy bool                   // a preview request is being answered
	nekoConns   map[*NekoConn]struct{} // its proxied connections to neko

	nekoMu       sync.Mutex // serializes neko member creation, updates and deletion
	nekoPassword string
	gone         bool // left or kicked: no more neko members for this tab
}

func newRoom(h *Hub, name string, nc *neko.Client) *Room {
	removed, removeCancel := context.WithCancel(context.Background())
	return &Room{
		removed:      removed,
		removeCancel: removeCancel,
		Name:         name,
		hub:          h,
		neko:         nc,
		log:          slog.With("room", name),
		ready:        make(chan struct{}),
		done:         make(chan struct{}),
		zoneDue:      make(chan struct{}, 1),
		inbound:      ratelimit.New(40, 200*time.Millisecond),
		chatUser:     ratelimit.New(10, 500*time.Millisecond),
		chatAnon:     ratelimit.New(5, time.Second),
		inboundIP:    ratelimit.New(160, 50*time.Millisecond),
		chatIP:       ratelimit.New(20, 250*time.Millisecond),
		showLimit:    ratelimit.New(5, 3*time.Second),
		vpnSwitch:    ratelimit.New(5, 3*time.Second),
		vpnTest:      ratelimit.New(5, 3*time.Second),
		vpnCheck:     ratelimit.New(3, 20*time.Second),
		settings:     store.RoomSettings{Name: name, Access: "public"},
		members:      make(map[string]*member),
		clients:      make(map[string]*Client),
		tokens:       make(map[string]*Client),
	}
}

func (r *Room) Neko() *neko.Client { return r.neko }

func (r *Room) StartContainer(ctx context.Context) error {
	if r.start == nil {
		return ErrNoContainerControl
	}
	return r.start(ctx)
}

func (r *Room) StopContainer(ctx context.Context) error {
	if r.stop == nil {
		return ErrNoContainerControl
	}
	return r.stop(ctx)
}

func (r *Room) ContainerRunning(ctx context.Context) (bool, error) {
	if r.running == nil {
		return false, ErrNoContainerControl
	}
	return r.running(ctx)
}

// UserCount is the number of people (not tabs) in the room.
func (r *Room) UserCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.members)
}

// run prepares neko and follows the remote until ctx ends.
func (r *Room) run(ctx context.Context) {
	r.desktopLost()
	for {
		if r.neko.Healthy(ctx) {
			err := r.prepareNeko(ctx)
			if err == nil {
				break
			}
			r.log.Warn("prepare neko", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	close(r.ready)
	r.log.Info("neko ready")
	var work sync.WaitGroup
	defer work.Wait()
	work.Add(1)
	go func() { defer work.Done(); r.watchMembers(ctx) }()
	if r.titleURL != "" {
		work.Add(1)
		go func() { defer work.Done(); r.watchTitle(ctx) }()
	}
	if r.memoryURL != "" {
		work.Add(1)
		go func() { defer work.Done(); r.watchMemory(ctx) }()
	}
	if r.statusURL != "" {
		work.Add(1)
		go func() { defer work.Done(); r.watchPlayback(ctx) }()
	}
	if r.zoneURL != "" && r.proxied && r.hub.VPNs != nil {
		work.Go(func() { r.watchZone(ctx) })
	}
	r.neko.WatchHost(ctx, func(init neko.Init) {
		r.mu.Lock()
		stream := r.streamLocked()
		r.streams = init.Videos
		// Tabs that joined before neko reported its streams may have been
		// told about a stream it does not offer.
		r.broadcastLocked(settingsMsg{Type: "room_settings", Settings: r.publicSettingsLocked()}, nil)
		r.pinStreamLocked(stream)
		r.mu.Unlock()
		r.desktopFound()
		r.reapplyNekoSettings(ctx)
		// Rights that changed while neko was gone.
		work.Go(func() { r.checkMembers(ctx) })
		r.settleSleep()
		r.zoneSoon()
	}, r.desktopLost, r.setHost)
}

// offlineGrace is how long neko may be gone before tabs are told the
// desktop is offline, so that short drops stay silent. A variable for tests.
var offlineGrace = 5 * time.Second

// desktopLost tells the tabs the desktop is offline unless neko is back
// within offlineGrace.
func (r *Room) desktopLost() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.preview = nil
	if !r.offline {
		r.offlineSince = time.Now()
		if r.lost == nil {
			r.lost = make(chan struct{})
		}
	}
	r.offlineGen++
	gen := r.offlineGen
	time.AfterFunc(offlineGrace, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if gen != r.offlineGen || r.offline {
			return
		}
		r.offline = true
		r.settledLocked()
		r.log.Warn("desktop offline")
		r.broadcastLocked(desktopMsg{Type: "desktop", State: "offline"}, nil)
	})
}

// desktopFound tells the tabs the desktop is back, if they heard it was gone.
func (r *Room) desktopFound() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.offlineGen++
	r.settledLocked()
	if !r.offline {
		return
	}
	r.offline = false
	r.log.Info("desktop online")
	r.broadcastLocked(desktopMsg{Type: "desktop", State: "online"}, nil)
}

// settledLocked lets the token requests go on that waited to hear whether
// neko is back or offline.
func (r *Room) settledLocked() {
	if r.lost != nil {
		close(r.lost)
		r.lost = nil
	}
}

// OfflineSince is when the desktop went away, if tabs were told it is
// offline; zero otherwise.
func (r *Room) OfflineSince() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.offline {
		return time.Time{}
	}
	return r.offlineSince
}

func (r *Room) desktopStateLocked() string {
	if r.offline {
		return "offline"
	}
	return "online"
}

// titleInterval is how often the desktop is asked which window is in front.
const (
	titleInterval = 2 * time.Second
	maxTitleRunes = 200
)

// watchTitle keeps the room's viewers told which window is in front on the
// desktop; their browser tab is named after it.
func (r *Room) watchTitle(ctx context.Context) {
	t := time.NewTicker(titleInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.checkTitle(ctx)
		}
	}
}

// checkTitle asks the desktop for its window title, if anyone is there to
// see it, and broadcasts a change. A desktop that does not answer (it is
// restarting, or has no helper) has no title.
func (r *Room) checkTitle(ctx context.Context) {
	r.mu.Lock()
	watched := len(r.clients) > 0
	r.mu.Unlock()
	if !watched {
		return
	}
	title := fetchTitle(ctx, r.neko.Transport(), r.titleURL)
	r.mu.Lock()
	defer r.mu.Unlock()
	if title != r.title {
		r.title = title
		r.broadcastLocked(windowTitleMsg{Type: "window_title", Title: title}, nil)
	}
}

func fetchTitle(ctx context.Context, transport http.RoundTripper, url string) string {
	status, body, err := askHelper(ctx, transport, http.MethodGet, url, "", titleInterval)
	if err != nil || status != http.StatusOK {
		return ""
	}
	return cleanTitle(string(body))
}

// cleanTitle makes a window title fit to show: it is whatever the person
// holding the remote named a window. One line of printable text, not long.
func cleanTitle(s string) string {
	s = strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || c == utf8.RuneError {
			return ' '
		}
		return c
	}, strings.ToValidUTF8(s, ""))
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > maxTitleRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxTitleRunes-1])) + "…"
	}
	return s
}

// memberCheckInterval is how often neko's members are compared with the
// tabs in the room.
const memberCheckInterval = 30 * time.Second

func (r *Room) watchMembers(ctx context.Context) {
	t := time.NewTicker(memberCheckInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			r.checkMembers(ctx)
		}
	}
}

// checkMembers makes neko's members match the tabs in the room: members
// that belong to no tab are deleted, and profiles that differ from the
// tab's rights are set again. Both happen when a call to neko failed
// earlier, and when someone used neko's admin token (which the room's
// desktop user can read) to add a member or raise their own rights.
func (r *Room) checkMembers(ctx context.Context) {
	members, err := r.neko.ListMembers(ctx)
	if err != nil {
		return // neko is down or restarting; run notices and logs that
	}
	for _, m := range members {
		if m.ID == neko.ObserverID || m.ID == neko.RelayID {
			continue
		}
		r.mu.Lock()
		c := r.clients[m.ID]
		r.mu.Unlock()
		if c == nil {
			r.log.Warn("deleting a neko member that belongs to no tab")
			if err := r.neko.DeleteMember(ctx, m.ID); err != nil && !errors.Is(err, neko.ErrNotFound) {
				r.log.Warn("delete neko member", "err", err)
			}
			continue
		}
		c.nekoMu.Lock()
		if want := r.nekoProfile(c); !c.gone && !sameProfile(m.Profile, want) {
			r.log.Warn("resetting a neko member's profile")
			if err := r.neko.UpdateProfile(ctx, c.ID, want); err != nil && !errors.Is(err, neko.ErrNotFound) {
				r.log.Warn("update neko member", "err", err)
			}
		}
		c.nekoMu.Unlock()
	}
}

// sameProfile reports whether neko's profile got grants what want does.
// neko may list plugin settings we never set; those are ignored.
func sameProfile(got, want neko.Profile) bool {
	for k, v := range want.Plugins {
		if got.Plugins[k] != v {
			return false
		}
	}
	got.Plugins, want.Plugins = nil, nil
	return reflect.DeepEqual(got, want)
}

// prepareNeko removes neko members left from a previous run (CozyCast owns
// all of them) and applies room settings neko enforces.
func (r *Room) prepareNeko(ctx context.Context) error {
	members, err := r.neko.ListMembers(ctx)
	if err != nil {
		return err
	}
	for _, m := range members {
		if err := r.neko.DeleteMember(ctx, m.ID); err != nil && !errors.Is(err, neko.ErrNotFound) {
			return err
		}
	}
	return r.applyNekoSettings(ctx, true, true)
}

// applyNekoSettings has neko follow the room's settings as they are now:
// its screen, who may take the remote, or both.
func (r *Room) applyNekoSettings(ctx context.Context, screen, ownership bool) error {
	r.nekoSettingsMu.Lock()
	defer r.nekoSettingsMu.Unlock()
	set := r.Settings()
	var screenErr, ownershipErr error
	if screen {
		if err := r.applyScreen(ctx, set.Screen); err != nil {
			screenErr = fmt.Errorf("screen %q: %w", set.Screen, err)
		}
	}
	if ownership {
		if err := r.neko.SetImplicitHosting(ctx, !set.RemoteOwnership); err != nil {
			ownershipErr = fmt.Errorf("implicit hosting: %w", err)
		}
	}
	return errors.Join(screenErr, ownershipErr)
}

// applyScreen sets the desktop resolution; "" restores the configured default.
// Setting the size it already has is skipped: it would restart the stream.
func (r *Room) applyScreen(ctx context.Context, screen string) error {
	if screen == "" {
		screen = r.defaultScreen
	}
	if screen == "" {
		return nil
	}
	size, err := neko.ParseScreen(screen)
	if err != nil {
		return err
	}
	if current, err := r.neko.Screen(ctx); err == nil && current == size {
		return nil
	}
	return r.neko.SetScreen(ctx, size)
}

// reapplyNekoSettings restores the settings neko holds only at runtime. It
// runs whenever the event stream reconnects, because neko may have
// restarted (container restart, crash) and come back with its defaults.
func (r *Room) reapplyNekoSettings(ctx context.Context) {
	if err := r.applyNekoSettings(ctx, true, true); err != nil {
		r.log.Warn("reapply neko settings", "err", err)
	}
}

// ---- joining and leaving --------------------------------------------------

type JoinRequest struct {
	Identity   auth.Identity
	AccessCode string // temporary access invite, optional
	Send       func(any)
	Kill       func()
}

// admission is what a joining tab may do, as read from the database while
// the room's accessGen was gen.
type admission struct {
	in   rights.Input
	gen  uint64
	used bool // a use of the access invite is taken
}

// readAccess reads into a who is joining and what they may do here, and
// takes a use of their access invite if that is not done yet. The identity
// was found before the join: its session may have ended since.
func (r *Room) readAccess(ctx context.Context, req JoinRequest, a *admission) error {
	r.mu.Lock()
	a.gen = r.accessGen
	r.mu.Unlock()

	id := req.Identity
	in := rights.Input{Now: time.Now().Unix(), Grant: a.in.Grant}
	var err error
	if id.User != nil {
		reason := "session"
		if len(id.SessionHash) > 0 {
			in.User, err = r.hub.store.SessionUserReadOnly(ctx, id.SessionHash)
		} else {
			reason = "deleted"
			in.User, err = r.hub.store.UserByID(ctx, id.User.ID)
		}
		if errors.Is(err, store.ErrNotFound) || (err == nil && in.User.Disabled) {
			return &DeniedError{rights.Denial{Reason: reason}}
		}
		if err == nil {
			in.Perm, err = r.hub.store.Permission(ctx, r.Name, id.User.ID)
		}
	} else {
		in.AnonBan, err = r.hub.store.AnonBan(ctx, r.Name, id.AnonID, id.IP)
		if errors.Is(err, store.ErrNotFound) {
			in.AnonBan, err = nil, nil
		}
	}
	if err != nil {
		return err
	}
	if req.AccessCode != "" && !a.used {
		in.Grant = nil
		inv, err := r.hub.store.Invite(ctx, req.AccessCode)
		if err == nil && inv.Temporary && inv.Room == r.Name && inv.Valid(in.Now) {
			in.Grant = &rights.Grant{Remote: inv.Remote, Image: inv.Image, Upload: inv.Upload}
		}
	}

	r.mu.Lock()
	in.Room = r.settings
	r.mu.Unlock()
	if d := rights.Admit(in); d != nil {
		return &DeniedError{*d}
	}
	// Count the access invite only once it would actually let someone in.
	if in.Grant != nil && !a.used {
		_, err := r.hub.store.UseAccessInvite(ctx, req.AccessCode, r.Name)
		if errors.Is(err, store.ErrInvalidInvite) {
			in.Grant = nil
			if d := rights.Admit(in); d != nil {
				return &DeniedError{*d}
			}
		} else if err != nil {
			return err
		} else {
			a.used = true
		}
	}
	a.in = in
	return nil
}

// Join admits a new tab, sends it the welcome message and announces it.
func (r *Room) Join(ctx context.Context, req JoinRequest) (_ *Client, err error) {
	id := req.Identity
	var a admission
	defer func() {
		if err == nil || !a.used {
			return
		}
		// Nobody came in on it, perhaps because the tab hung up.
		if err := r.hub.store.ReturnAccessInvite(context.WithoutCancel(ctx), req.AccessCode); err != nil {
			r.log.Warn("return an invite's use", "err", err)
		}
	}()
	var history []store.ChatMessage
	for {
		if err := r.readAccess(ctx, req, &a); err != nil {
			return nil, err
		}
		r.chatMu.Lock()
		// History is read under chatMu: a chat message is either in it or
		// broadcast to this client afterwards, never lost or sent twice.
		// It is read before anything in the room changes: a tab that hangs
		// up meanwhile leaves no trace.
		if history, err = r.hub.store.ChatHistory(ctx, r.Name); err != nil {
			r.chatMu.Unlock()
			return nil, err
		}
		r.mu.Lock()
		if r.accessGen == a.gen {
			break
		}
		// Something was revoked while we read: what we know may be old.
		r.mu.Unlock()
		r.chatMu.Unlock()
	}
	defer r.chatMu.Unlock()
	in := a.in

	c := &Client{ID: newClientID(), send: req.Send, kill: req.Kill, active: true,
		sessionHash: slices.Clone(id.SessionHash), ip: id.IP}
	now := time.Now().UnixMilli()
	select {
	case <-r.removed.Done():
		r.mu.Unlock()
		return nil, &DeniedError{rights.Denial{Reason: "not_found"}}
	default:
	}
	c.joinedAt = time.Now()
	key := id.Key()
	m := r.members[key]
	isNew := m == nil
	var before User // as the others know them, if they are here
	if isNew {
		m = &member{key: key, anonID: id.AnonID, joinedAt: now, clients: make(map[string]*Client)}
		r.members[key] = m
	} else {
		before = r.userLocked(m)
	}
	r.setUserLocked(m, in.User, in.Perm)
	if in.Grant != nil {
		m.grant = mergeGrant(m.grant, in.Grant)
	}
	c.m = m
	m.clients[c.ID] = c
	r.clients[c.ID] = c
	changed := r.recomputeLocked(m)

	if isNew && m.user == nil {
		m.anonColor = r.anonColorLocked(m, history)
	}
	c.send(welcomeMsg{
		Type:     "welcome",
		ClientID: c.ID,
		Self:     r.userLocked(m),
		Rights:   m.rights,
		Settings: r.publicSettingsLocked(),
		Users:    r.usersLocked(),
		History:  r.toChat(history),
		Remote:   r.holderLocked(),
		Restart:  r.restarter() != nil,
		Desktop:  r.desktopStateLocked(),

		WindowTitle: r.title,
		Playing:     r.watch.playingFor(m),
		Watch:       r.proposal.viewFor(m),
		Mine:        r.watch.mineFor(m),
		VPN:         r.vpnLocked(),
	})
	var resync []*Client
	if isNew {
		r.broadcastLocked(userMsg{Type: "user_joined", User: r.userLocked(m)}, m)
	} else {
		if changed {
			resync = r.pushRightsLocked(m)
		}
		// One more tab that is active and not muted, or an account changed
		// just now, which applyUser will find nothing new in.
		if after := r.userLocked(m); after != before {
			r.broadcastLocked(userMsg{Type: "user_updated", User: after}, nil)
			if after.Nickname != before.Nickname {
				resync = m.clientList()
			}
		}
	}
	wake := r.wakeNeededLocked()
	r.mu.Unlock()

	if wake {
		go r.wake()
	}
	r.syncNeko(context.WithoutCancel(ctx), resync) // the other tabs', also if this one hangs up
	r.log.Debug("client joined")
	return c, nil
}

// Leave removes a tab; the person leaves once their last tab is gone.
func (r *Room) Leave(ctx context.Context, c *Client) {
	r.mu.Lock()
	r.removeClientLocked(c)
	r.mu.Unlock()

	// Under nekoMu, so a token request still in flight cannot create the
	// member after it was deleted.
	c.nekoMu.Lock()
	c.gone = true
	if err := r.neko.DeleteMember(ctx, c.ID); err != nil && !errors.Is(err, neko.ErrNotFound) {
		r.log.Warn("delete neko member", "err", err)
	}
	c.nekoMu.Unlock()
	r.log.Debug("client left")
}

func (r *Room) removeClientLocked(c *Client) {
	if _, ok := r.clients[c.ID]; !ok {
		return
	}
	delete(r.clients, c.ID)
	delete(r.tokens, c.nekoToken)
	c.nekoToken = ""
	for conn := range c.nekoConns {
		conn.Close()
	}
	c.nekoConns = nil
	m := c.m
	before := r.userLocked(m)
	delete(m.clients, c.ID)
	if len(m.clients) == 0 {
		delete(r.members, m.key)
		r.broadcastLocked(userLeftMsg{Type: "user_left", Key: m.key}, nil)
		r.idleLocked()
		return
	}
	if after := r.userLocked(m); after != before {
		r.broadcastLocked(userMsg{Type: "user_updated", User: after}, nil)
	}
}

// ---- rights ---------------------------------------------------------------

// recomputeLocked updates m.rights from its inputs and reports a change.
func (r *Room) recomputeLocked(m *member) bool {
	next := rights.Compute(rights.Input{Room: r.settings, User: m.user, Perm: m.perm, Grant: m.grant, Given: m.given})
	if next == m.rights {
		return false
	}
	m.rights = next
	return true
}

// pushRightsLocked tells m's tabs about their new rights and returns the
// tabs whose neko member must be updated (outside the lock).
func (r *Room) pushRightsLocked(m *member) []*Client {
	clients := make([]*Client, 0, len(m.clients))
	for _, c := range m.clients {
		c.send(rightsMsg{Type: "rights", Rights: m.rights})
		clients = append(clients, c)
	}
	return clients
}

// refreshUser re-reads an account and its permission in this room. The
// change is made: it is applied even if whoever made it has hung up.
func (r *Room) refreshUser(ctx context.Context, userID int64) {
	ctx = context.WithoutCancel(ctx)
	r.syncNeko(ctx, r.applyUser(ctx, userID))
}

// Reading a change that was just made is tried a few times: those in the
// room would keep what it takes from them. Variables for tests.
var (
	readTries = 3
	readRetry = 200 * time.Millisecond
)

// readChange is read, tried again if the database fails.
func readChange[T any](read func() (T, error)) (v T, err error) {
	for try := 1; ; try++ {
		if v, err = read(); err == nil || errors.Is(err, store.ErrNotFound) || try >= readTries {
			return v, err
		}
		time.Sleep(readRetry)
	}
}

// applyUser is refreshUser without neko: it returns the tabs whose neko
// member must be updated.
func (r *Room) applyUser(ctx context.Context, userID int64) []*Client {
	key := "u:" + strconv.FormatInt(userID, 10)
	r.refreshMu.Lock()
	defer r.refreshMu.Unlock()
	r.mu.Lock()
	r.accessGen++
	_, present := r.members[key]
	r.mu.Unlock()
	if !present {
		return nil
	}

	u, err := readChange(func() (*store.User, error) { return r.hub.store.UserByID(ctx, userID) })
	if errors.Is(err, store.ErrNotFound) || (err == nil && u.Disabled) {
		r.kick(key, kickedMsg{Type: "kicked", Reason: "deleted"})
		return nil
	}
	if err != nil {
		r.log.Error("a changed account was not applied", "err", err)
		return nil
	}
	perm, err := readChange(func() (store.Permission, error) { return r.hub.store.Permission(ctx, r.Name, userID) })
	if err != nil {
		r.log.Error("a changed permission was not applied", "err", err)
		return nil
	}

	r.mu.Lock()
	m := r.members[key]
	if m == nil {
		r.mu.Unlock()
		return nil
	}
	before := r.userLocked(m)
	r.setUserLocked(m, u, perm)
	in := rights.Input{Room: r.settings, User: u, Perm: perm, Grant: m.grant, Now: time.Now().Unix()}
	if d := rights.Admit(in); d != nil {
		r.kickLocked(m, kickedMsg{Type: "kicked", Reason: d.Reason, BannedUntil: d.BannedUntil})
		r.mu.Unlock()
		return nil
	}
	var resync []*Client
	if r.recomputeLocked(m) {
		resync = r.pushRightsLocked(m)
	}
	if after := r.userLocked(m); after != before {
		r.broadcastLocked(userMsg{Type: "user_updated", User: after}, nil)
		resync = m.clientList() // the neko display name may have changed
	}
	r.mu.Unlock()
	return resync
}

// setUserLocked gives m the account and permission as just read.
func (r *Room) setUserLocked(m *member, u *store.User, perm store.Permission) {
	turned := m.user != nil && u.WatchlogOff != m.user.WatchlogOff
	m.user, m.perm = u, perm
	if !turned {
		return
	}
	// Out of the watchlog, or back: what plays and the suggestion as they
	// see them now. The others' views do not change.
	if u.WatchlogOff {
		r.watchlogLeftLocked(m)
	}
	for _, c := range m.clients {
		c.send(playingMsg{Type: "playing", Playing: r.watch.playingFor(m)})
		c.send(watchMsg{Type: "watch", Proposal: r.proposal.viewFor(m)})
	}
}

// AnonGrant is what an admin gave an anonymous person in this room.
type AnonGrant struct {
	Key    string `json:"key"` // identity key, "a:<anon id>"
	Remote bool   `json:"remote"`
	Upload bool   `json:"upload"`
}

// ErrNotAnonymous is returned for a grant to an account; accounts have
// stored permissions.
var ErrNotAnonymous = errors.New("hub: not an anonymous user")

// GrantAnonymous gives the anonymous person with that identity key the
// remote and upload rights, or takes them back, at once. What they were
// given lasts while they are in the room: it is gone once their last tab
// leaves, which a page reload does too.
func (r *Room) GrantAnonymous(ctx context.Context, g AnonGrant) error {
	if !strings.HasPrefix(g.Key, "a:") {
		return ErrNotAnonymous
	}
	r.mu.Lock()
	m := r.members[g.Key]
	if m == nil {
		r.mu.Unlock()
		return ErrNotPresent
	}
	m.given = rights.Grant{Remote: g.Remote, Upload: g.Upload}
	var resync []*Client
	if r.recomputeLocked(m) {
		resync = r.pushRightsLocked(m)
	}
	r.mu.Unlock()
	r.syncNeko(ctx, resync)
	return nil
}

// AnonGrants lists what admins gave the anonymous people in the room, by
// identity key.
func (r *Room) AnonGrants() []AnonGrant {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := []AnonGrant{}
	for key, m := range r.members {
		if m.given != (rights.Grant{}) {
			list = append(list, AnonGrant{Key: key, Remote: m.given.Remote, Upload: m.given.Upload})
		}
	}
	slices.SortFunc(list, func(a, b AnonGrant) int { return strings.Compare(a.Key, b.Key) })
	return list
}

// reloadSettings applies changed room settings to everyone present, even
// if whoever changed them has hung up.
func (r *Room) reloadSettings(ctx context.Context) {
	ctx = context.WithoutCancel(ctx)
	r.refreshMu.Lock()
	s, err := readChange(func() (store.RoomSettings, error) { return r.hub.store.RoomSettings(ctx, r.Name) })
	if err != nil {
		r.refreshMu.Unlock()
		r.log.Error("changed room settings were not applied", "err", err)
		return
	}

	r.mu.Lock()
	ownershipChanged := s.RemoteOwnership != r.settings.RemoteOwnership
	screenChanged := s.Screen != r.settings.Screen
	stream := r.streamLocked()
	r.settings = s
	r.accessGen++
	r.broadcastLocked(settingsMsg{Type: "room_settings", Settings: r.publicSettingsLocked()}, nil)
	r.pinStreamLocked(stream)
	var resync []*Client
	now := time.Now().Unix()
	for _, m := range r.members {
		// Anonymous bans do not depend on settings, so they are not re-checked.
		in := rights.Input{Room: s, User: m.user, Perm: m.perm, Grant: m.grant, Now: now}
		if d := rights.Admit(in); d != nil {
			r.kickLocked(m, kickedMsg{Type: "kicked", Reason: d.Reason, BannedUntil: d.BannedUntil})
			continue
		}
		if r.recomputeLocked(m) {
			resync = append(resync, r.pushRightsLocked(m)...)
		}
	}
	offline := r.offline
	r.mu.Unlock()
	r.refreshMu.Unlock()

	// An offline neko gets them when it is back (reapplyNekoSettings).
	if (screenChanged || ownershipChanged) && !offline {
		if err := r.applyNekoSettings(ctx, screenChanged, ownershipChanged); err != nil {
			r.log.Warn("set neko settings", "err", err)
		}
	}
	r.syncNeko(ctx, resync)
}

// ---- moderation -----------------------------------------------------------

// Ban bans the person with the given identity key from this room until
// `until` (unix seconds, nil = forever) and disconnects them. Accounts are
// banned by account; anonymous users by browser id and IP. All anonymous
// identities with a tab on that IP are disconnected too.
func (r *Room) Ban(ctx context.Context, key string, until *int64) error {
	r.mu.Lock()
	m := r.members[key]
	if m == nil {
		r.mu.Unlock()
		return ErrNotPresent
	}
	user, anonID := m.user, m.anonID
	// Use the most recently joined tab's IP for the stored anonymous ban.
	var latest *Client
	for _, c := range m.clients {
		if latest == nil || c.joinedAt.After(latest.joinedAt) {
			latest = c
		}
	}
	var ip string
	if latest != nil {
		ip = latest.ip
	}
	r.mu.Unlock()

	var err error
	if user != nil {
		err = r.hub.store.BanUser(ctx, r.Name, user.ID, until)
	} else {
		err = r.hub.store.AddAnonBan(ctx, r.Name, anonID, ip, until)
	}
	if err != nil {
		return err
	}
	msg := kickedMsg{Type: "kicked", Reason: "banned", BannedUntil: until}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.accessGen++
	if user != nil {
		if m := r.members[key]; m != nil {
			r.kickLocked(m, msg)
		}
		return nil
	}
	for _, m := range r.members {
		if m.user != nil {
			continue
		}
		if m.key == key {
			r.kickLocked(m, msg)
			continue
		}
		for _, c := range m.clients {
			if ip != "" && c.ip == ip {
				r.kickLocked(m, msg)
				break
			}
		}
	}
	return nil
}

// Kick disconnects a person without banning them; they may rejoin.
func (r *Room) Kick(key string) error {
	if !r.kick(key, kickedMsg{Type: "kicked", Reason: "kicked"}) {
		return ErrNotPresent
	}
	return nil
}

func (r *Room) kick(key string, msg kickedMsg) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	m := r.members[key]
	if m == nil {
		return false
	}
	r.kickLocked(m, msg)
	return true
}

// kickLocked tells every tab of m why, removes them from the room and closes
// them. They are gone at once: whatever a tab still sends while its socket
// closes is ignored (see Handle). The sockets call Leave themselves, which
// deletes their neko members.
func (r *Room) kickLocked(m *member, msg kickedMsg) {
	for _, c := range m.clientList() {
		r.kickClientLocked(c, msg)
	}
	m.rights = rights.Rights{}
}

func (r *Room) kickClientLocked(c *Client, msg kickedMsg) {
	c.send(msg)
	r.removeClientLocked(c)
	c.kill()
}

// ---- neko -----------------------------------------------------------------

// NekoToken returns a fresh neko session token for the tab, creating its
// neko member first if needed (first call, or neko restarted).
func (r *Room) NekoToken(ctx context.Context, c *Client) (string, error) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.removed, cancel)
	defer stop()
	defer cancel()
	select {
	case <-r.ready:
	case <-r.removed.Done():
		return "", ErrNotPresent
	case <-ctx.Done():
		return "", ctx.Err()
	}

	c.nekoMu.Lock()
	defer c.nekoMu.Unlock()
	if c.gone {
		return "", ErrNotPresent
	}

	if c.nekoPassword != "" {
		token, err := r.neko.Login(ctx, c.ID, c.nekoPassword)
		if err == nil {
			return r.issueToken(c, token)
		}
		r.log.Info("neko login failed, recreating member", "err", err)
		_ = r.neko.DeleteMember(ctx, c.ID)
	}

	// Kept even if no answer comes: neko may have made the member all the
	// same, and would refuse to make it a second time.
	password := randomID() + randomID()
	c.nekoPassword = password
	if err := r.neko.CreateMember(ctx, c.ID, password, r.nekoProfile(c)); err != nil {
		return "", fmt.Errorf("create neko member: %w", err)
	}
	token, err := r.neko.Login(ctx, c.ID, password)
	if err != nil {
		return "", err
	}
	return r.issueToken(c, token)
}

// issueToken makes token the one the tab reaches neko with (see AttachNeko).
func (r *Room) issueToken(c *Client, token string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, present := r.clients[c.ID]; !present {
		return "", ErrNotPresent // kicked meanwhile; Leave deletes the member
	}
	delete(r.tokens, c.nekoToken)
	c.nekoToken = token
	r.tokens[token] = c
	return token, nil
}

// NekoConn is one connection of a tab to neko's WebSocket, as the HTTP layer
// proxies it. Send passes a message on to neko as if the tab had sent it;
// Close ends the connection. Neither may block.
type NekoConn struct {
	Send  func(msg []byte)
	Close func()

	c *Client // the tab; set by AttachNeko
}

// NekoTokenIssued reports whether the hub issued token to a tab that is
// still in the room. Only such tokens are let through to neko: neko accepts
// the token of any of its members, also of members that someone with access
// to the room's desktop created behind the hub's back.
func (r *Room) NekoTokenIssued(token string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.tokens[token] != nil
}

// NekoFilesAllowed reports whether the tab that token was issued to may use
// the desktop's files: upload into its Downloads folder, see what is in it
// and download from it. That is the upload right.
func (r *Room) NekoFilesAllowed(token string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.tokens[token]
	return c != nil && c.m.rights.Upload
}

// remoteSettle is how long the hub goes by a request or release it passed
// on while neko has not reported it. A variable for tests.
var remoteSettle = 2 * time.Second

// NekoControl reports whether a message about the remote, sent by a tab on
// an attached connection, is passed on to neko. Input only is from the tab
// that holds the remote: neko
// takes input from any other tab as a request for it. A tab that had lost
// the remote and not heard of it yet would take it back with its next mouse
// move or key, and one that had dropped it would pick it up again.
//
// neko reports who holds the remote a moment after that changes; until then
// the hub goes by the request or release it passed on.
func (r *Room) NekoControl(conn *NekoConn, kind neko.Control) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := conn.c
	if c == nil {
		return false
	}
	holder := r.hostID
	if time.Now().Before(r.claimUntil) {
		holder = r.claim
	}
	switch kind {
	case neko.ControlRequest:
		// neko grants it if nobody holds the remote, or if it may be taken.
		if c.m.rights.Remote && holder != c.ID && (holder == "" || !r.settings.RemoteOwnership) {
			r.claim, r.claimUntil = c.ID, time.Now().Add(remoteSettle)
		}
	case neko.ControlRelease:
		if holder == c.ID {
			r.claim, r.claimUntil = "", time.Now().Add(remoteSettle)
		}
	case neko.ControlInput:
		return holder == c.ID
	}
	return true
}

// AttachNeko registers a proxied neko connection opened with token, so the
// hub can keep it on the room's stream and close it when the tab leaves.
// ok is false if NekoTokenIssued is.
func (r *Room) AttachNeko(token string, conn *NekoConn) (detach func(), ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.tokens[token]
	if c == nil {
		return nil, false
	}
	if c.nekoConns == nil {
		c.nekoConns = make(map[*NekoConn]struct{})
	}
	c.nekoConns[conn] = struct{}{}
	conn.c = c
	return func() {
		r.mu.Lock()
		delete(c.nekoConns, conn)
		r.mu.Unlock()
	}, true
}

// Stream is the capture pipeline everyone in the room watches: the room's
// setting, or neko's default if neko does not offer that. It is "" for
// neko's default while neko has not reported its pipelines yet.
func (r *Room) Stream() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.streamLocked()
}

func (r *Room) streamLocked() string {
	if len(r.streams) == 0 || slices.Contains(r.streams, r.settings.Stream) {
		return r.settings.Stream
	}
	return r.streams[0]
}

// pinStreamLocked moves every connection to the room's stream if that is no
// longer before. Browsers switch on their own when the setting changes; this
// is for the ones that do not, which would keep a second encoder running.
func (r *Room) pinStreamLocked(before string) {
	stream := r.streamLocked()
	if stream == before || stream == "" {
		return
	}
	msg := neko.SelectStream(stream)
	for _, c := range r.clients {
		for conn := range c.nekoConns {
			conn.Send(msg)
		}
	}
}

// syncNeko pushes current rights and names to the tabs' neko members. An
// offline neko is not waited for: checkMembers does it when neko is back.
func (r *Room) syncNeko(ctx context.Context, clients []*Client) {
	for _, c := range clients {
		r.mu.Lock()
		offline := r.offline
		r.mu.Unlock()
		if offline {
			return
		}
		c.nekoMu.Lock()
		if c.nekoPassword != "" {
			if err := r.neko.UpdateProfile(ctx, c.ID, r.nekoProfile(c)); err != nil && !errors.Is(err, neko.ErrNotFound) {
				r.log.Warn("update neko member", "err", err)
			}
		}
		c.nekoMu.Unlock()
	}
}

func (r *Room) nekoProfile(c *Client) neko.Profile {
	r.mu.Lock()
	name := r.userLocked(c.m).Nickname
	rt := c.m.rights
	r.mu.Unlock()
	return neko.Profile{
		Name:               name,
		CanLogin:           true,
		CanConnect:         true,
		CanWatch:           true,
		CanHost:            rt.Remote,
		CanAccessClipboard: rt.Remote,
		Plugins: map[string]any{
			"filetransfer.enabled": rt.Upload,
			"chat.can_send":        false,
			"chat.can_receive":     false,
		},
	}
}

// setHost is called by the neko event stream when the remote changes hands.
func (r *Room) setHost(hostID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if hostID == r.claim {
		r.claimUntil = time.Time{} // neko has caught up
	}
	if hostID == r.hostID {
		return
	}
	r.hostID = hostID
	r.broadcastLocked(remoteMsg{Type: "remote", Holder: r.holderLocked()}, nil)
}

func (r *Room) holderLocked() *string {
	if c := r.clients[r.hostID]; c != nil {
		return &c.m.key
	}
	return nil
}

// ---- helpers --------------------------------------------------------------

// broadcastLocked sends msg to every tab except those of `except`.
func (r *Room) broadcastLocked(msg any, except *member) {
	for _, c := range r.clients {
		if except != nil && c.m == except {
			continue
		}
		c.send(msg)
	}
}

func (m *member) clientList() []*Client {
	list := make([]*Client, 0, len(m.clients))
	for _, c := range m.clients {
		list = append(list, c)
	}
	return list
}

func (r *Room) usersLocked() []User {
	users := make([]User, 0, len(r.members))
	for _, m := range r.members {
		users = append(users, r.userLocked(m))
	}
	return users
}

func (r *Room) userLocked(m *member) User {
	u := User{
		Key:       m.key,
		Admin:     m.rights.Admin,
		JoinedAt:  m.joinedAt,
		Anonymous: m.user == nil,
		Muted:     true,
		Paused:    true,
	}
	// Listening when every tab that plays the sound shows no picture.
	hearing, listening := false, true
	for _, c := range m.clients {
		u.Active = u.Active || c.active
		u.Muted = u.Muted && c.muted
		u.Paused = u.Paused && c.paused
		if !c.muted {
			hearing = true
			listening = listening && c.listening
		}
	}
	u.Listening = hearing && listening
	if m.user != nil {
		u.Username, u.Nickname, u.NameColor, u.AvatarURL = m.user.Username, m.user.Nickname, m.user.NameColor, avatarURL(m.user)
		u.WatchlogOff = m.user.WatchlogOff
	} else {
		u.Nickname, u.NameColor, u.AvatarURL = "Anonymous", m.anonColor, "/png/default_avatar_on_alpha.png"
	}
	return u
}

func avatarURL(u *store.User) string {
	if u.Avatar == "" {
		return "/png/default_avatar.png"
	}
	return "/media/avatars/" + u.Avatar
}

func mergeGrant(a, b *rights.Grant) *rights.Grant {
	if a == nil {
		return b
	}
	return &rights.Grant{Remote: a.Remote || b.Remote, Image: a.Image || b.Image, Upload: a.Upload || b.Upload}
}

// newClientID is also the tab's neko member id. neko refuses one that ends in
// "-", so randomID is hex, not base64url.
func newClientID() string { return "c-" + randomID() }

func randomID() string {
	b := make([]byte, 9)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Settings returns the room's current settings.
func (r *Room) Settings() store.RoomSettings {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.settings
}

// Streams returns the capture pipelines the room's neko offers (default
// first), or nil while neko has not reported them yet.
func (r *Room) Streams() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.streams)
}

// publicSettingsLocked is what browsers get: a stream neko does not offer
// (e.g. after the operator changed the stream list) falls back to neko's
// default instead of leaving viewers without video.
func (r *Room) publicSettingsLocked() store.RoomSettings {
	set := r.settings
	if set.Stream != "" && r.streams != nil && !slices.Contains(r.streams, set.Stream) {
		set.Stream = ""
	}
	return set
}
