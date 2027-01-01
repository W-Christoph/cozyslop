package main

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"cozycast/internal/config"
	"cozycast/internal/hub"
	"cozycast/internal/store"
	"cozycast/internal/vpn"
)

// A client of the proxy is the room whose neko is at its address.
func TestExitsFindTheRoom(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var rooms []hub.RoomConfig
	for name, url := range map[string]string{"one": "http://room-one:8080", "two": "http://room-two:8080", "home": "http://10.77.0.5:8080", "off": "http://room-off:8080"} {
		rc, err := hub.BuildRoomConfig(name, url, "token", "1280x720@30", nil)
		if err != nil {
			t.Fatal(err)
		}
		rooms = append(rooms, rc)
	}
	vpns, err := vpn.NewManager(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	addresses := map[string]string{"room-one": "172.20.0.2", "room-two": "::ffff:172.21.0.2"}
	lookups := 0
	x := newExits(hub.New(st, t.TempDir(), rooms), vpns)
	locked := make(chan struct{}, 1)
	x.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		locked <- struct{}{}
		defer func() { <-locked }()
		lookups++
		if addresses[host] == "" {
			return nil, errors.New("no such host")
		}
		return []netip.Addr{netip.MustParseAddr(addresses[host])}, nil
	}
	for client, want := range map[string]string{"172.20.0.2": "one", "172.21.0.2": "two", "10.77.0.5": "home", "172.20.0.9": ""} {
		if got := x.room(ctx, netip.MustParseAddr(client)); got != want {
			t.Errorf("%s is %q, want %q", client, got, want)
		}
	}
	if lookups != 3 {
		t.Errorf("%d lookups for 3 names", lookups)
	}
	// Containers that swapped addresses after a restart.
	addresses["room-one"], addresses["room-two"] = "172.21.0.2", "172.20.0.2"
	x.read = time.Now().Add(-exitsFresh - time.Second)
	if got := x.room(ctx, netip.MustParseAddr("172.20.0.2")); got != "two" {
		t.Errorf("after the swap it is %q", got)
	}
}

func TestProxied(t *testing.T) {
	cfg := config.Config{RoomProxy: ":3128", RoomMedia: []string{"room-default:52000"}}
	if !proxied(cfg, nil, "http://room-default:8080", "room-default") {
		t.Error("the server's own room")
	}
	if proxied(cfg, nil, "https://elsewhere:8080", "elsewhere") {
		t.Error("a room elsewhere")
	}
	cfg.RoomProxy = ""
	if proxied(cfg, nil, "http://room-default:8080", "room-default") {
		t.Error("without the proxy")
	}
}
