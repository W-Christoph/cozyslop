package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"cozycast/internal/egress"
	"cozycast/internal/store"
)

// Manager keeps the VPNs there are, the servers they lead to (servers.go) and
// what each room is switched to: a country or a city of a VPN service, where a
// server is picked, or one server. A server is only connected while a room uses it.
type Manager struct {
	// Changed is called after anything Room answers changed. Set it before
	// Run.
	Changed func()

	store                         *store.Store
	traceURL, speedURL, relaysURL string

	// change lets one change of VPNs, choices and connections at a time
	// happen. Taken before mu, never while holding it.
	change  sync.Mutex
	stopped bool // under change

	mu       sync.Mutex
	vpns     map[int64]*entry
	relays   []relay // Mullvad's list, if a VPN needs it
	relaysAt time.Time
	servers  map[string]*server
	conns    map[string]*connection // by server
	rooms    map[string]*room
	measured map[string]store.VPNMeasured
	failed   map[string]time.Time // servers that stopped answering
	// Connections of whoever is none of the rooms.
	stranger *egress.Exit

	// This server's own country (zone.go), "" before it is known.
	homeMu     sync.Mutex
	home       string
	homeFailed bool // and that was logged
}

type entry struct {
	store.VPN
	cfg    Config
	broken bool // the stored config cannot be read
}

// connection is a server in use.
type connection struct {
	server *server
	tun    *Tunnel // nil if it could not be opened
	state  State
	tests  int       // running now
	retry  time.Time // when to open it again, after that failed, or to look its server up again
	loads  []load    // the last seconds', oldest first
}

type load struct {
	at       time.Time
	received uint64
}

type room struct {
	exit   *egress.Exit
	choice string // "" = no VPN
	server string // the one its choice came to; "" without one
}

// service is whose VPN it is, as far as its config says.
func (e *entry) service() string {
	switch {
	case e.Provider != "":
		return e.Provider
	case looksLikeProton(e.cfg):
		return proton
	}
	return "other"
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
	// A server that is down has its name looked up again this often.
	resolveEvery = time.Minute
	loadOver     = 5 // seconds a connection's load is counted over
)

// NewManager reads the VPNs and the rooms' choices. Nothing is connected
// before Run; rooms with a VPN have no way out until then.
func NewManager(ctx context.Context, s *store.Store) (*Manager, error) {
	m := &Manager{store: s, traceURL: traceURL, speedURL: speedURL, relaysURL: mullvadURL,
		vpns: map[int64]*entry{}, conns: map[string]*connection{}, rooms: map[string]*room{},
		failed: map[string]time.Time{}, stranger: egress.NewExit(egress.Direct)}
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
	relays, at, err := s.VPNList(ctx, mullvad)
	if err != nil {
		return nil, err
	}
	if relays != "" {
		if err := json.Unmarshal([]byte(relays), &m.relays); err != nil {
			slog.Error("unusable list of VPN servers", "err", err)
		}
		m.relaysAt = time.Unix(at, 0)
	}
	if m.measured, err = s.VPNMeasured(ctx); err != nil {
		return nil, err
	}
	m.listServersLocked()
	chosen, err := s.RoomVPNs(ctx)
	if err != nil {
		return nil, err
	}
	for name, choice := range chosen {
		server := choice
		if isPlace(choice) {
			server = m.bestLocked(nil, choice, "")
		}
		m.rooms[name] = &room{exit: egress.NewExit(way{m, server}), choice: choice, server: server}
	}
	return m, nil
}

// Run connects the servers rooms use and watches them until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	t := time.NewTicker(time.Second / 4)
	defer t.Stop()
	var loadList time.Time // next
	for {
		if time.Now().After(loadList) {
			loadList = time.Now().Add(listRetry)
			go m.freshenRelays(ctx)
		}
		m.change.Lock()
		m.tend(ctx)
		m.change.Unlock()
		// Every second; sooner while someone waits for a connection.
		for range 4 {
			select {
			case <-ctx.Done():
				m.change.Lock()
				defer m.change.Unlock()
				m.stopped = true
				for id := range m.conns {
					m.close(id)
				}
				return
			case <-t.C:
			}
			if m.connecting() {
				break
			}
		}
	}
}

