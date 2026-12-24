package httpapi

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/http/httptrace"
	"net/netip"
	"net/textproto"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"cozycast/internal/auth"
	"cozycast/internal/hub"
	"cozycast/internal/neko"
	"cozycast/internal/neko/nekotest"
	"cozycast/internal/relay"
	"cozycast/internal/store"
)

type proxyTest struct {
	t    *testing.T
	ctx  context.Context
	st   *store.Store
	hub  *hub.Hub
	fake *nekotest.Server
	nc   *neko.Client
	srv  *httptest.Server
	http *http.Client
}

func newProxyTest(t *testing.T, set store.RoomSettings) *proxyTest {
	t.Helper()
	return newRelayedProxyTest(t, set, nil)
}

// With a relay, the room is a paired one.
func newRelayedProxyTest(t *testing.T, set store.RoomSettings, rl *relay.Relay) *proxyTest {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	set.Name, set.Access = "default", "public"
	if err := st.SaveRoomSettings(ctx, set); err != nil {
		t.Fatal(err)
	}
	fake := nekotest.New(t, "secret")
	nc, err := neko.NewClient(fake.URL(), "secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	rc := hub.RoomConfig{Name: "default", Neko: nc}
	if rl != nil {
		rc.Source = "paired"
	}
	h := hub.New(st, t.TempDir(), []hub.RoomConfig{rc})
	hubCtx, stop := context.WithCancel(context.Background())
	if err := h.Start(hubCtx); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Deps{Store: st, Auth: auth.New(st, false), Hub: h, Relay: rl}).Handler())
	t.Cleanup(func() {
		srv.Close()
		stop()
		waitCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		fake.WaitObservers(waitCtx, 0)
	})
	// The room's stream is only known once neko reported its pipelines.
	for h.Room("default").Streams() == nil {
		select {
		case <-ctx.Done():
			t.Fatal("no streams reported")
		case <-time.After(time.Millisecond):
		}
	}
	jar, _ := cookiejar.New(nil)
	return &proxyTest{t, ctx, st, h, fake, nc, srv, &http.Client{Jar: jar, Timeout: 5 * time.Second}}
}

