package vpn

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"time"

	"cozycast/internal/store"
)

// server is one a room can be switched to: a config's own, or one on its
// provider's list.
type server struct {
	id      string // as in store: "3", or "4/se-sto-wg-001"
	vpn     int64
	service string // "mullvad", "proton" or "other"
	name    string
	country string // "" if unknown
	city    string // "" if unknown
	line    int    // as in ServerInfo
	cfg     Config
}

// ServerInfo is a server as people see it.
type ServerInfo struct {
	ID      string `json:"id"`
	Service string `json:"service"` // "mullvad", "proton" or "other"
	Name    string `json:"name"`
	Country string `json:"country"` // like "SE"; "" if unknown
	City    string `json:"city"`    // "" if unknown
	Line    int    `json:"line"`    // Gbit/s it is connected to the internet with; 0 = unknown
	Ping    int    `json:"ping"`    // ms; 0 = not measured
	Speed   int64  `json:"speed"`   // bit/s; 0 = not measured
}

// Country is what there is in one.
type Country struct {
	Code    string   `json:"code"`
	Servers int      `json:"servers"`
	Cities  []string `json:"cities"`
	Name    string   `json:"name"`  // its server's, if it has only one
	Ping    int      `json:"ping"`  // ms, of the nearest measured; 0 = none was
	Speed   int64    `json:"speed"` // bit/s, of the fastest measured; 0 = none was
}

// Choices is what a room can be switched to and what it is.
type Choices struct {
	Choice   string      // "" = no VPN
	State    State       // "" without one
	Server   *ServerInfo // the one its choice came to; nil if there is none any more
	Services []Service   // by id
}

// Service is what there is of a VPN service.
type Service struct {
	ID        string       `json:"id"`        // "mullvad", "proton" or "other"
	Servers   int          `json:"servers"`   // how many
	Countries []Country    `json:"countries"` // by code
	Unsorted  []ServerInfo `json:"unsorted"`  // whose country is not known
}

// Use is a room's use of a VPN.
type Use struct {
	Room   string     `json:"room"`
	Server ServerInfo `json:"server"`
	State  State      `json:"state"`
	Load   int64      `json:"load"` // bit/s coming in now
}

// Info is a VPN without its secrets.
type Info struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Service   string `json:"service"`   // "mullvad", "proton" or "other"
	Provider  string `json:"provider"`  // "mullvad" if it leads to all its servers, or "" for a config's one
	Server    string `json:"server"`    // host:port; "" with a provider
	Country   string `json:"country"`   // like "SE"; "" if unknown, or with a provider
	Ping      int    `json:"ping"`      // ms; 0 = not measured, or with a provider
	Speed     int64  `json:"speed"`     // bit/s; likewise
	Servers   int    `json:"servers"`   // how many there are
	Countries int    `json:"countries"` // and in how many
	ListedAt  int64  `json:"listedAt"`  // when the provider's list was loaded, unix seconds; 0 without one
	Uses      []Use  `json:"uses"`
}

// listServersLocked brings servers up to date with the VPNs and their
// providers' lists.
func (m *Manager) listServersLocked() {
	m.servers = map[string]*server{}
	for _, e := range m.vpns {
		id := strconv.FormatInt(e.ID, 10)
		switch {
		case e.broken:
		case e.Provider == mullvad:
			for _, r := range m.relays {
				s := &server{id: id + "/" + r.Name, vpn: e.ID, service: mullvad, name: r.Name, country: r.Country, city: r.City, line: r.Line, cfg: e.cfg.at(r)}
				m.servers[s.id] = s
			}
		default:
			m.servers[id] = &server{id: id, vpn: e.ID, service: e.service(), name: e.Name, country: e.Country, cfg: e.cfg}
		}
	}
}

// place is where a service has servers: a country ("mullvad:SE") or a city
// ("mullvad:SE/Gothenburg"). Without a country it is all of the service
// ("mullvad:"), which can be tested but not switched to.
type place struct{ service, country, city string }

func parsePlace(text string) (place, bool) {
	service, where, ok := strings.Cut(text, ":")
	country, city, one := strings.Cut(where, "/")
	if !ok || (where != "" && !isCountry(country)) || (one && city == "") {
		return place{}, false
	}
	return place{service, country, city}, true
}

// isPlace tells a choice that leaves the server open from a server's id.
func isPlace(choice string) bool {
	p, ok := parsePlace(choice)
	return ok && p.country != ""
}

func (p place) has(s *server) bool {
	return s.service == p.service && (p.country == "" || s.country == p.country) && (p.city == "" || s.city == p.city)
}

func (m *Manager) inPlaceLocked(text string) []*server {
	p, ok := parsePlace(text)
	if !ok {
		return nil
	}
	var list []*server
	for _, s := range m.servers {
		if p.has(s) {
			list = append(list, s)
		}
	}
	return list
}

func (m *Manager) serverInfoLocked(s *server) ServerInfo {
	measured := m.measured[s.id]
	return ServerInfo{ID: s.id, Service: s.service, Name: s.name, Country: s.country, City: s.city, Line: s.line, Ping: measured.Ping, Speed: measured.Speed}
}

