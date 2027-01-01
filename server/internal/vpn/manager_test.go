package vpn

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"cozycast/internal/egress"
	"cozycast/internal/store"
	"cozycast/internal/vpn/vpntest"
)

func newManager(t *testing.T, s *store.Store) *Manager {
	t.Helper()
	m, run := stoppedManager(t, s)
	run()
	return m
}

// stoppedManager does nothing before run.
func stoppedManager(t *testing.T, s *store.Store) (m *Manager, run func()) {
	t.Helper()
	m, err := NewManager(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	m.traceURL, m.speedURL = "http://site.example/trace", "http://site.example/large"
	m.relaysURL = "http://127.0.0.1:1/"
	return m, func() {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { m.Run(ctx); close(done) }()
		t.Cleanup(func() { cancel(); <-done })
	}
}

func newStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "cozycast.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// browse is a room's browser.
func browse(t *testing.T, m *Manager, room string) func() (int, string) {
	p := egress.New()
	p.Exit = func(context.Context, netip.Addr) (*egress.Exit, error) { return m.Exit(room) }
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	proxyURL, _ := url.Parse(srv.URL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}, Timeout: 20 * time.Second}
	return func() (int, string) {
		t.Helper()
		res, err := client.Get("http://site.example/")
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body)
	}
}

func add(t *testing.T, m *Manager, s *vpntest.Server) string {
	t.Helper()
	info, err := m.Add(context.Background(), s.Name, s.Config)
	if err != nil {
		t.Fatal(err)
	}
	return strconv.FormatInt(info.ID, 10)
}

func use(t *testing.T, m *Manager, room, choice string) {
	t.Helper()
	if err := m.Use(context.Background(), room, choice); err != nil {
		t.Fatal(err)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal(what)
		}
	}
}

func TestRoomsGoThroughTheirVPN(t *testing.T) {
	sweden, japan := vpntest.New(t, "Sweden", "SE"), vpntest.New(t, "Japan", "JP")
	db := newStore(t)
	m := newManager(t, db)
	se, jp := add(t, m, sweden), add(t, m, japan)
	one, two := browse(t, m, "one"), browse(t, m, "two")

	// Each its own, at the same time.
	use(t, m, "one", se)
	use(t, m, "two", jp)
	if _, body := one(); body != "Sweden" {
		t.Fatalf("one: %q", body)
	}
	if _, body := two(); body != "Japan" {
		t.Fatalf("two: %q", body)
	}
	// Names are looked up in the VPN.
	if seen := sweden.Seen(); len(seen) == 0 || seen[0] != "site.example." {
		t.Errorf("Sweden's name server was asked for %v", seen)
	}
	eventually(t, "not connected", func() bool { c := m.Room("one"); return c.Choice == se && c.State == Up })

	// Switched: both through the same.
	use(t, m, "one", jp)
	if _, body := one(); body != "Japan" {
		t.Fatalf("one, switched: %q", body)
	}
	for _, info := range m.List() {
		want := map[string]string{"Sweden": "", "Japan": "one two"}[info.Name]
		var rooms []string
		for _, use := range info.Uses {
			rooms = append(rooms, use.Room)
		}
		if strings.Join(rooms, " ") != want {
			t.Errorf("list: %+v", info)
		}
	}

	// The choice outlives the server.
	again := newManager(t, db)
	if c := again.Room("two"); c.Choice != jp {
		t.Errorf("after a restart: %q", c.Choice)
	}
	if exit, err := again.Exit(""); err == nil {
		t.Errorf("a stranger gets out while a room has a VPN: %v", exit)
	}
	use(t, m, "one", "")
	use(t, m, "two", "")
	if exit, err := m.Exit(""); err != nil || exit == nil {
		t.Errorf("a stranger without VPNs: %v", err)
	}
	if c := m.Room("one"); c.Choice != "" || c.State != "" {
		t.Errorf("without a VPN: %+v", c)
	}
}

// The server of a room's VPN goes away: the room has no internet, and says
// so, rather than go out without it.
func TestDeadVPNIsNotBypassed(t *testing.T) {
	was := answerTime
	answerTime = 300 * time.Millisecond
	t.Cleanup(func() { answerTime = was }) // after the manager's end
	sweden := vpntest.New(t, "Sweden", "SE")
	m := newManager(t, newStore(t))
	page := browse(t, m, "one")
	id := add(t, m, sweden)
	use(t, m, "one", id)
	if _, body := page(); body != "Sweden" {
		t.Fatalf("at first: %q", body)
	}
	sweden.Stop()
	// Over the connection kept from before, which nothing says is dead.
	status, body := page()
	if status != http.StatusBadGateway {
		t.Fatalf("with a dead VPN: %d %q", status, body)
	}
	eventually(t, "still said to be connected", func() bool { return m.Room("one").State == Down })
	began := time.Now()
	if status, body := page(); status != http.StatusBadGateway || body != "The room's VPN is not connected.\n" || time.Since(began) > time.Second {
		t.Errorf("once known: %d %q after %s", status, body, time.Since(began))
	}
}

func TestManage(t *testing.T) {
	ctx := context.Background()
	sweden, japan := vpntest.New(t, "Sweden", "SE"), vpntest.New(t, "Japan", "JP")
	m := newManager(t, newStore(t))
	id := add(t, m, sweden)

	var bad *BadRequest
	if _, err := m.Add(ctx, "Copy", sweden.Config); !errors.As(err, &bad) || !strings.Contains(bad.Message, "Sweden") {
		t.Errorf("the same config twice: %v", err)
	}
	if _, err := m.Add(ctx, "sweden", japan.Config); !errors.Is(err, store.ErrVPNExists) {
		t.Errorf("the same name twice: %v", err)
	}
	if _, err := m.Add(ctx, " ", japan.Config); !errors.As(err, &bad) {
		t.Errorf("no name: %v", err)
	}
	if _, err := m.Rename(ctx, 99, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("rename none: %v", err)
	}
	if err := m.Use(ctx, "one", "99"); !errors.Is(err, ErrNotFound) {
		t.Errorf("use none: %v", err)
	}
	if info, err := m.Rename(ctx, vpnOf(id), "Stockholm"); err != nil || info.Name != "Stockholm" {
		t.Errorf("rename: %+v %v", info, err)
	}

	// A test connects it for that long, and remembers the country.
	res, err := m.Test(ctx, id)
	if err != nil || res.Address != "198.51.100.7" || res.Country != "SE" || res.Ping == 0 || res.Speed == 0 {
		t.Fatalf("test: %+v %v", res, err)
	}
	if info := m.List()[0]; info.Country != "SE" || info.Ping == 0 || info.Speed == 0 || len(m.conns) != 0 {
		t.Errorf("after the test: %+v", info)
	}
	// One a room uses stays connected.
	use(t, m, "one", id)
	if _, err := m.Test(ctx, id); err != nil {
		t.Errorf("test in use: %v", err)
	}
	eventually(t, "the test ended the room's connection", func() bool { return m.Room("one").State == Up })

	var used *InUse
	if err := m.Remove(ctx, vpnOf(id), []string{"one"}); !errors.As(err, &used) || used.Rooms[0] != "one" {
		t.Errorf("remove in use: %v", err)
	}
	// Of a room that is gone itself, it may go.
	if err := m.Remove(ctx, vpnOf(id), nil); err != nil {
		t.Errorf("remove: %v", err)
	}
	if c := m.Room("one"); c.Choice != "" || len(m.List()) != 0 {
		t.Errorf("after removing: %+v %v", c, m.List())
	}
}
