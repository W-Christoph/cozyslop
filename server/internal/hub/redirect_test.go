package hub

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"cozycast/internal/neko"
)

// The helpers in a room must not send the server's requests elsewhere.
func TestHelperRedirectsAreNotFollowed(t *testing.T) {
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("followed to %s %s", r.Method, r.URL)
	}))
	defer elsewhere.Close()
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer desktop.Close()
	nc, err := neko.NewClient(desktop.URL, "secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	r := newRoom(&Hub{}, "x", nc)
	r.playToken, r.hibernateURL = "secret", desktop.URL
	ctx, transport := context.Background(), nc.Transport()

	if status, err := r.postHelper(ctx, desktop.URL+"/play"); err != nil || status != http.StatusTemporaryRedirect {
		t.Errorf("play: %d, %v", status, err)
	}
	if err := r.desktopPrograms(ctx, "freeze"); err == nil {
		t.Error("a redirect passed for a frozen desktop")
	}
	if title := fetchTitle(ctx, transport, desktop.URL+"/title"); title != "" {
		t.Errorf("title %q", title)
	}
	if _, ok := fetchMemory(ctx, transport, desktop.URL+"/memory"); ok {
		t.Error("a redirect passed for the memory")
	}
	if d, _ := fetchMemoryDetail(ctx, transport, desktop.URL+"/memory/detail"); d != nil {
		t.Error("a redirect passed for the memory's details")
	}
	if _, err := fetchPlayStatus(ctx, transport, desktop.URL+"/status", "secret"); err == nil {
		t.Error("a redirect passed for the play status")
	}
}
