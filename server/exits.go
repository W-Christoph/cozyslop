package main

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"cozycast/internal/config"
	"cozycast/internal/egress"
	"cozycast/internal/hub"
	"cozycast/internal/tunnel"
	"cozycast/internal/vpn"
)

// proxied reports whether the room at this neko address has no way to the
// internet but the server's proxy: paired rooms, and those on a network of
// the server's, whose media it forwards too (compose.yaml). A VPN chosen for
// any other room would not be used.
func proxied(cfg config.Config, tun *tunnel.Tunnel, nekoURL, host string) bool {
	if tun.Owns(nekoURL) {
		return true
	}
	return cfg.RoomProxy != "" && slices.ContainsFunc(cfg.RoomMedia, func(target string) bool {
		h, _, _ := net.SplitHostPort(target)
		return h == host
	})
}

// exits finds the exit of a client of the proxy: the room whose neko is at
// its address.
type exits struct {
	hub    *hub.Hub
	vpns   *vpn.Manager
	lookup func(ctx context.Context, host string) ([]netip.Addr, error)

	mu    sync.Mutex
	names map[netip.Addr]string // address: room, for rooms with a host name
	read  time.Time
}

const (
	// A room's container may come back with another address.
	exitsFresh = 5 * time.Second
	lookupTime = 2 * time.Second
)

func newExits(h *hub.Hub, vpns *vpn.Manager) *exits {
	return &exits{hub: h, vpns: vpns, lookup: egress.Direct.Lookup}
}

func (x *exits) of(ctx context.Context, client netip.Addr) (*egress.Exit, error) {
	return x.vpns.Exit(x.room(ctx, client))
}

// room is the name of the room at that address, "" if it is none.
func (x *exits) room(ctx context.Context, client netip.Addr) string {
	hosts := map[string]string{} // host name: room
	for _, r := range x.hub.Rooms() {
		host := r.Neko().BaseURL().Hostname()
		if ip, err := netip.ParseAddr(host); err != nil {
			hosts[host] = r.Name
		} else if ip.Unmap() == client {
			return r.Name
		}
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	room, known := x.names[client]
	if age := time.Since(x.read); age > exitsFresh || (!known && age > time.Second) {
		x.names = x.find(ctx, hosts)
		x.read = time.Now()
		room = x.names[client]
	}
	return room
}

func (x *exits) find(ctx context.Context, hosts map[string]string) map[netip.Addr]string {
	// The answer is for everyone who waits, not only for this request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), lookupTime)
	defer cancel()
	var mu sync.Mutex
	var work sync.WaitGroup
	found := map[netip.Addr]string{}
	for host, room := range hosts {
		work.Go(func() {
			ips, err := x.lookup(ctx, host)
			if err != nil {
				return // a stopped container has no address
			}
			mu.Lock()
			defer mu.Unlock()
			for _, ip := range ips {
				found[ip.Unmap()] = room
			}
		})
	}
	work.Wait()
	return found
}