func byPlace(a, b ServerInfo) int {
	if c := strings.Compare(a.City, b.City); c != 0 {
		return c
	}
	return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
}

// Room is what a room can be switched to and what it is.
func (m *Manager) Room(name string) Choices {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := Choices{Services: []Service{}}
	if r := m.rooms[name]; r != nil && r.choice != "" {
		c.Choice, c.State = r.choice, m.stateLocked(r)
		if s := m.servers[r.server]; s != nil {
			info := m.serverInfoLocked(s)
			c.Server = &info
		}
	}
	services := map[string]*Service{}
	countries := map[place]*Country{}
	for _, s := range m.servers {
		of := services[s.service]
		if of == nil {
			of = &Service{ID: s.service, Countries: []Country{}, Unsorted: []ServerInfo{}}
			services[s.service] = of
		}
		of.Servers++
		if s.country == "" {
			of.Unsorted = append(of.Unsorted, m.serverInfoLocked(s))
			continue
		}
		at := place{service: s.service, country: s.country}
		in := countries[at]
		if in == nil {
			in = &Country{Code: s.country, Name: s.name, Cities: []string{}}
			countries[at] = in
		}
		if in.Servers++; in.Servers > 1 {
			in.Name = ""
		}
		if s.city != "" && !slices.Contains(in.Cities, s.city) {
			in.Cities = append(in.Cities, s.city)
		}
		measured := m.measured[s.id]
		if measured.Ping > 0 && (in.Ping == 0 || measured.Ping < in.Ping) {
			in.Ping = measured.Ping
		}
		in.Speed = max(in.Speed, measured.Speed)
	}
	for at, in := range countries {
		slices.Sort(in.Cities)
		services[at.service].Countries = append(services[at.service].Countries, *in)
	}
	for _, id := range slices.Sorted(maps.Keys(services)) {
		of := services[id]
		slices.SortFunc(of.Countries, func(a, b Country) int { return strings.Compare(a.Code, b.Code) })
		slices.SortFunc(of.Unsorted, byPlace)
		c.Services = append(c.Services, *of)
	}
	return c
}

// In lists the servers of a place, as in Choices.Choice.
func (m *Manager) In(place string) []ServerInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := []ServerInfo{}
	for _, s := range m.inPlaceLocked(place) {
		list = append(list, m.serverInfoLocked(s))
	}
	slices.SortFunc(list, byPlace)
	return list
}

// Servers lists those a VPN leads to.
func (m *Manager) Servers(id int64) []ServerInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := []ServerInfo{}
	for _, s := range m.servers {
		if s.vpn == id {
			list = append(list, m.serverInfoLocked(s))
		}
	}
	slices.SortFunc(list, func(a, b ServerInfo) int {
		if c := strings.Compare(a.Country, b.Country); c != 0 {
			return c
		}
		return byPlace(a, b)
	})
	return list
}

func (m *Manager) infoLocked(e *entry) Info {
	info := Info{ID: e.ID, Name: e.Name, Service: e.service(), Provider: e.Provider, Uses: []Use{}}
	countries := map[string]bool{}
	for _, s := range m.servers {
		if s.vpn == e.ID {
			info.Servers++
			countries[s.country] = true
		}
	}
	info.Countries = len(countries)
	if e.Provider != "" {
		info.ListedAt = m.relaysAt.Unix()
	} else {
		measured := m.measured[strconv.FormatInt(e.ID, 10)]
		info.Server, info.Country, info.Ping, info.Speed = e.cfg.Endpoint, e.Country, measured.Ping, measured.Speed
	}
	for _, name := range slices.Sorted(maps.Keys(m.rooms)) {
		r := m.rooms[name]
		if s := m.servers[r.server]; s != nil && s.vpn == e.ID {
			use := Use{Room: name, Server: m.serverInfoLocked(s), State: m.stateLocked(r)}
			if c := m.conns[s.id]; c != nil && len(c.loads) > 1 {
				first, last := c.loads[0], c.loads[len(c.loads)-1]
				use.Load = int64(float64(last.received-first.received) * 8 / last.at.Sub(first.at).Seconds())
			}
			info.Uses = append(info.Uses, use)
		}
	}
	return info
}

