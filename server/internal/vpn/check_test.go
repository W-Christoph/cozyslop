package vpn

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"cozycast/internal/vpn/vpntest"
)

func TestCheck(t *testing.T) {
	was := checkEvery
	checkEvery = 10 * time.Millisecond
	t.Cleanup(func() { checkEvery = was }) // after the manager's end
	sweden := vpntest.New(t, "Sweden", "SE")
	m := newManager(t, newStore(t))
	ctx := context.Background()
	var told []Check
	check := func() error {
		told = nil
		return m.Check(ctx, "one", func(_ string, c Check) { told = append(told, c) })
	}
	id := add(t, m, sweden)
	if err := check(); !errors.Is(err, ErrNoAnswer) {
		t.Fatalf("without a VPN: %v", err)
	}
	use(t, m, "one", id)
	page := browse(t, m, "one")
	page()
	eventually(t, "not connected", func() bool { return m.Room("one").State == Up })

	// A sound connection loses nothing; the packets dropped on the way back
	// are the ones counted, and no others.
	for _, tt := range []struct{ every, lost int }{{0, 0}, {25, 8}} {
		sweden.DropEvery(tt.every)
		if err := check(); err != nil {
			t.Fatal(err)
		}
		last, lost := told[len(told)-1], 0
		for _, n := range last.Lost {
			lost += n
		}
		if len(told) != checkSteps || len(last.Lost) != checkSteps || !last.Done || last.Ping == 0 || lost != tt.lost {
			t.Errorf("dropping every %d: told %d times, lost %d, at last %+v", tt.every, len(told), lost, last)
		}
	}
	sweden.DropEvery(0)
	if m.Room("one").Server.Ping == 0 {
		t.Error("the ping is not kept")
	}

	// Switched off in the middle: it ends, and so does the connection.
	began := make(chan struct{}, checkSteps)
	done := make(chan error)
	go func() { done <- m.Check(ctx, "one", func(string, Check) { began <- struct{}{} }) }()
	<-began
	use(t, m, "one", "")
	if err := <-done; err != nil {
		t.Errorf("switched off: %v", err)
	}
	m.mu.Lock()
	if len(m.conns) != 0 {
		t.Errorf("%d connections left", len(m.conns))
	}
	m.mu.Unlock()

	// Whoever asked is gone.
	use(t, m, "one", id)
	page()
	eventually(t, "not connected", func() bool { return m.Room("one").State == Up })
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if err := m.Check(gone, "one", func(string, Check) {}); !errors.Is(err, context.Canceled) {
		t.Errorf("asked for by nobody: %v", err)
	}
}

func TestCheckFindsNameServer(t *testing.T) {
	sweden := vpntest.New(t, "Sweden", "SE")
	cfg, err := ParseConfig(sweden.Config)
	if err != nil {
		t.Fatal(err)
	}
	nobody, good := netip.MustParseAddr("10.64.0.99"), cfg.DNS[0]
	cfg.DNS = []netip.Addr{nobody, good}
	tun, err := Open(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer tun.Close()
	if server, err := tun.nameServer(); err != nil || server != good {
		t.Errorf("found %v %v", server, err)
	}
	tun.cfg.DNS = []netip.Addr{nobody}
	if _, err := tun.nameServer(); !errors.Is(err, ErrNoNames) {
		t.Errorf("nobody: %v", err)
	}
}
