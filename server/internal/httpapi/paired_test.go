package httpapi_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"cozycast/internal/auth"
	"cozycast/internal/fwd"
	"cozycast/internal/httpapi"
	"cozycast/internal/hub"
	"cozycast/internal/neko"
	"cozycast/internal/store"
	"cozycast/internal/tunnel"
)

type pairedTest struct {
	*apiTest
	admin     *http.Client
	tun       *tunnel.Tunnel
	node      tunnel.Key // of the computer paired as "home"
	mediaAddr string     // where that room's media port is
}

// newPairedTest is a server with a room of its own and a paired one, "home".
func newPairedTest(t *testing.T) *pairedTest {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	hubKey, _ := tunnel.GenerateKey()
	tun, err := tunnel.Open(tunnel.Config{PrivateKey: hubKey, Address: netip.MustParseAddr("10.77.0.1"), Network: netip.MustParsePrefix("10.77.0.0/24")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tun.Close() })
	nodeKey, _ := tunnel.GenerateKey()
	paired := store.RegisteredRoom{Name: "home", NekoURL: "http://10.77.0.2:8080", NekoToken: "secret",
		NodeKey: nodeKey.Public().String(), TunnelAddress: "10.77.0.2"}
	if err := st.CreateRegisteredRoom(ctx, &paired); err != nil {
		t.Fatal(err)
	}
	if err := tun.SetPeer(tunnel.Peer{Key: nodeKey.Public(), Address: netip.MustParseAddr("10.77.0.2")}); err != nil {
		t.Fatal(err)
	}
	local, err := neko.NewClient("http://127.0.0.1:1", "x", nil)
	if err != nil {
		t.Fatal(err)
	}
	home, err := hub.BuildRoomConfig("home", paired.NekoURL, paired.NekoToken, "", tun.DialContext)
	if err != nil {
		t.Fatal(err)
	}
	home.Source = "paired"
	h := hub.New(st, t.TempDir(), []hub.RoomConfig{{Name: "default", Source: "configured", Neko: local}, home})
	if err := h.Start(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		for _, r := range h.Rooms() {
			h.Remove(r.Name, "not_found")
		}
	})
	// Its media port, forwarded since startup.
	media := &fwd.Ports{Host: "127.0.0.1", Dial: tun.DialContext}
	free, _ := net.Listen("tcp", "127.0.0.1:0")
	mediaAddr := free.Addr().String()
	free.Close()
	if err := media.Open("home", free.Addr().(*net.TCPAddr).Port, "10.77.0.2:52100"); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{Store: st, Auth: auth.New(st, false), Hub: h, Tunnel: tun, Media: media}).Handler())
	t.Cleanup(srv.Close)
	a := &apiTest{t: t, st: st, srv: srv, h: h}
	a.user("root", true)
	return &pairedTest{a, a.login("root"), tun, nodeKey.Public(), mediaAddr}
}

func TestPairedRoomAdmin(t *testing.T) {
	a := newPairedTest(t)
	admin := a.admin
	var list []struct{ Name, Source string }
	a.call(admin, "GET", "/api/admin/rooms", nil, 200, &list)
	if len(list) != 2 || list[1].Name != "home" || list[1].Source != "paired" {
		t.Fatalf("list: %+v", list)
	}
	// Tunnel addresses are only handed out by pairing.
	a.error(admin, "POST", "/api/admin/rooms", map[string]string{"name": "sneaky", "nekoUrl": "http://10.77.0.9:8080"}, 400,
		"Addresses in 10.77.0.0/24 are for paired rooms.")
	const pairedOnly = "This room is connected by pairing. Remove it and pair the computer again."
	a.error(admin, "PATCH", "/api/admin/rooms/home", map[string]string{"nekoUrl": "http://elsewhere:8080"}, 409, pairedOnly)
	a.error(admin, "POST", "/api/admin/rooms/home/token", nil, 409, pairedOnly)

	if !a.tun.HasPeer(a.node) {
		t.Fatal("peer missing before removal")
	}
	a.call(admin, "DELETE", "/api/admin/rooms/home", nil, 204, nil)
	if a.tun.HasPeer(a.node) {
		t.Fatal("removed room's node still has a tunnel")
	}
	if c, err := net.Dial("tcp", a.mediaAddr); err == nil {
		c.Close()
		t.Fatal("removed room's media port still open")
	}
	if _, err := a.st.RegisteredRoom(context.Background(), "home"); err == nil {
		t.Fatal("registration kept")
	}
}

