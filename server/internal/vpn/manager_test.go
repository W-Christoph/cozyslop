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
	"strings"
	"testing"
	"time"

	"cozycast/internal/egress"
	"cozycast/internal/store"
	"cozycast/internal/vpn/vpntest"
)

func newManager(t *testing.T, s *store.Store) *Manager {
	t.Helper()
	m, err := NewManager(context.Background(), s)
	if err != nil {
		t.Fatal(err)
	}
	m.traceURL = "http://site.example/trace"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return m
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

func add(t *testing.T, m *Manager, s *vpntest.Server) int64 {
	t.Helper()
	info, err := m.Add(context.Background(), s.Name, s.Config)
	if err != nil {
		t.Fatal(err)
	}
	return info.ID
}

func use(t *testing.T, m *Manager, room string, id int64) {
	t.Helper()
	if err := m.Use(context.Background(), room, id); err != nil {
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
	eventually(t, "not connected", func() bool { id, state := m.Room("one"); return id == se && state == Up })

	// Switched: both through the same.
	use(t, m, "one", jp)
	if _, body := one(); body != "Japan" {
		t.Fatalf("one, switched: %q", body)
	}
	for _, info := range m.List() {
		want := map[string]string{"Sweden": "", "Japan": "one two"}[info.Name]
		if strings.Join(info.Rooms, " ") != want || (want == "") != (info.State == "") {
			t.Errorf("list: %+v", info)
		}
	}

	// The choice outlives the server.
	again := newManager(t, db)
	if id, _ := again.Room("two"); id != jp {
		t.Errorf("after a restart: %d", id)
	}
	if exit, err := again.Exit(""); err == nil {
		t.Errorf("a stranger gets out while a room has a VPN: %v", exit)
	}
	use(t, m, "one", 0)
	use(t, m, "two", 0)
	if exit, err := m.Exit(""); err != nil || exit == nil {
		t.Errorf("a stranger without VPNs: %v", err)
	}
	if id, state := m.Room("one"); id != 0 || state != "" {
		t.Errorf("without a VPN: %d %q", id, state)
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
	eventually(t, "still said to be connected", func() bool { _, state := m.Room("one"); return state == Down })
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
	if err := m.Use(ctx, "one", 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("use none: %v", err)
	}
	if info, err := m.Rename(ctx, id, "Stockholm"); err != nil || info.Name != "Stockholm" {
		t.Errorf("rename: %+v %v", info, err)
	}

	// A test connects it for that long, and remembers the country.
	res, err := m.Test(ctx, id)
	if err != nil || res != (TestResult{"198.51.100.7", "SE"}) {
		t.Fatalf("test: %+v %v", res, err)
	}
	if info := m.List()[0]; info.Country != "SE" || info.State != "" {
		t.Errorf("after the test: %+v", info)
	}
	// One a room uses stays connected.
	use(t, m, "one", id)
	if _, err := m.Test(ctx, id); err != nil {
		t.Errorf("test in use: %v", err)
	}
	if _, state := m.Room("one"); state == "" {
		t.Error("the test ended the room's connection")
	}

	var used *InUse
	if err := m.Remove(ctx, id, []string{"one"}); !errors.As(err, &used) || used.Rooms[0] != "one" {
		t.Errorf("remove in use: %v", err)
	}
	// Of a room that is gone itself, it may go.
	if err := m.Remove(ctx, id, nil); err != nil {
		t.Errorf("remove: %v", err)
	}
	if id, _ := m.Room("one"); id != 0 || len(m.List()) != 0 {
		t.Errorf("after removing: %d %v", id, m.List())
	}
}
