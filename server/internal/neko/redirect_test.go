package neko_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"

	"cozycast/internal/neko"
)

// A room must not send the server's requests elsewhere.
func TestRedirectsAreNotFollowed(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("followed to %s %s", r.Method, r.URL)
	}))
	defer elsewhere.Close()
	room := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/x", http.StatusTemporaryRedirect))
	defer room.Close()
	c, err := neko.NewClient(room.URL, "secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := c.DeleteFile(ctx, "a"); err == nil {
		t.Error("a redirect passed for a deleted file")
	}
	if c.Healthy(ctx) {
		t.Error("a redirect passed for a healthy neko")
	}
	conn, _, err := websocket.Dial(ctx, c.SocketURL("token"), &websocket.DialOptions{HTTPClient: c.StreamClient()})
	if err == nil {
		conn.CloseNow()
		t.Error("a redirect passed for a WebSocket")
	}
}