// ask files a pairing request as a computer does.
func (a *pairedTest) ask(key tunnel.Key) (id, secret string) {
	a.t.Helper()
	var out struct{ ID, Secret string }
	a.call(a.client(), "POST", "/api/nodes/pair", map[string]string{"name": "pc", "nodeKey": key.String()}, 201, &out)
	return out.ID, out.Secret
}

// answer is what a computer that polls for its answer is told.
func (a *pairedTest) answer(id, secret string) string {
	a.t.Helper()
	r := httptest.NewRequest("GET", "/api/nodes/pair/"+id, nil)
	r.Header.Set("Authorization", "Bearer "+secret)
	w := httptest.NewRecorder()
	a.srv.Config.Handler.ServeHTTP(w, r)
	return w.Body.String()
}

// A computer that was accepted but missed the answer (it restarted, or
// slept) asks again, and gets it.
func TestPairingAnsweredAgain(t *testing.T) {
	a := newPairedTest(t)
	got := a.answer(a.ask(a.node))
	for _, part := range []string{`"status":"accepted"`, `"room":"home"`, `"address":"10.77.0.2"`, `"hubAddress":"10.77.0.1"`} {
		if !strings.Contains(got, part) {
			t.Errorf("answer %s lacks %s", got, part)
		}
	}
	// Whoever knows the public key can ask: nothing secret is in it.
	if strings.Contains(strings.ToLower(got), "token") || strings.Contains(got, "secret") {
		t.Errorf("answer %s has the room's token", got)
	}
	// No admin has to do anything.
	var waiting []any
	a.call(a.admin, "GET", "/api/admin/pairing", nil, 200, &waiting)
	if len(waiting) != 0 {
		t.Errorf("waiting: %v", waiting)
	}
	a.call(a.admin, "DELETE", "/api/admin/rooms/home", nil, 204, nil)
	a.ask(a.node) // removed, it is a stranger again
	a.call(a.admin, "GET", "/api/admin/pairing", nil, 200, &waiting)
	if len(waiting) != 1 {
		t.Errorf("waiting after removal: %v", waiting)
	}
}

// A new computer that cannot be let into the tunnel leaves the room with
// the old one.
func TestPairingReplaceFails(t *testing.T) {
	a := newPairedTest(t)
	ctx := context.Background()
	other, _ := tunnel.GenerateKey()
	// An address outside the tunnel's network: COZYCAST_TUNNEL_NET was changed.
	if err := a.st.DeleteRegisteredRoom(ctx, "home"); err != nil {
		t.Fatal(err)
	}
	room := store.RegisteredRoom{Name: "home", NekoURL: "http://10.99.0.2:8080", NekoToken: "secret", NodeKey: a.node.String(), TunnelAddress: "10.99.0.2"}
	if err := a.st.CreateRegisteredRoom(ctx, &room); err != nil {
		t.Fatal(err)
	}
	id, _ := a.ask(other.Public())
	a.call(a.admin, "POST", "/api/admin/pairing/"+id+"/accept", map[string]string{"replace": "home"}, 500, nil)
	if got, err := a.st.RegisteredRoom(ctx, "home"); err != nil || got.NodeKey != a.node.String() {
		t.Errorf("room's computer: %q %v, want the old one", got.NodeKey, err)
	}
	if !a.tun.HasPeer(a.node) || a.tun.HasPeer(other.Public()) {
		t.Error("the tunnel does not have the old computer only")
	}
}

func TestPairingReplace(t *testing.T) {
	a := newPairedTest(t)
	other, _ := tunnel.GenerateKey()
	id, secret := a.ask(other.Public())
	a.call(a.admin, "POST", "/api/admin/pairing/"+id+"/accept", map[string]string{"replace": "home"}, 200, nil)
	if got := a.answer(id, secret); !strings.Contains(got, `"address":"10.77.0.2"`) {
		t.Errorf("answer: %s", got)
	}
	if a.tun.HasPeer(a.node) || !a.tun.HasPeer(other.Public()) {
		t.Error("the tunnel does not have the new computer only")
	}
	// A key can come to be another room's while its request waits.
	third, _ := tunnel.GenerateKey()
	id, _ = a.ask(third.Public())
	room := store.RegisteredRoom{Name: "den", NekoURL: "http://10.77.0.3:8080", NekoToken: "x", NodeKey: third.Public().String(), TunnelAddress: "10.77.0.3"}
	if err := a.st.CreateRegisteredRoom(context.Background(), &room); err != nil {
		t.Fatal(err)
	}
	a.error(a.admin, "POST", "/api/admin/pairing/"+id+"/accept", map[string]string{"replace": "home"}, 409, "This computer is already paired, as another room.")
}
