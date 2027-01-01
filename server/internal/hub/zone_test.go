package hub

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"cozycast/internal/store"
)

func TestTellZone(t *testing.T) {
	asked := make(chan string, 16)
	status := make(chan int, 1)
	desktop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- r.Method + " " + r.URL.String() + " " + r.Header.Get("Authorization")
		select {
		case <-status:
			panic(http.ErrAbortHandler) // hangs up, as a helper that restarts
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer desktop.Close()
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-asked:
			requireEqual(t, got, "POST /timezone?zone="+want+" Bearer secret")
		case <-time.After(testTimeout):
			t.Fatalf("not told %s", want)
		}
	}
	oldInterval, oldRetry := zoneInterval, zoneRetry
	zoneInterval, zoneRetry = time.Hour, time.Millisecond
	defer func() { zoneInterval, zoneRetry = oldInterval, oldRetry }()

	f := newFixture(t, store.RoomSettings{})
	m := withVPNs(t, f)
	albania, err := m.Add(f.ctx, "wg-AL-1", fmt.Sprintf(vpnConfig, 9))
	requireOK(t, err)
	japan, err := m.Add(f.ctx, "wg-JP-1", fmt.Sprintf(vpnConfig, 10))
	requireOK(t, err)
	requireOK(t, m.Use(f.ctx, f.r.Name, strconv.FormatInt(albania.ID, 10)))
	f.r.zoneURL, f.r.playToken = desktop.URL+"/timezone", "secret"
	ctx, cancel := context.WithCancel(f.ctx)
	done := make(chan struct{})
	status <- 0 // it does not answer the first time
	go func() { f.r.watchZone(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	expect("Europe%2FTirane")
	expect("Europe%2FTirane")

	requireOK(t, m.Use(f.ctx, f.r.Name, strconv.FormatInt(japan.ID, 10)))
	for { // told for every change of a VPN: one may still have been on its way
		select {
		case got := <-asked:
			if got == "POST /timezone?zone=Asia%2FTokyo Bearer secret" {
				return
			}
			requireEqual(t, got, "POST /timezone?zone=Europe%2FTirane Bearer secret")
		case <-time.After(testTimeout):
			t.Fatal("not told of the switch")
		}
	}
}
