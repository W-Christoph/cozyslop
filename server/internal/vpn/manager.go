package vpn

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"cozycast/internal/egress"
	"cozycast/internal/store"
)

// Manager keeps the VPNs there are and which of them each room is switched
// to. A VPN is only connected while a room is.
type Manager struct {
	// Changed is called after anything List or Room answer changed. Set it
	// before Run.
	Changed func()

	store    *store.Store
	traceURL string

	// change lets one change of VPNs, choices and connections at a time
	// happen. Taken before mu, never while holding it.
	change sync.Mutex

	mu    sync.Mutex
	vpns  map[int64]*entry
	rooms map[string]*room
	// Connections of whoever is none of the rooms.
	stranger *egress.Exit
}

type entry struct {
	store.VPN
	cfg    Config
	broken bool    // the stored config cannot be read
	tun    *Tunnel // nil while nothing uses it, or it could not be opened
	state  State
	tests  int       // running now
	retry  time.Time // when to open it again, after that failed, or to look its server up again
}

type room struct {
	exit *egress.Exit
	vpn  int64 // 0 = none
}

// Info is a VPN without its secrets.
type Info struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Server  string   `json:"server"`  // host:port
	Country string   `json:"country"` // where its last test came out, like "SE"; "" if unknown
	State   State    `json:"state"`   // "" while nothing uses it
	Rooms   []string `json:"rooms"`   // switched to it
}

var (
	ErrNotFound = errors.New("vpn: there is no such VPN")
	ErrNoAnswer = errors.New("vpn: the server does not answer")
)

// BadRequest is an error to show to the admin as it is.
type BadRequest struct{ Message string }

func (e *BadRequest) Error() string { return e.Message }

// InUse refuses to remove a VPN rooms are switched to: they would go out
// without it from one moment to the next.
type InUse struct{ Rooms []string }

func (e *InUse) Error() string { return "vpn: in use by " + strings.Join(e.Rooms, ", ") }

const (
	maxVPNs    = 200
	openTime   = 5 * time.Second
	retryEvery = 10 * time.Second
	// A VPN that is down has its server's name looked up again this often.
	resolveEvery = time.Minute
)

// NewManager reads the VPNs and the rooms' choices. Nothing is connected
// before Run; rooms with a VPN have no way out until then.
func NewManager(ctx context.Context, s *store.Store) (*Manager, error) {
	m := &Manager{store: s, traceURL: traceURL, vpns: map[int64]*entry{}, rooms: map[string]*room{},
		stranger: egress.NewExit(egress.Direct)}
	list, err := s.VPNs(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range list {
		cfg, err := ParseConfig(v.Config)
		if err != nil {
			slog.Error("unusable VPN config", "vpn", v.ID, "err", err)
		}
		m.vpns[v.ID] = &entry{VPN: v, cfg: cfg, broken: err != nil}
	}
	chosen, err := s.RoomVPNs(ctx)
	if err != nil {
		return nil, err
	}
	for name, id := range chosen {
		m.rooms[name] = &room{exit: egress.NewExit(way{m, id}), vpn: id}
		m.vpns[id].state = Connecting
	}
	return m, nil
}

// Run connects the VPNs rooms are switched to and watches them until ctx
// ends.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		m.change.Lock()
		m.tend(ctx)
		m.change.Unlock()
		select {
		case <-ctx.Done():
			m.change.Lock()
			defer m.change.Unlock()
			for _, e := range m.entries() {
				m.close(e)
			}
			return
		case <-t.C:
		}
	}
}

// tend opens and closes connections as they are needed and looks how they
// are. Caller holds change.
func (m *Manager) tend(ctx context.Context) {
	changed := false
	for _, e := range m.entries() {
		m.mu.Lock()
		needed := e.tests > 0 || len(m.usedByLocked(e.ID)) > 0
		tun, was := e.tun, e.state
		m.mu.Unlock()
		switch {
		case needed && tun == nil && time.Now().After(e.retry):
			m.open(ctx, e)
		case !needed && tun != nil:
			m.close(e)
		case tun != nil:
			state := tun.State()
			m.setState(e, state)
			if state == Down && was != Down {
				m.hangUp(e.ID)
				e.retry = time.Now().Add(resolveEvery)
			}
			if state == Down && time.Now().After(e.retry) {
				e.retry = time.Now().Add(resolveEvery)
				ctx, cancel := context.WithTimeout(ctx, openTime)
				if err := tun.Resolve(ctx); err != nil {
					slog.Warn("look up a VPN's server", "vpn", e.ID)
				}
				cancel()
			}
		}
		m.mu.Lock()
		if e.state != was {
			changed = true
			if e.tun != nil || e.state == Down {
				slog.Info("vpn "+string(e.state), "vpn", e.ID)
			}
		}
		m.mu.Unlock()
	}
	if changed {
		m.changed()
	}
}