// join enters the room as a new anonymous browser and returns its identity
// key, client id (= neko member id) and neko token.
func (p *proxyTest) join() (key, clientID, token string) {
	p.t.Helper()
	conn, _, err := websocket.Dial(p.ctx, p.srv.URL+"/api/rooms/default/ws", &websocket.DialOptions{HTTPClient: p.http})
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { conn.CloseNow() })
	for token == "" {
		var msg struct {
			Type, ClientID, Token string
			Self                  struct{ Key string }
		}
		if err := wsjson.Read(p.ctx, conn, &msg); err != nil {
			p.t.Fatal(err)
		}
		if msg.Type == "welcome" {
			key, clientID = msg.Self.Key, msg.ClientID
		}
		token = msg.Token
	}
	go func() { // keep answering pings
		for {
			if _, _, err := conn.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	return key, clientID, token
}

func (p *proxyTest) status(method, path string) int {
	p.t.Helper()
	req, _ := http.NewRequestWithContext(p.ctx, method, p.srv.URL+path, nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	res.Body.Close()
	return res.StatusCode
}

func (p *proxyTest) socket(token string) *websocket.Conn {
	p.t.Helper()
	conn, _, err := websocket.Dial(p.ctx, p.srv.URL+"/neko/default/api/ws?token="+token, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	p.t.Cleanup(func() { conn.CloseNow() })
	return conn
}

func (p *proxyTest) received(clientID string, n int) []string {
	p.t.Helper()
	got, err := p.fake.WaitReceived(p.ctx, clientID, n)
	if err != nil {
		p.t.Fatalf("neko received %q, want %d messages", got, n)
	}
	return got
}

func TestNekoProxyRoutes(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{})
	_, _, token := p.join()
	for _, tt := range []struct {
		method, path string
		want         int
	}{
		// neko answers 401 to the fake upload: it got through.
		{"POST", "/neko/default/api/filetransfer?token=" + token, 401},
		// Without the upload right there are no downloads from the desktop.
		{"GET", "/neko/default/api/filetransfer?filename=x&token=" + token, 403},
		{"DELETE", "/neko/default/api/filetransfer?filename=x&token=" + token, 404},
		{"POST", "/neko/default/api/filetransfer/x?token=" + token, 404},
		{"POST", "/neko/default/api/ws?token=" + token, 404},
		{"GET", "/neko/default/api/ws/x?token=" + token, 404},
		{"GET", "/neko/default/api/members?token=" + token, 404},
		{"POST", "/neko/default/api/members?token=" + token, 404},
		{"POST", "/neko/default/api/login", 404},
		{"GET", "/neko/default/api/room/upload/drop?token=" + token, 404},
		{"GET", "/neko/default/api/wsx?token=" + token, 404},
		{"GET", "/neko/other/api/ws?token=" + token, 404},
		// Only tokens the hub issued get through.
		{"POST", "/neko/default/api/filetransfer?token=other", 403},
		{"POST", "/neko/default/api/filetransfer", 403},
		{"GET", "/neko/default/api/ws?token=other", 403},
		{"GET", "/neko/default/api/ws", 403},
		{"GET", "/neko/default/api/filetransfer?filename=x&token=other", 403},
	} {
		if got := p.status(tt.method, tt.path); got != tt.want {
			t.Errorf("%s %s: status %d, want %d", tt.method, tt.path, got, tt.want)
		}
	}
	calls := p.fake.Calls()
	if n := len(calls); calls[n-1].Method != "POST" || calls[n-1].Path != "/api/filetransfer" {
		t.Errorf("last upstream call %+v, want the upload", calls[n-1])
	}
	if slices.ContainsFunc(calls, func(c nekotest.Call) bool { return c.Path == "/api/filetransfer" && c.Method != "POST" }) {
		t.Error("a download reached neko")
	}
}

func TestNekoProxyDownloads(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{DefaultUpload: true})
	_, _, token := p.join()
	// neko answers 401 to the fake download: it got through.
	if got := p.status("GET", "/neko/default/api/filetransfer?filename=x&token="+token); got != 401 {
		t.Fatalf("download with the upload right: status %d", got)
	}
	if calls := p.fake.Calls(); calls[len(calls)-1] != (nekotest.Call{Method: "GET", Path: "/api/filetransfer"}) {
		t.Fatalf("last upstream call %+v, want the download", calls[len(calls)-1])
	}
	if got := p.status("DELETE", "/neko/default/api/filetransfer?filename=x&token="+token); got != 404 {
		t.Fatalf("delete: status %d", got)
	}
}

// Whoever holds the remote can answer in neko's place: a file transfer must
// not hand the room the visitor's login, nor let it act as this site.
func TestFileTransfersKeepTheLoginFromTheRoom(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{DefaultUpload: true})
	seen := make(chan http.Header, 1)
	p.fake.OnTransfer = func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
		h := w.Header()
		h.Set("Set-Cookie", "cozy_session=early; Path=/")
		w.WriteHeader(http.StatusEarlyHints)
		h.Set("Set-Cookie", "cozy_session=planted; Path=/")
		h.Set("Clear-Site-Data", `"cookies"`)
		h.Set("Location", "https://example.com/")
		h.Set("Content-Type", "text/html")
		h.Set("Content-Range", "bytes 0-1/4")
		io.WriteString(w, "<script>")
	}
	_, _, token := p.join()

	for _, method := range []string{"GET", "POST"} {
		req, _ := http.NewRequestWithContext(p.ctx, method, p.srv.URL+"/neko/default/api/filetransfer?filename=x&token="+token, strings.NewReader("data"))
		for name, value := range map[string]string{
			"Cookie": "cozy_session=secret", "Authorization": "Bearer secret", "Referer": p.srv.URL + "/reset/secret",
			"Origin": p.srv.URL, "Content-Type": "multipart/form-data; boundary=x", "Range": "bytes=0-1",
		} {
			req.Header.Set(name, value)
		}
		req = req.WithContext(httptrace.WithClientTrace(p.ctx, &httptrace.ClientTrace{
			Got1xxResponse: func(code int, h textproto.MIMEHeader) error {
				t.Errorf("%s: the browser got an interim answer: %d %v", method, code, h)
				return nil
			},
		}))
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		got := <-seen
		for _, name := range []string{"Cookie", "Authorization", "Referer", "Origin"} {
			if v := got.Get(name); v != "" {
				t.Errorf("%s: the room got %s: %s", method, name, v)
			}
		}
		if got.Get("Content-Type") != "multipart/form-data; boundary=x" || got.Get("Range") != "bytes=0-1" {
			t.Errorf("%s: the room got %v, want the type and range", method, got)
		}
		for _, name := range []string{"Set-Cookie", "Clear-Site-Data", "Location"} {
			if v := res.Header.Get(name); v != "" {
				t.Errorf("%s: the browser got %s: %s", method, name, v)
			}
		}
		if res.Header.Get("Content-Security-Policy") != "sandbox" || res.Header.Get("X-Content-Type-Options") != "nosniff" || res.Header.Get("Content-Range") != "bytes 0-1/4" {
			t.Errorf("%s: the browser got %v", method, res.Header)
		}
	}
}