func (m *Manager) connecting() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range m.conns {
		if c.state == Connecting {
			return true
		}
	}
	return false
}

// neededLocked are the servers rooms and tests use.
func (m *Manager) neededLocked() map[string]bool {
	needed := map[string]bool{}
	for _, r := range m.rooms {
		needed[r.server] = true
	}
	for id, c := range m.conns {
		if c.tests > 0 {
			needed[id] = true
		}
	}
	delete(needed, "")
	return needed
}

// tend opens and closes connections as they are needed and looks how they
// are. Caller holds change.
func (m *Manager) tend(ctx context.Context) {
	m.mu.Lock()
	needed := m.neededLocked()
	m.mu.Unlock()
	changed := m.closeUnused()
	for id := range needed {
		m.mu.Lock()
		c := m.conns[id]
		s := m.servers[id]
		m.mu.Unlock()
		if c != nil && c.tun != nil && c.state == Down && s != nil &&
			(s.cfg.Endpoint != c.server.cfg.Endpoint || s.cfg.PublicKey != c.server.cfg.PublicKey) {
			// Its provider's list has another address for it by now.
			m.close(id)
			c = nil
		}
		if c == nil || c.tun == nil {
			if c == nil || time.Now().After(c.retry) {
				m.open(ctx, id)
				changed = true
			}
			continue
		}
		state := c.tun.State()
		m.mu.Lock()
		was := c.state
		c.state = state
		c.loads = append(c.loads, load{time.Now(), c.tun.Received()})
		c.loads = c.loads[max(0, len(c.loads)-loadOver-1):]
		m.mu.Unlock()
		if state != was {
			changed = true
			slog.Info("vpn "+string(state), "server", id)
			if state == Up {
				m.mu.Lock()
				delete(m.failed, id)
				m.mu.Unlock()
			}
			if state == Down {
				m.hangUp(id)
				c.retry = time.Now().Add(resolveEvery)
			}
		}
		if state == Down && time.Now().After(c.retry) {
			c.retry = time.Now().Add(resolveEvery)
			ctx, cancel := context.WithTimeout(ctx, openTime)
			if err := c.tun.Resolve(ctx); err != nil {
				slog.Warn("look up a VPN's server", "server", id)
			}
			cancel()
		}
	}
	if m.moveOn() || changed {
		m.changed()
	}
}

// moveOn has rooms whose server does not answer go through another one in the
// country or city they chose. Caller holds change.
func (m *Manager) moveOn() bool {
	moving := map[*room]string{}
	m.mu.Lock()
	for _, r := range m.rooms {
		if !isPlace(r.choice) || m.stateLocked(r) != Down {
			continue
		}
		if r.server != "" {
			m.failed[r.server] = time.Now()
		}
		if next := m.bestLocked(r, r.choice, r.server); next != r.server {
			moving[r] = next
		}
	}
	m.mu.Unlock()
	for r, next := range moving {
		slog.Info("moved on to another VPN server", "from", r.server, "to", next)
		m.lead(r, next)
	}
	return len(moving) > 0
}

