package node

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"cozycast/internal/pairing"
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

func TestProvesItself(t *testing.T) {
	for hub, want := range map[string]bool{
		"cozy.example.com":          true,
		"https://203.0.113.10":      true,
		"http://127.0.0.1:8080":     true,
		"http://[::1]:8080":         true,
		"http://localhost:8080":     true,
		"http://cozy.example.com":   false,
		"HTTP://cozy.example.com":   false,
		"http://203.0.113.10":       false,
		"http://localhost@evil.com": false,
		"http://localhost.evil.com": false,
	} {
		if got := provesItself(hubURL(hub)); got != want {
			t.Errorf("%s: %v, want %v", hub, got, want)
		}
	}
}

// impostor answers every address as a server that accepts at once. It
// returns the code its key gives, and how often it was asked.
func impostor(t *testing.T) (code func() string, asked *atomic.Int32) {
	key, err := tunnel.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	asked = new(atomic.Int32)
	codes := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if r.Method == http.MethodPost {
			var req struct{ NodeKey string }
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			nodeKey, err := tunnel.ParseKey(req.NodeKey)
			if err != nil {
				t.Error(err)
			}
			nonce := []byte("0123456789abcdef")
			codes <- pairing.Code(key.Public(), nodeKey, nonce)
			w.WriteHeader(http.StatusCreated)
			json.NewEncoder(w).Encode(pairAnswer{ID: "x", Secret: "s", HubKey: key.Public().String(),
				Nonce: base64.StdEncoding.EncodeToString(nonce), TunnelPort: 51820})
			return
		}
		json.NewEncoder(w).Encode(pairStatus{Status: "accepted", Room: "home", Address: "10.77.0.2",
			HubAddress: "10.77.0.1", Network: "10.77.0.0/24"})
	}))
	t.Cleanup(srv.Close)
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", srv.Listener.Addr().String())
	}}
	return func() string { return <-codes }, asked
}

func pairedState(t *testing.T, dir string) bool {
	t.Helper()
	st, err := loadState(dir)
	if err != nil {
		t.Fatal(err)
	}
	return st.Address != "" || st.HubKey != ""
}

// Over plain HTTP someone in between can answer "accepted". Without the code
// that the admin sees, the computer does not believe it.
func TestForgedAcceptance(t *testing.T) {
	const hub = "http://203.0.113.10"
	for name, in := range map[string]string{
		"another code": "0000-1111-2222-3333\n",
		"no code":      "\n",
		"yes":          "yes\ny\n",
		"nobody there": "",
	} {
		t.Run(name, func(t *testing.T) {
			_, asked := impostor(t)
			dir := t.TempDir()
			var out bytes.Buffer
			if err := Pair(context.Background(), Config{Hub: hub, Name: "home", StateDir: dir, Out: &out, In: strings.NewReader(in)}); err == nil {
				t.Fatal("paired")
			}
			if pairedState(t, dir) || asked.Load() != 1 {
				t.Fatalf("trusted the answer (asked %d times):\n%s", asked.Load(), &out)
			}
			if told := strings.Contains(out.String(), "That is not this computer's code"); told != (strings.TrimSpace(in) != "") {
				t.Errorf("said:\n%s", &out)
			}
		})
	}
}

func TestConfirmedPairing(t *testing.T) {
	code, _ := impostor(t)
	dir := t.TempDir()
	in, typed := io.Pipe()
	defer typed.Close()
	go func() {
		c := code()
		fmt.Fprintf(typed, "0000-1111-2222-3333\n %s \n", strings.ToLower(strings.ReplaceAll(c, "-", " ")))
	}()
	cfg := Config{Hub: "http://203.0.113.10", Name: "home", StateDir: dir, Out: io.Discard, In: in}
	if err := Pair(context.Background(), cfg); err != nil || !pairedState(t, dir) {
		t.Fatalf("not paired: %v", err)
	}
	// Once paired there is no question, with a terminal or without.
	var out bytes.Buffer
	cfg.In, cfg.Out = nil, &out
	if err := Pair(context.Background(), cfg); err != nil || out.Len() != 0 {
		t.Fatalf("paired again: %v\n%s", err, &out)
	}
}

// On this same computer nobody is in between: no question, as with HTTPS.
func TestLoopbackPairsUnasked(t *testing.T) {
	impostor(t)
	dir := t.TempDir()
	if err := Pair(context.Background(), Config{Hub: "http://127.0.0.1:1", Name: "home", StateDir: dir, Out: io.Discard}); err != nil || !pairedState(t, dir) {
		t.Fatalf("not paired: %v", err)
	}
}

// In the background nobody can answer: the agent says what to run, asks the
// server nothing, and goes on once a terminal has paired the computer.
func TestBackgroundWaitsForTerminal(t *testing.T) {
	_, asked := impostor(t)
	dir := t.TempDir()
	var out bytes.Buffer
	cfg := Config{Hub: "http://203.0.113.10", Name: "home", StateDir: dir, Out: &out, RetryEvery: time.Millisecond}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := Run(ctx, cfg); err == nil || asked.Load() != 0 || pairedState(t, dir) {
		t.Fatalf("%v, asked %d times", err, asked.Load())
	}
	if n := strings.Count(out.String(), "./cozycast.sh connect http://203.0.113.10\n"); n != 1 {
		t.Errorf("said %d times what to do:\n%s", n, &out)
	}
	done := make(chan error, 1)
	go func() { done <- Pair(context.Background(), cfg) }()
	if err := saveState(dir, state{Hub: cfg.Hub, Address: "10.77.0.2"}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still waiting")
	}
}
