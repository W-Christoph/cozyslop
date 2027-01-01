package vpn

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"cozycast/internal/store"
)

func TestZones(t *testing.T) {
	for _, code := range strings.Fields(countries) {
		zone := zoneOf(code, "", "")
		if zone == "" && code != "BV" && code != "HM" { // nobody lives there
			t.Errorf("%s has no time zone", code)
		}
		if _, err := time.LoadLocation(zone); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
	for _, list := range []map[string]string{stateZones, cityZones} {
		for where, zone := range list {
			if _, err := time.LoadLocation(zone); err != nil {
				t.Errorf("%s: %v", where, err)
			}
		}
	}
	for _, c := range []struct{ country, city, name, want string }{
		{"AL", "Tirana", "al-tia-wg-001", "Europe/Tirane"},
		{"DE", "Frankfurt", "de-fra-wg-001", "Europe/Berlin"},
		{"US", "New York, NY", "us-nyc-wg-301", "America/New_York"},
		{"US", "Washington DC", "us-was-wg-001", "America/New_York"},
		{"US", "Los Angeles, CA", "us-lax-wg-001", "America/Los_Angeles"},
		{"US", "Chicago, IL", "us-chi-wg-001", "America/Chicago"},
		{"US", "", "wg-US-CA-12", "America/Los_Angeles"},
		{"US", "", "US-FREE#82", "America/New_York"},
		{"CA", "", "wg-CA-3", "America/Toronto"},
		{"CA", "Vancouver", "ca-van-wg-201", "America/Vancouver"},
		{"AU", "Perth", "au-per-wg-001", "Australia/Perth"},
		{"", "", "home", ""},
	} {
		if got := zoneOf(c.country, c.city, c.name); got != c.want {
			t.Errorf("%s %q %q: %s, want %s", c.country, c.city, c.name, got, c.want)
		}
	}
}

func TestRoomZone(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	m, err := NewManager(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	asked, answer := 0, "busy"
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		fmt.Fprint(w, answer)
	}))
	defer page.Close()
	m.traceURL = page.URL
	expect := func(want string, wantOK bool) {
		t.Helper()
		if zone, ok := m.Zone(ctx, "default"); zone != want || ok != wantOK {
			t.Fatalf("zone %q %v, want %q %v", zone, ok, want, wantOK)
		}
	}
	// Without a VPN it is this server's own, once that is known.
	expect("", false)
	answer = "ip=192.0.2.1\nloc=DE\n"
	expect("Europe/Berlin", true)
	expect("Europe/Berlin", true)
	if asked != 2 {
		t.Fatalf("asked %d times", asked)
	}

	m.vpns[1] = &entry{VPN: store.VPN{ID: 1, Name: "wg-AL-1", Country: "AL"}}
	m.vpns[2] = &entry{VPN: store.VPN{ID: 2, Name: "mine"}}
	m.listServersLocked()
	m.rooms["default"] = &room{choice: "1", server: "1"}
	expect("Europe/Tirane", true)
	m.rooms["default"] = &room{choice: "other:SE"} // none left there
	expect("Europe/Stockholm", true)
	m.rooms["default"] = &room{choice: "2", server: "2"} // never tested
	expect("", true)
}