// open connects a server that is not. If that fails now, tend tries again.
// Caller holds change.
func (m *Manager) open(ctx context.Context, id string) {
	m.mu.Lock()
	c, s := m.conns[id], m.servers[id]
	m.mu.Unlock()
	if c != nil && c.tun != nil {
		return
	}
	if c == nil {
		c = &connection{}
	}
	err := errors.New("it is not there any more")
	var tun *Tunnel
	if s != nil {
		ctx, cancel := context.WithTimeout(ctx, openTime)
		defer cancel()
		tun, err = Open(ctx, s.cfg)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conns[id] = c
	c.server = s
	if err != nil {
		if c.state != Down {
			// Without the address: it is the error's, not for the log.
			var dns *net.DNSError
			if errors.As(err, &dns) {
				err = errors.New("the server's name was not found")
			}
			slog.Warn("open VPN", "server", id, "err", err)
		}
		c.state, c.retry = Down, time.Now().Add(retryEvery)
		return
	}
	c.tun, c.state, c.retry, c.loads = tun, Connecting, time.Time{}, nil
}

// close ends a server's connection. Caller holds change.
func (m *Manager) close(id string) {
	m.mu.Lock()
	c := m.conns[id]
	delete(m.conns, id)
	m.mu.Unlock()
	if c != nil && c.tun != nil {
		c.tun.Close()
	}
}

// closeUnused ends the connections nothing needs any more. Caller holds
// change.
func (m *Manager) closeUnused() bool {
	m.mu.Lock()
	needed := m.neededLocked()
	var unused []string
	for id := range m.conns {
		if !needed[id] {
			unused = append(unused, id)
		}
	}
	m.mu.Unlock()
	for _, id := range unused {
		m.close(id)
	}
	return len(unused) > 0
}

// hangUp ends the connections of the rooms on a server that stopped
// answering: nothing else would tell who waits on them.
func (m *Manager) hangUp(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, r := range m.rooms {
		if r.server == id {
			r.exit.Switch(way{m, id})
		}
	}
}

func (m *Manager) changed() {
	if m.Changed != nil {
		m.Changed()
	}
}

// way leads through a server as it is connected at the moment; nowhere while
// it is not.
type way struct {
	m      *Manager
	server string
}

func (w way) tunnel() (*Tunnel, error) {
	w.m.mu.Lock()
	defer w.m.mu.Unlock()
	c := w.m.conns[w.server]
	if c == nil || c.tun == nil || c.state == Down {
		return nil, egress.ErrDown
	}
	return c.tun, nil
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
		if r.choice != "" {
			return nil, errors.New("vpn: a client that is none of the rooms, while a room has a VPN")
		}
	}
	return m.stranger, nil
}

// Use switches a room to a country ("mullvad:SE"), a city
// ("mullvad:SE/Gothenburg"), a server's id or no VPN (""), and ends the connections it has open. It does not wait for the server.
func (m *Manager) Use(ctx context.Context, name, choice string) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	r := m.roomLocked(name)
	known := choice == "" || m.servers[choice] != nil || (isPlace(choice) && len(m.inPlaceLocked(choice)) > 0)
	m.mu.Unlock()
	if !known {
		return ErrNotFound
	}
	if choice == r.choice {
		m.goNearer(r)
		return nil
	}
	if err := m.store.SetRoomVPN(ctx, name, choice); err != nil {
		return err
	}
	m.switchRoom(r, choice)
	// What the room opened while it was not recognised.
	m.stranger.Switch(egress.Direct)
	m.closeUnused()
	m.changed()
	return nil
}

// goNearer has a room that is switched to the same place again go through a
// server there that was tested to be nearer. Caller holds change.
func (m *Manager) goNearer(r *room) {
	if !isPlace(r.choice) {
		return
	}
	m.mu.Lock()
	next := m.bestLocked(r, r.choice, "")
	ping, was := m.measured[next].Ping, m.measured[r.server].Ping
	m.mu.Unlock()
	if next == r.server || ping == 0 || (was > 0 && was <= ping) {
		return
	}
	m.lead(r, next)
	m.closeUnused()
	m.changed()
}

// switchRoom has a room go out another way from now on. Caller holds change.
func (m *Manager) switchRoom(r *room, choice string) {
	m.mu.Lock()
	r.choice = choice
	server := choice
	if isPlace(choice) {
		server = m.bestLocked(r, choice, "")
	}
	m.mu.Unlock()
	m.lead(r, server)
}

