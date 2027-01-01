package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozycast/internal/store"
	"cozycast/internal/tunnel"
	"cozycast/internal/vpn/vpntest"
)

// service is a VPN service like Mullvad: a list of servers that all know the
// client by one key.
type service struct {
	servers map[string]*vpntest.Server
	config  string // of se-1
}

func newService(t *testing.T, m *Manager) *service {
	t.Helper()
	key, err := tunnel.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	s := &service{servers: map[string]*vpntest.Server{}}
	endpoints := map[string]string{}
	type listed = map[string]any
	list := []listed{{"hostname": "se-off", "country_code": "se", "city_name": "Malmö", "active": false, "ipv4_addr_in": "127.0.0.1", "pubkey": keyB}}
	for _, place := range [][3]string{{"se-1", "se", "Stockholm"}, {"se-2", "se", "Gothenburg"}, {"jp-1", "jp", "Tokyo"}} {
		server := vpntest.NewFor(t, key, place[0], strings.ToUpper(place[1]))
		s.servers[place[0]], endpoints[place[0]] = server, server.Endpoint
		list = append(list, listed{"hostname": place[0], "country_code": place[1], "city_name": place[2], "active": true,
			"ipv4_addr_in": "127.0.0.1", "pubkey": server.PublicKey.String(), "network_port_speed": 10})
	}
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(list) }))
	t.Cleanup(web.Close)
	m.relaysURL = web.URL
	was := relayEndpoint
	relayEndpoint = func(r relay, _ string) string { return endpoints[r.Name] }
	t.Cleanup(func() { relayEndpoint = was })
	s.config = s.servers["se-1"].Config
	return s
}

// One config of Mullvad's leads to all its servers, and a country to one that
// answers.
func TestOneConfigEveryCountry(t *testing.T) {
	ctx := context.Background()
	// The service's cleanup has to come after the manager's end.
	db := newStore(t)
	m, run := stoppedManager(t, db)
	s := newService(t, m)
	run()
	info, err := m.Add(ctx, "se-sto-wg-001", s.config)
	if err != nil {
		t.Fatal(err)
	}
	if info.Name != "Mullvad" || info.Provider != mullvad || info.Servers != 3 || info.Countries != 2 || info.ListedAt == 0 {
		t.Fatalf("added: %+v", info)
	}
	var bad *BadRequest
	if _, err := m.Add(ctx, "jp", s.servers["jp-1"].Config); !errors.As(err, &bad) {
		t.Errorf("the same key again: %v", err)
	}
	services := m.Room("one").Services
	if len(services) != 1 || services[0].ID != mullvad || services[0].Servers != 3 || len(services[0].Countries) != 2 {
		t.Fatalf("services: %+v", services)
	}
	if line := m.Servers(info.ID)[0].Line; line != 10 {
		t.Errorf("line of %d Gbit/s", line)
	}
	if jp, se := services[0].Countries[0], services[0].Countries[1]; jp.Code != "JP" || jp.Name != "jp-1" || se.Servers != 2 || se.Name != "" || len(se.Cities) != 2 {
		t.Fatalf("countries: %+v %+v", jp, se)
	}

	// Nothing is measured before someone asks.
	pings := func() (known string) {
		for _, server := range m.Servers(info.ID) {
			if server.Ping > 0 {
				known += server.Name + " "
			}
		}
		return known
	}
	page := browse(t, m, "one")
	use(t, m, "one", "mullvad:SE")
	page()
	use(t, m, "one", "")
	if got := pings(); got != "" {
		t.Errorf("measured unasked: %s", got)
	}
	measure := func(place string) {
		// A server takes no second greeting from the same client within 20 ms.
		time.Sleep(50 * time.Millisecond)
		m.Ping(ctx, place)
	}
	measure("mullvad:SE/Gothenburg")
	if got := pings(); got != "se-2 " {
		t.Errorf("after Gothenburg's: %s", got)
	}
	// What was tested is taken before what was not.
	use(t, m, "one", "mullvad:SE")
	if _, body := page(); body != "se-2" {
		t.Errorf("the only one tested: %q", body)
	}
	use(t, m, "one", "")
	measure("mullvad:")
	if got := pings(); got != "jp-1 se-2 se-1 " {
		t.Errorf("after all: %s", got)
	}

	use(t, m, "one", "mullvad:JP")
	if _, body := page(); body != "jp-1" {
		t.Fatalf("Japan: %q", body)
	}
	up := func() bool { return m.Room("one").State == Up }
	eventually(t, "Japan is not connected", up) // and so a server to share
	use(t, m, "one", "mullvad:SE")
	_, first := page()
	if first != "se-1" && first != "se-2" {
		t.Fatalf("Sweden: %q", first)
	}
	if c := m.Room("one"); c.Choice != "mullvad:SE" || c.Server == nil || c.Server.Name != first {
		t.Errorf("Sweden is %+v", c)
	}
	// The same again: a nearer one, if a test found one since.
	m.mu.Lock()
	other := m.servers[map[string]string{"se-1": vpnID(info) + "/se-2", "se-2": vpnID(info) + "/se-1"}[first]]
	m.measured[m.rooms["one"].server] = store.VPNMeasured{Ping: 50}
	m.measured[other.id] = store.VPNMeasured{Ping: 60}
	m.mu.Unlock()
	use(t, m, "one", "mullvad:SE")
	if _, body := page(); body != first {
		t.Errorf("went further away, to %q", body)
	}
	eventually(t, "not connected", up)
	m.mu.Lock()
	m.measured[other.id] = store.VPNMeasured{Ping: 40}
	m.mu.Unlock()
	use(t, m, "one", "mullvad:SE")
	if _, body := page(); body != other.name {
		t.Errorf("did not go nearer: %q", body)
	}
	// Another room there shares the connection.
	eventually(t, "not connected", up)
	use(t, m, "two", "mullvad:SE")
	if c := m.Room("two"); c.Server.Name != other.name {
		t.Errorf("the other room is on %s", c.Server.Name)
	}
	use(t, m, "two", "")
	// One server and no other.
	server := m.In("mullvad:SE")[0]
	use(t, m, "one", server.ID)
	if _, body := page(); body != server.Name {
		t.Errorf("%s: %q", server.Name, body)
	}
	use(t, m, "one", "mullvad:SE/Gothenburg")
	if _, body := page(); body != "se-2" {
		t.Errorf("Gothenburg: %q", body)
	}
	for _, nowhere := range []string{"mullvad:FR", "mullvad:SE/", "mullvad:SE/Tokyo", "mullvad:SE/Malmö", "mullvad:", "proton:SE", "SE"} {
		if err := m.Use(ctx, "one", nowhere); !errors.Is(err, ErrNotFound) {
			t.Errorf("no servers in %s: %v", nowhere, err)
		}
	}
	res, err := m.Test(ctx, m.In("mullvad:JP")[0].ID)
	if err != nil || res.Country != "JP" {
		t.Errorf("test: %+v %v", res, err)
	}

	// A country goes with the last VPN that leads there.
	var used *InUse
	use(t, m, "one", "mullvad:SE")
	if err := m.Remove(ctx, info.ID, []string{"one"}); !errors.As(err, &used) {
		t.Errorf("remove in use: %v", err)
	}

	// All of it is there after a restart, without the list's website.
	again, run := stoppedManager(t, db)
	again.relaysURL = "http://127.0.0.1:1/"
	use(t, m, "one", "")
	if got := again.Room("one"); got.Choice != "mullvad:SE" || got.State != Connecting || len(got.Services) != 1 {
		t.Errorf("after a restart: %+v", got)
	}
	run()
	eventually(t, "not connected after a restart", func() bool { return again.Room("one").State == Up })

	// The room itself was removed: it does not keep the VPN.
	if err := again.Remove(ctx, info.ID, nil); err != nil {
		t.Fatal(err)
	}
	if chosen, err := db.RoomVPNs(ctx); err != nil || len(chosen) != 0 {
		t.Errorf("choices left: %v %v", chosen, err)
	}
}