// A file from the desktop is saved, whatever it claims to be.
func TestDownloadsAreNeverDisplayed(t *testing.T) {
	for _, tt := range []struct {
		name, disposition string
		status            int
	}{
		{"movie.mkv", `attachment; filename=movie.mkv`, 200},
		{"evil page.html", `attachment; filename="evil page.html"`, 200},
		{"part.bin", `attachment; filename=part.bin`, 206},
		{"süß.svg", `attachment; filename*=utf-8''s%C3%BC%C3%9F.svg`, 200},
		{"missing", "", 404},
	} {
		res := &http.Response{StatusCode: tt.status, Header: http.Header{"Content-Type": {"text/html; charset=utf-8"}}}
		if err := asDownload(tt.name)(res); err != nil {
			t.Fatal(err)
		}
		h := res.Header
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "sandbox" {
			t.Errorf("%s: headers %v", tt.name, h)
		}
		if got := h.Get("Content-Disposition"); got != tt.disposition {
			t.Errorf("%s: disposition %q, want %q", tt.name, got, tt.disposition)
		}
		if saved := h.Get("Content-Type") == "application/octet-stream"; saved != (tt.disposition != "") {
			t.Errorf("%s: content type %q", tt.name, h.Get("Content-Type"))
		}
	}
}

// neko sends every session the list of the files in the desktop's Downloads
// folder. Only tabs with the upload right get it, or may ask for it.
func TestNekoSocketFileList(t *testing.T) {
	const list = `{"event":"filetransfer/update","payload":{"enabled":true,"files":[{"name":"secret.txt","type":"file","size":3}]}}`
	const other = `{"event":"clipboard/updated","payload":{"text":"filetransfer/update"}}`
	for _, allowed := range []bool{false, true} {
		p := newProxyTest(t, store.RoomSettings{DefaultUpload: allowed})
		_, clientID, token := p.join()
		conn := p.socket(token)
		for _, msg := range []string{list, other} {
			if err := p.fake.SendMember(p.ctx, clientID, msg); err != nil {
				t.Fatal(err)
			}
		}
		want := []string{other}
		if allowed {
			want = []string{list, other}
		}
		if _, _, err := conn.Read(p.ctx); err != nil { // system/init
			t.Fatal(err)
		}
		for _, w := range want {
			if _, got, err := conn.Read(p.ctx); err != nil || string(got) != w {
				t.Fatalf("allowed=%v: browser got %s (%v), want %s", allowed, got, err, w)
			}
		}

		for _, msg := range []string{`{"event":"filetransfer/update"}`, `{"event":"control/request"}`} {
			if err := conn.Write(p.ctx, websocket.MessageText, []byte(msg)); err != nil {
				t.Fatal(err)
			}
		}
		want = []string{`{"event":"control/request"}`}
		if allowed {
			want = []string{`{"event":"filetransfer/update"}`, `{"event":"control/request"}`}
		}
		if got := p.received(clientID, len(want)); !slices.Equal(got, want) {
			t.Fatalf("allowed=%v: neko received %q, want %q", allowed, got, want)
		}
	}
}