// lead has a room go out through a server, or without one (""). It is open
// already when the room's next connections come. Caller holds change.
func (m *Manager) lead(r *room, server string) {
	m.mu.Lock()
	r.server = server
	m.mu.Unlock()
	if r.choice == "" {
		r.exit.Switch(egress.Direct)
		return
	}
	r.exit.Switch(way{m, server})
	if server != "" {
		m.open(context.Background(), server)
	}
}

// stateLocked is how a room's way out is.
func (m *Manager) stateLocked(r *room) State {
	if r.choice == "" {
		return ""
	}
	if c := m.conns[r.server]; c != nil {
		return c.state
	}
	if m.servers[r.server] == nil {
		return Down
	}
	return Connecting
}

func cleanName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 64 || strings.ContainsFunc(name, unicode.IsControl) {
		return "", &BadRequest{"Give the VPN a name of at most 64 characters."}
	}
	return name, nil
}

// Add saves a WireGuard config under a name. One of Mullvad's is saved as
// Mullvad, with all its servers.
func (m *Manager) Add(ctx context.Context, name, config string) (Info, error) {
	name, err := cleanName(name)
	if err != nil {
		return Info{}, err
	}
	cfg, err := ParseConfig(config)
	if err != nil {
		return Info{}, &BadRequest{err.Error()}
	}
	e := &entry{VPN: store.VPN{Name: name, Config: config, Country: guessCountry(name, config)}, cfg: cfg}
	if LooksLikeMullvad(cfg) {
		relays, err := m.loadRelays(ctx)
		if err != nil {
			slog.Warn("load Mullvad's servers", "err", err)
			return Info{}, &BadRequest{"This looks like a Mullvad config, but Mullvad's list of servers could not be loaded. Try again in a moment."}
		}
		if slices.ContainsFunc(relays, func(r relay) bool { return r.PublicKey == cfg.PublicKey.String() }) {
			e.Provider, e.Country, e.Name = mullvad, "", "Mullvad"
		}
	}
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	count := len(m.vpns)
	for _, other := range m.vpns {
		if other.cfg.PrivateKey != cfg.PrivateKey {
			continue
		}
		if other.Provider != "" {
			err = &BadRequest{"This Mullvad key is saved already, with all servers."}
		} else if other.cfg.Endpoint == cfg.Endpoint && e.Provider == "" {
			// Two connections as the same client to one server end each other.
			err = &BadRequest{fmt.Sprintf("This config is saved already, as %s.", other.Name)}
		}
	}
	for n := 2; e.Provider != "" && m.nameTakenLocked(e.Name); n++ {
		e.Name = fmt.Sprintf("Mullvad %d", n) // another account
	}
	m.mu.Unlock()
	if err != nil {
		return Info{}, err
	}
	if count >= maxVPNs {
		return Info{}, &BadRequest{fmt.Sprintf("There are %d VPNs already. Remove some first.", count)}
	}
	if err := m.store.CreateVPN(ctx, &e.VPN); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	m.vpns[e.ID] = e
	m.listServersLocked()
	info := m.infoLocked(e)
	m.mu.Unlock()
	m.changed()
	return info, nil
}

func (m *Manager) nameTakenLocked(name string) bool {
	for _, e := range m.vpns {
		if strings.EqualFold(e.Name, name) {
			return true
		}
	}
	return false
}

func (m *Manager) Rename(ctx context.Context, id int64, name string) (Info, error) {
	name, err := cleanName(name)
	if err != nil {
		return Info{}, err
	}
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	e := m.vpns[id]
	m.mu.Unlock()
	if e == nil {
		return Info{}, ErrNotFound
	}
	if err := m.store.RenameVPN(ctx, id, name); err != nil {
		return Info{}, err
	}
	m.mu.Lock()
	e.Name = name
	m.listServersLocked()
	info := m.infoLocked(e)
	m.mu.Unlock()
	m.changed()
	return info, nil
}