// hangUp ends the connections of the rooms switched to a VPN that stopped
// answering: nothing else would tell who waits on them.
func (m *Manager) hangUp(id int64) {
	m.mu.Lock()
	var exits []*egress.Exit
	for _, r := range m.rooms {
		if r.vpn == id {
			exits = append(exits, r.exit)
		}
	}
	m.mu.Unlock()
	for _, exit := range exits {
		exit.Switch(way{m, id})
	}
}

func (m *Manager) entries() []*entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]*entry, 0, len(m.vpns))
	for _, e := range m.vpns {
		list = append(list, e)
	}
	return list
}

func (m *Manager) setState(e *entry, s State) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.state = s
}

// open connects a VPN that is not. If that fails now, tend tries again.
// Caller holds change.
func (m *Manager) open(ctx context.Context, e *entry) {
	if e.tun != nil {
		return
	}
	err := errors.New("unusable config")
	var tun *Tunnel
	if !e.broken {
		ctx, cancel := context.WithTimeout(ctx, openTime)
		defer cancel()
		tun, err = Open(ctx, e.cfg)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		e.state, e.retry = Down, time.Now().Add(retryEvery)
		// Without the address: it is the error's, not for the log.
		var dns *net.DNSError
		if errors.As(err, &dns) {
			err = errors.New("the server's name was not found")
		}
		slog.Warn("open VPN", "vpn", e.ID, "err", err)
		return
	}
	e.tun, e.state, e.retry = tun, Connecting, time.Time{}
}

// close ends a VPN's connection. Caller holds change.
func (m *Manager) close(e *entry) {
	m.mu.Lock()
	tun := e.tun
	e.tun, e.state, e.retry = nil, "", time.Time{}
	m.mu.Unlock()
	if tun != nil {
		tun.Close()
	}
}

// closeUnused ends the connections nothing needs any more. Caller holds
// change.
func (m *Manager) closeUnused() {
	for _, e := range m.entries() {
		m.mu.Lock()
		needed := e.tests > 0 || len(m.usedByLocked(e.ID)) > 0
		m.mu.Unlock()
		if !needed {
			m.close(e)
		}
	}
}

func (m *Manager) changed() {
	if m.Changed != nil {
		m.Changed()
	}
}

// way leads through a VPN as it is connected at the moment; nowhere while it
// is not.
type way struct {
	m  *Manager
	id int64
}

func (w way) tunnel() (*Tunnel, error) {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	e := w.m.vpns[w.id]
	if e == nil || e.tun == nil || e.state == Down {
		return nil, egress.ErrDown
	}
	return e.tun, nil
}

func (w way) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	tun, err := w.tunnel()
	if err != nil {
		return nil, err
	}
	return tun.Lookup(ctx, host)
}

func (w way) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	tun, err := w.tunnel()
	if err != nil {
		return nil, err
	}
	return tun.Dial(ctx, to)
}

func (m *Manager) roomLocked(name string) *room {
	r := m.rooms[name]
	if r == nil {
		r = &room{exit: egress.NewExit(egress.Direct)}
		m.rooms[name] = r
	}
	return r
}

// Exit is where the named room's connections go out. "" is a client that is
// none of the rooms: it goes out directly as long as no room has a VPN, as
// it could be that one.
func (m *Manager) Exit(name string) (*egress.Exit, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if name != "" {
		return m.roomLocked(name).exit, nil
	}
	for _, r := range m.rooms {
		if r.vpn != 0 {
			return nil, errors.New("vpn: a client that is none of the rooms, while a room has a VPN")
		}
	}
	return m.stranger, nil
}

// Use switches a room to a VPN, or to none (0), and ends the connections it
// has open.
func (m *Manager) Use(ctx context.Context, name string, id int64) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	e := m.vpns[id]
	was := m.roomLocked(name).vpn
	m.mu.Unlock()
	if id != 0 && e == nil {
		return ErrNotFound
	}
	if id == was {
		return nil
	}
	if err := m.store.SetRoomVPN(ctx, name, id); err != nil {
		return err
	}
	var out egress.Way = egress.Direct
	if id != 0 {
		// Open already when the room's next connections come.
		m.open(ctx, e)
		out = way{m, id}
	}
	m.mu.Lock()
	r := m.roomLocked(name)
	r.vpn = id
	m.mu.Unlock()
	r.exit.Switch(out)
	// What the room opened while it was not recognised.
	m.stranger.Switch(egress.Direct)
	m.closeUnused()
	m.changed()
	return nil
}

// Room is the VPN a room is switched to (0 = none) and how it is.
func (m *Manager) Room(name string) (id int64, state State) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.rooms[name]; r != nil && r.vpn != 0 {
		return r.vpn, m.vpns[r.vpn].state
	}
	return 0, ""
}

func (m *Manager) usedByLocked(id int64) []string {
	list := []string{}
	for name, r := range m.rooms {
		if r.vpn == id {
			list = append(list, name)
		}
	}
	slices.Sort(list)
	return list
}