func TestNekoSocketForwardsPaste(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{DefaultRemote: true})
	_, clientID, token := p.join()
	conn := p.socket(token)
	const request = `{"event":"control/request"}`
	const paste = `{"event":"control/paste","payload":{"text":"  local clipboard\n\tsecond line 😀"}}`
	// Without the remote the paste is not passed on: neko would take it as
	// a request for the remote.
	for _, msg := range []string{paste, request, paste} {
		if err := conn.Write(p.ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	if got := p.received(clientID, 2); !slices.Equal(got, []string{request, paste}) {
		t.Fatalf("neko received %q, want %s", got, paste)
	}
	profile, ok := p.fake.Member(clientID)
	if !ok || !profile.CanHost || !profile.CanAccessClipboard {
		t.Fatalf("remote member profile: %+v (exists=%v)", profile, ok)
	}
}

// A member that someone created with neko's admin token (which the room's
// desktop user can read) has a token neko accepts. The proxy must not.
func TestNekoProxyRefusesForeignMembers(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{})
	if err := p.nc.CreateMember(p.ctx, "rogue", "pw", neko.Profile{IsAdmin: true, CanLogin: true, CanConnect: true, CanWatch: true, CanHost: true}); err != nil {
		t.Fatal(err)
	}
	token, err := p.nc.Login(p.ctx, "rogue", "pw")
	if err != nil {
		t.Fatal(err)
	}
	if got := p.status("GET", "/neko/default/api/ws?token="+token); got != 403 {
		t.Fatal("rogue member socket:", got)
	}
	if got := p.status("POST", "/neko/default/api/filetransfer?token="+token); got != 403 {
		t.Fatal("rogue member upload:", got)
	}
}

func TestNekoSocketKeepsViewersOnTheRoomStream(t *testing.T) {
	room, other, next := nekotest.Streams[1], nekotest.Streams[2], nekotest.Streams[0]
	p := newProxyTest(t, store.RoomSettings{Stream: room})
	key, clientID, token := p.join()
	conn := p.socket(token)

	// neko's messages reach the browser.
	var init struct {
		Event   string
		Payload struct {
			SessionID string `json:"session_id"`
		}
	}
	if err := wsjson.Read(p.ctx, conn, &init); err != nil || init.Event != "system/init" || init.Payload.SessionID != clientID {
		t.Fatalf("first message %+v, %v", init, err)
	}

	// Whatever pipeline the browser asks for, neko is asked for the room's.
	selector := func(id string) string { return `"selector":{"id":"` + id + `","type":"exact"}` }
	for _, msg := range []string{
		`{"event":"signal/request","payload":{"video":{` + selector(other) + `},"audio":{}}}`,
		`{"event":"signal/video","payload":{` + selector(other) + `,"auto":true}}`,
		`{"event":"control/request"}`,
		`not json`,
		`{"event":"signal/candidate","payload":{"candidate":"x"}}`,
	} {
		if err := conn.Write(p.ctx, websocket.MessageBinary, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		`{"event":"signal/request","payload":{"video":{` + selector(room) + `},"audio":{}}}`,
		`{"event":"signal/video","payload":{` + selector(room) + `}}`,
		`{"event":"control/request"}`,
		`{"event":"signal/candidate","payload":{"candidate":"x"}}`,
	}
	if got := p.received(clientID, len(want)); !slices.Equal(got, want) {
		t.Fatalf("neko received\n %s\nwant\n %s", strings.Join(got, "\n "), strings.Join(want, "\n "))
	}

	// When the room's stream changes, the connection is moved along even if
	// the browser does nothing.
	if err := p.st.SaveRoomSettings(p.ctx, store.RoomSettings{Name: "default", Access: "public", Stream: next}); err != nil {
		t.Fatal(err)
	}
	p.hub.RoomSettingsChanged(p.ctx, "default")
	if got := p.received(clientID, len(want)+1); got[len(want)] != `{"event":"signal/video","payload":{`+selector(next)+`}}` {
		t.Fatal("after a stream change neko received", got[len(want)])
	}

	// Kicked: the connection ends and the token is worth nothing.
	if err := p.hub.Room("default").Kick(key); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := conn.Read(p.ctx); err != nil {
			break
		}
	}
	if p.ctx.Err() != nil {
		t.Fatal("the proxied socket stayed open after a kick")
	}
	if got := p.status("GET", "/neko/default/api/ws?token="+token); got != 403 {
		t.Fatal("socket with a kicked tab's token:", got)
	}
}