// Remove deletes a VPN, unless one of these rooms is switched to it, or to a
// country or city only it leads to. Others (removed rooms, whose settings are kept)
// have none if they come back.
func (m *Manager) Remove(ctx context.Context, id int64, rooms []string) error {
	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	e := m.vpns[id]
	var used []string
	var moving []*room
	gone := map[string]*room{}
	for name, r := range m.rooms {
		switch {
		case isPlace(r.choice):
			list := m.inPlaceLocked(r.choice)
			if !slices.ContainsFunc(list, func(s *server) bool { return s.vpn == id }) {
				continue
			}
			if slices.ContainsFunc(list, func(s *server) bool { return s.vpn != id }) {
				if vpnOf(r.server) == id {
					moving = append(moving, r)
				}
				continue
			}
		case vpnOf(r.choice) != id:
			continue
		}
		if slices.Contains(rooms, name) {
			used = append(used, name)
		} else {
			gone[name] = r
		}
	}
	m.mu.Unlock()
	if e == nil {
		return ErrNotFound
	}
	if len(used) > 0 {
		slices.Sort(used)
		return &InUse{used}
	}
	if err := m.store.DeleteVPN(ctx, id); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.vpns, id)
	m.listServersLocked()
	for server := range m.measured {
		if vpnOf(server) == id {
			delete(m.measured, server)
		}
	}
	m.mu.Unlock()
	for name, r := range gone {
		if err := m.store.SetRoomVPN(ctx, name, ""); err != nil {
			slog.Error("forget a removed room's VPN", "err", err)
		}
		m.switchRoom(r, "")
	}
	for _, r := range moving {
		m.switchRoom(r, r.choice)
	}
	m.closeUnused()
	m.changed()
	return nil
}

// Test connects to a server, if it is not, and measures how it does from the
// inside. That takes some seconds.
func (m *Manager) Test(ctx context.Context, id string) (TestResult, error) {
	ctx, cancel := context.WithTimeout(ctx, connectTime+speedTime+10*time.Second)
	defer cancel()
	// The same connection as the rooms': a second one as the same client
	// would end it.
	m.change.Lock()
	m.mu.Lock()
	s := m.servers[id]
	m.mu.Unlock()
	if s == nil || m.stopped {
		m.change.Unlock()
		return TestResult{}, ErrNotFound
	}
	m.open(ctx, id)
	m.mu.Lock()
	c := m.conns[id]
	c.tests++
	tun := c.tun
	m.mu.Unlock()
	m.change.Unlock()

	var res TestResult
	err := ErrNoAnswer
	if tun != nil {
		first, cancel := context.WithTimeout(ctx, connectTime+5*time.Second)
		res, err = tun.outside(first, m.traceURL)
		cancel()
		if err != nil {
			if tun.State() != Up {
				err = ErrNoAnswer
			} else {
				slog.Warn("test VPN", "server", id, "err", err)
			}
		} else if res.Speed, err = tun.speed(ctx, m.speedURL); err != nil {
			slog.Warn("test a VPN's speed", "server", id, "err", err)
			err = nil // it works, as far as is known
		}
	}

	m.change.Lock()
	defer m.change.Unlock()
	m.mu.Lock()
	c.tests--
	e := m.vpns[s.vpn]
	m.mu.Unlock()
	m.closeUnused()
	if err != nil || e == nil {
		m.changed()
		return res, err
	}
	// Also when whoever asked is gone.
	ctx = context.WithoutCancel(ctx)
	m.saveMeasured(ctx, map[string]store.VPNMeasured{id: {Ping: res.Ping, Speed: res.Speed}})
	if e.Provider == "" && res.Country != "" && res.Country != e.Country {
		if err := m.store.SetVPNCountry(ctx, e.ID, res.Country); err != nil {
			return res, err
		}
		m.mu.Lock()
		e.Country = res.Country
		m.listServersLocked()
		m.mu.Unlock()
	}
	m.changed()
	return res, nil
}

// vpnOf is the id of a server's VPN; 0 if it is no server's.
func vpnOf(server string) int64 {
	id, _, _ := strings.Cut(server, "/")
	n, _ := strconv.ParseInt(id, 10, 64)
	return n
}