func (m *Manager) infoLocked(e *entry) Info {
	return Info{ID: e.ID, Name: e.Name, Server: e.cfg.Endpoint, Country: e.Country, State: e.state, Rooms: m.usedByLocked(e.ID)}
}

// List is all VPNs, by name.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]Info, 0, len(m.vpns))
	for _, e := range m.vpns {
		list = append(list, m.infoLocked(e))
	}
	slices.SortFunc(list, func(a, b Info) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", &BadRequest{"Give the VPN a name of at most 64 characters."}
	}
	return name, nil
}

// Add saves a WireGuard config under a name.
func (m *Manager) Add(ctx context.Context, name, config string) (Info, error) {
	name, err := cleanName(name)
	if err != nil {
		return Info{}, err
	}
	cfg, err := ParseConfig(config)
	if err != nil {
		return Info{}, &BadRequest{err.Error()}
	}
	m.change.Lock()
	defer m.change.Unlock()
	entries := m.entries()
	if len(entries) >= maxVPNs {
		return Info{}, &BadRequest{fmt.Sprintf("There are %d VPNs already. Remove some first.", len(entries))}
	}
	for _, e := range entries {
		// Two connections as the same client to one server end each other.
		if e.cfg.PrivateKey == cfg.PrivateKey && e.cfg.Endpoint == cfg.Endpoint {
			return Info{}, &BadRequest{fmt.Sprintf("This config is saved already, as %s.", e.Name)}
		}
	}
	e := &entry{VPN: store.VPN{Name: name, Config: config}, cfg: cfg}
	if err := m.store.CreateVPN(ctx, &e.VPN); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	m.vpns[e.ID] = e
	info := m.infoLocked(e)
	m.mu.Unlock()
	m.changed()
	return info, nil
}

func (m *Manager) Rename(ctx context.Context, id int64, name string) (Info, error) {
	name, err := cleanName(name)
	if err != nil {
		return Info{}, err
	}
	return m.update(id, func(e *entry) error {
		if err := m.store.RenameVPN(ctx, id, name); err != nil {
			return err
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		e.Name = name
		return nil
	})
}

func (m *Manager) update(id int64, change func(*entry) error) (Info, error) {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	e := m.vpns[id]
	m.mu.Unlock()
	if e == nil {
		return Info{}, ErrNotFound
	}
	if err := change(e); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	info := m.infoLocked(e)
	m.mu.Unlock()
	m.changed()
	return info, nil
}

// Remove deletes a VPN, unless one of these rooms is switched to it. Others
// (removed rooms, whose settings are kept) have none if they come back.
func (m *Manager) Remove(ctx context.Context, id int64, rooms []string) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	e := m.vpns[id]
	used := m.usedByLocked(id)
	m.mu.Unlock()
	if e == nil {
		return ErrNotFound
	}
	if live := slices.DeleteFunc(slices.Clone(used), func(room string) bool { return !slices.Contains(rooms, room) }); len(live) > 0 {
		return &InUse{live}
	}
	if err := m.store.DeleteVPN(ctx, id); err != nil {
		return err
	}
	m.close(e)
	m.mu.Lock()
	delete(m.vpns, id)
	for _, name := range used {
		m.rooms[name].vpn = 0
		m.rooms[name].exit.Switch(egress.Direct)
	}
	m.mu.Unlock()
	m.changed()
	return nil
}

// TestResult is how a VPN looks from outside.
type TestResult struct {
	Address string `json:"address"` // what websites see
	Country string `json:"country"` // like "SE"; "" if unknown
}

// Test connects to a VPN, if it is not, and asks a website which address it
// sees.
func (m *Manager) Test(ctx context.Context, id int64) (TestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTime+5*time.Second)
	defer cancel()
	// The same connection as the rooms': a second one as the same client
	// would end it.
	var tun *Tunnel
	_, err := m.update(id, func(e *entry) error {
		m.open(ctx, e)
		m.mu.Lock()
		defer m.mu.Unlock()
		if e.tun == nil {
			return ErrNoAnswer
		}
		e.tests++
		tun = e.tun
		return nil
	})
	if err != nil {
		return TestResult{}, err
	}
	var res TestResult
	res.Address, res.Country, err = tun.Outside(ctx, m.traceURL)
	if err != nil {
		if tun.State() != Up {
			err = ErrNoAnswer
		} else {
			slog.Warn("test VPN", "vpn", id, "err", err)
		}
	}
	// Also when whoever asked is gone.
	_, endErr := m.update(id, func(e *entry) error {
		m.mu.Lock()
		e.tests--
		m.mu.Unlock()
		m.closeUnused()
		if err != nil || res.Country == "" || res.Country == e.Country {
			return nil
		}
		if err := m.store.SetVPNCountry(context.WithoutCancel(ctx), id, res.Country); err != nil {
			return err
		}
		m.mu.Lock()
		e.Country = res.Country
		m.mu.Unlock()
		return nil
	})
	// Removed meanwhile: the answer still holds.
	if err == nil && !errors.Is(endErr, ErrNotFound) {
		err = endErr
	}
	return res, err
}