func TestNekoSocketGetsPairedRoomMediaFromTheRelay(t *testing.T) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	rl, err := relay.New(relay.Config{Port: port, PublicIP: netip.MustParseAddr("127.0.0.1"), Loopback: true})
	if err != nil {
		t.Fatal(err)
	}
	defer rl.Close()
	room, next := nekotest.Streams[1], nekotest.Streams[0]
	p := newRelayedProxyTest(t, store.RoomSettings{Stream: room}, rl)
	_, clientID, token := p.join()
	conn := p.socket(token)
	read := func() (event string, payload map[string]any) {
		t.Helper()
		var msg struct {
			Event   string
			Payload map[string]any
		}
		if err := wsjson.Read(p.ctx, conn, &msg); err != nil {
			t.Fatal(err)
		}
		return msg.Event, msg.Payload
	}
	if event, _ := read(); event != "system/init" {
		t.Fatal("first message:", event)
	}

	// The tab asks for media: the relay offers it, and watches the room's
	// stream itself, as its own neko member.
	selector := func(id string) string { return `"selector":{"id":"` + id + `","type":"exact"}` }
	send := func(msg string) {
		t.Helper()
		if err := conn.Write(p.ctx, websocket.MessageText, []byte(msg)); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"event":"signal/request","payload":{"video":{` + selector(next) + `},"audio":{}}}`)
	event, payload := read()
	sdp, _ := payload["sdp"].(string)
	if event != "signal/provide" || !strings.Contains(sdp, "m=video") || !strings.Contains(sdp, fmt.Sprintf(" 127.0.0.1 %d typ host", port)) {
		t.Fatalf("answer to signal/request: %s %v", event, payload)
	}
	want := `{"event":"signal/request","payload":{"audio":{},"video":{` + selector(room) + `}}}`
	if got := p.received(neko.RelayID, 1); got[0] != want {
		t.Fatalf("neko heard from the relay\n %s\nwant\n %s", got[0], want)
	}
	if n := rl.Viewers("default"); n != 1 {
		t.Fatal("viewers:", n)
	}

	// The tab's own neko session hears nothing of media, also not when the
	// room's stream changes; everything else still reaches it.
	if err := p.st.SaveRoomSettings(p.ctx, store.RoomSettings{Name: "default", Access: "public", Stream: next}); err != nil {
		t.Fatal(err)
	}
	p.hub.RoomSettingsChanged(p.ctx, "default")
	if got := p.received(neko.RelayID, 2); got[1] != `{"event":"signal/video","payload":{`+selector(next)+`}}` {
		t.Fatal("after a stream change neko heard from the relay", got[1])
	}
	send(`{"event":"signal/answer","payload":{"sdp":"not a description"}}`)
	send(`{"event":"signal/candidate","payload":{"candidate":"x"}}`)
	send(`{"event":"signal/video","payload":{` + selector(next) + `}}`)
	send(`{"event":"control/request"}`)
	if got := p.received(clientID, 1); !slices.Equal(got, []string{`{"event":"control/request"}`}) {
		t.Fatal("neko heard from the tab", got)
	}

	// Asking again replaces the tab's connection; leaving ends it.
	send(`{"event":"signal/request","payload":{"video":{"disabled":true},"audio":{}}}`)
	if event, payload := read(); event != "signal/provide" || strings.Contains(payload["sdp"].(string), "m=video") {
		t.Fatalf("answer to the second signal/request: %s %v", event, payload)
	}
	if n := rl.Viewers("default"); n != 1 {
		t.Fatal("viewers after asking again:", n)
	}
	conn.Close(websocket.StatusNormalClosure, "")
	for rl.Viewers("default") != 0 {
		select {
		case <-p.ctx.Done():
			t.Fatal("the relay kept a viewer whose socket closed")
		case <-time.After(time.Millisecond):
		}
	}
}

func TestRoomRemovalClosesNekoProxy(t *testing.T) {
	p := newProxyTest(t, store.RoomSettings{})
	_, _, token := p.join()
	conn := p.socket(token)
	if _, _, err := conn.Read(p.ctx); err != nil {
		t.Fatal(err)
	} // system/init
	if !p.hub.Remove("default", "not_found") {
		t.Fatal("room missing")
	}
	if _, _, err := conn.Read(p.ctx); err == nil || p.ctx.Err() != nil {
		t.Fatalf("proxy did not close promptly: %v", err)
	}
	if err := p.fake.WaitObservers(p.ctx, 0); err != nil {
		t.Fatal(err)
	}
	if got := p.status("GET", "/neko/default/api/ws?token="+token); got != 404 {
		t.Fatalf("removed room still proxied: %d", got)
	}
}
