package node

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozycast/internal/tunnel"
)

// Without a scheme the agent speaks HTTPS only: blocking HTTPS must not get
// it to pair over plain HTTP.
func TestNoFallbackToPlainHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("asked over plain HTTP: %s %s", r.Method, r.URL)
		http.Error(w, "{}", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")
	var out bytes.Buffer
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if err := Run(ctx, Config{Hub: host, Name: "home", StateDir: t.TempDir(), Out: &out, RetryEvery: 5 * time.Millisecond}); err == nil {
		t.Fatal("paired")
	}
	if n := strings.Count(out.String(), "give its address as http://"+host); n != 1 {
		t.Errorf("the hint came %d times:\n%s", n, &out)
	}
}

func TestHubURL(t *testing.T) {
	for in, want := range map[string]string{
		"cozy.example.com":     "https://cozy.example.com",
		" cozy.example.com/ ":  "https://cozy.example.com",
		"http://203.0.113.10/": "http://203.0.113.10",
		"https://a.example":    "https://a.example",
	} {
		if got := hubURL(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// Another server's address does nothing on a paired computer: say so, and
// what does.
func TestOtherHubIsNamed(t *testing.T) {
	for hub, told := range map[string]bool{"": false, "old.example/": false, "new.example": true} {
		dir := t.TempDir()
		// Without the server's key it stops right after.
		if err := saveState(dir, state{Hub: "https://old.example", Address: "10.77.0.2"}); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		if err := Run(context.Background(), Config{Hub: hub, StateDir: dir, Out: &out}); err == nil {
			t.Fatal("connected without a key")
		}
		said := out.String()
		if got := strings.Contains(said, "https://old.example") && strings.Contains(said, "https://new.example") &&
			strings.Contains(said, "./cozycast.sh forget"); got != told {
			t.Errorf("COZYCAST_HUB=%q: %q", hub, said)
		}
	}
}

// The room's entrypoint reads its settings as shell: a server cannot put a
// command there.
func TestSettingsAreNoCommands(t *testing.T) {
	network, hubAddr, nodeAddr := netip.MustParsePrefix("10.77.0.0/24"), netip.MustParseAddr("10.77.0.1"), netip.MustParseAddr("10.77.0.2")
	hubKey, err := tunnel.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	nodeKey, err := tunnel.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	hub, err := tunnel.Open(tunnel.Config{PrivateKey: hubKey, Address: hubAddr, Network: network})
	if err != nil {
		t.Fatal(err)
	}
	defer hub.Close()
	if err := hub.SetPeer(tunnel.Peer{Key: nodeKey.Public(), Address: nodeAddr}); err != nil {
		t.Fatal(err)
	}
	l, err := hub.Listen(80)
	if err != nil {
		t.Fatal(err)
	}
	answers := []string{
		`{"room":"home","nekoToken":"x'; touch /pwned; '"}`,
		`{"room":"home'; touch /pwned; '","nekoToken":"x"}`,
		`{"room":"home","nekoToken":"Good_token-1"}`,
	}
	envFile := filepath.Join(t.TempDir(), "room.env")
	var asked atomic.Int32
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := int(asked.Add(1))
		if _, err := os.Stat(envFile); n <= len(answers) && err == nil {
			t.Errorf("settings written before answer %d", n)
		}
		fmt.Fprint(w, answers[min(n, len(answers))-1])
	})}
	go srv.Serve(l)
	defer srv.Close()

	dir := t.TempDir()
	if err := saveState(dir, state{Hub: "http://127.0.0.1", PrivateKey: nodeKey.String(), HubKey: hubKey.Public().String(),
		TunnelPort: hub.Port(), Address: nodeAddr.String(), HubAddress: hubAddr.String(), Network: network.String(), Room: "home"}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, Config{StateDir: dir, EnvFile: envFile, Out: &out, CheckEvery: 20 * time.Millisecond})
	}()
	for deadline := time.Now().Add(20 * time.Second); asked.Load() < 5 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(envFile)
	if want := "COZYCAST_ROOM='home'\nCOZYCAST_NEKO_TOKEN='Good_token-1'\n"; err != nil || string(got) != want {
		t.Errorf("settings %q %v, want %q", got, err, want)
	}
	if !strings.Contains(out.String(), "invalid room name or token") {
		t.Errorf("said: %s", &out)
	}
}