// List is all VPNs: those with many servers first, then by name.
func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]Info, 0, len(m.vpns))
	for _, e := range m.vpns {
		list = append(list, m.infoLocked(e))
	}
	slices.SortFunc(list, func(a, b Info) int {
		if (a.Provider != "") != (b.Provider != "") {
			return strings.Compare(b.Provider, a.Provider)
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return list
}

const (
	maxPings = 30 // in one city; of a country or service, one in each city
	// What stopped answering is left out for so long, or if nothing else is
	// left, at least for so long.
	failedFor = 10 * time.Minute
	tryAgain  = time.Minute
)

// bestLocked is the server of a place for a room: the nearest of those that
// were tested, or any if none was. now is the one that stopped answering, and
// the answer if there is no other to try.
func (m *Manager) bestLocked(r *room, place, now string) string {
	for _, other := range m.rooms {
		// Another room is on one already.
		if other != r && other.choice == place && other.server != now {
			if c := m.conns[other.server]; c != nil && c.state == Up {
				return other.server
			}
		}
	}
	all := m.inPlaceLocked(place)
	var good []*server
	longest := ""
	for _, s := range all {
		at, failed := m.failed[s.id]
		switch {
		case !failed || time.Since(at) > failedFor:
			good = append(good, s)
		case time.Since(at) > tryAgain && (longest == "" || at.Before(m.failed[longest])):
			longest = s.id
		}
	}
	switch {
	case len(good) > 0:
		best := good[rand.IntN(len(good))]
		for _, s := range good {
			ping, least := m.measured[s.id].Ping, m.measured[best.id].Ping
			if ping > 0 && (least == 0 || ping < least) {
				best = s
			}
		}
		return best.id
	case longest != "":
		return longest
	case now != "" || len(all) == 0:
		return now
	}
	return all[0].id
}

func (m *Manager) savePings(times map[string]time.Duration) {
	list := map[string]store.VPNMeasured{}
	m.mu.Lock()
	for id, took := range times {
		list[id] = store.VPNMeasured{Ping: int(took.Milliseconds())}
		delete(m.failed, id)
	}
	m.mu.Unlock()
	m.saveMeasured(context.Background(), list)
}

// saveMeasured remembers how servers did; what was not measured this time
// stays.
func (m *Manager) saveMeasured(ctx context.Context, list map[string]store.VPNMeasured) {
	m.mu.Lock()
	for id, now := range list {
		if m.servers[id] == nil {
			delete(list, id)
			continue
		}
		was := m.measured[id]
		if now.Ping == 0 {
			now.Ping = was.Ping
		}
		if now.Speed == 0 {
			now.Speed = was.Speed
		}
		now.At = time.Now().Unix()
		list[id], m.measured[id] = now, now
	}
	m.mu.Unlock()
	if err := m.store.SaveVPNMeasured(ctx, list); err != nil {
		slog.Warn("save VPN measurements", "err", err)
	}
}

// Ping measures how far the servers of a place are: in a city (or a country
// with no more than one) up to maxPings, otherwise one in each city. Nothing
// does that unless someone asks.
func (m *Manager) Ping(ctx context.Context, place string) {
	m.mu.Lock()
	list := m.inPlaceLocked(place)
	m.mu.Unlock()
	m.pingSome(ctx, list)
}

// PingAll does that for all VPNs.
func (m *Manager) PingAll(ctx context.Context) {
	m.mu.Lock()
	list := slices.Collect(maps.Values(m.servers))
	m.mu.Unlock()
	m.pingSome(ctx, list)
}

func (m *Manager) pingSome(ctx context.Context, list []*server) {
	targets := m.sample(list)
	times := map[string]time.Duration{}
	for a := range ping(ctx, targets) {
		times[a.id] = a.took
	}
	m.savePings(times)
	m.changed()
}

// sample is which of the servers to ping. Not the ones in use (ping).
func (m *Manager) sample(list []*server) []target {
	m.mu.Lock()
	list = slices.DeleteFunc(slices.Clone(list), func(s *server) bool { return m.conns[s.id] != nil })
	m.mu.Unlock()
	rand.Shuffle(len(list), func(i, j int) { list[i], list[j] = list[j], list[i] })
	type city struct {
		vpn           int64
		country, name string
	}
	cities := map[city]bool{}
	var all, one []target
	for _, s := range list {
		t, at := target{s.id, s.cfg}, city{s.vpn, s.country, s.city}
		all = append(all, t)
		if !cities[at] {
			cities[at] = true
			one = append(one, t)
		}
	}
	if len(one) > 1 {
		return one
	}
	return all[:min(maxPings, len(all))]
}

// loadRelays is Mullvad's list of servers, loaded if it is not from today.
func (m *Manager) loadRelays(ctx context.Context) ([]relay, error) {
	m.mu.Lock()
	list, at := m.relays, m.relaysAt
	m.mu.Unlock()
	if len(list) > 0 && time.Since(at) < listFresh {
		return list, nil
	}
	fresh, err := fetchRelays(ctx, m.relaysURL)
	if err != nil {
		if len(list) > 0 {
			return list, nil
		}
		return nil, err
	}
	data, err := json.Marshal(fresh)
	if err != nil {
		return nil, err
	}
	if err := m.store.SaveVPNList(ctx, mullvad, string(data)); err != nil {
		return nil, err
	}
	m.change.Lock()
	m.mu.Lock()
	m.relays, m.relaysAt = fresh, time.Now()
	m.listServersLocked()
	m.mu.Unlock()
	m.change.Unlock()
	return fresh, nil
}

// freshenRelays loads the list again if a VPN needs it and it is old.
func (m *Manager) freshenRelays(ctx context.Context) {
	m.mu.Lock()
	needed := false
	for _, e := range m.vpns {
		needed = needed || e.Provider == mullvad
	}
	m.mu.Unlock()
	if !needed {
		return
	}
	if _, err := m.loadRelays(ctx); err != nil {
		slog.Warn("load Mullvad's servers", "err", err)
	}
	m.changed()
}