func vpnID(info Info) string { return strconv.FormatInt(info.ID, 10) }

// A server of the chosen country stops answering: the room goes on through
// another, and is never without the VPN.
func TestDeadServerIsReplaced(t *testing.T) {
	was := answerTime
	answerTime = 300 * time.Millisecond
	t.Cleanup(func() { answerTime = was })
	m, run := stoppedManager(t, newStore(t))
	s := newService(t, m)
	run()
	if _, err := m.Add(context.Background(), "x", s.config); err != nil {
		t.Fatal(err)
	}
	page := browse(t, m, "one")
	use(t, m, "one", "mullvad:SE")
	_, first := page()
	other := map[string]string{"se-1": "se-2", "se-2": "se-1"}[first]
	if other == "" {
		t.Fatalf("Sweden: %q", first)
	}
	s.servers[first].Stop()
	page() // notices
	eventually(t, "it did not move on", func() bool { c := m.Room("one"); return c.State == Up && c.Server.Name == other })
	if _, body := page(); body != other {
		t.Errorf("after moving on: %q", body)
	}
	// The last one, too: there is no other, and no way around.
	s.servers[other].Stop()
	page()
	eventually(t, "still said to be connected", func() bool { return m.Room("one").State == Down })
	if status, body := page(); status != http.StatusBadGateway {
		t.Errorf("with both dead: %d %q", status, body)
	}
}

func TestGuessCountry(t *testing.T) {
	for _, tt := range []struct{ name, config, want string }{
		{"wg-JP-FREE-30", "", "JP"},
		{"CozyCast-US-US-FREE-82", "", "US"},
		{"wg-US-CA-34", "", "US"},
		{"wg-CH-SE-1", "", "SE"},
		{"whatever", "[Peer]\n# NL-FREE#12\nPublicKey = x", "NL"},
		{"MY VPN", "", ""},
		{"home", "", ""},
	} {
		if got := guessCountry(tt.name, tt.config); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestParseRelays(t *testing.T) {
	good := `{"hostname":"se-1","country_code":"se","city_name":"Stockholm","active":true,"ipv4_addr_in":"192.0.2.1","pubkey":"` + keyB + `"}`
	list, err := parseRelays([]byte(`[` + good + `,{"hostname":"a/b","country_code":"se","active":true,"ipv4_addr_in":"192.0.2.1","pubkey":"` + keyB + `"},{"hostname":"x","country_code":"se","active":true,"ipv4_addr_in":"no","pubkey":"no"}]`))
	if err != nil || len(list) != 1 || list[0].Country != "SE" {
		t.Errorf("%+v %v", list, err)
	}
	for _, bad := range []string{"[]", "<html>"} {
		if _, err := parseRelays([]byte(bad)); err == nil {
			t.Errorf("%s is a list", bad)
		}
	}
	// A config over IPv6 stays on it.
	r := relay{IPv4: "192.0.2.1", IPv6: "2001:db8::1"}
	if got := relayEndpoint(r, "[2001:db8::9]:51820"); got != "[2001:db8::1]:51820" {
		t.Error(got)
	}
	if got := relayEndpoint(r, "192.0.2.9:53"); got != "192.0.2.1:53" {
		t.Error(got)
	}
}
