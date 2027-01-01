package hub

import (
	"context"
	"fmt"
	"testing"

	"cozycast/internal/auth"
	"cozycast/internal/store"
	"cozycast/internal/vpn"
)

// Nobody answers there: switching does not wait for it.
const vpnConfig = "[Interface]\nPrivateKey = yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk=\nAddress = 10.2.0.2/32\n" +
	"[Peer]\nPublicKey = xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg=\nAllowedIPs = 0.0.0.0/0\nEndpoint = 127.0.0.1:%d\n"

func withVPNs(t *testing.T, f *fixture) *vpn.Manager {
	t.Helper()
	m, err := vpn.NewManager(f.ctx, f.s)
	requireOK(t, err)
	f.h.VPNs = m
	m.Changed = f.h.vpnsChanged
	f.r.proxied = true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { m.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return m
}

func TestSwitchVPN(t *testing.T) {
	f := newFixture(t, store.RoomSettings{RemoteOwnership: true})
	m := withVPNs(t, f)
	holder, h := f.join(f.remote("holder"))
	guest, g := f.join(anon("guest"))
	// Nothing to switch to: nothing is offered.
	if got := h.wait(t, "welcome").(welcomeMsg).VPN; got != nil {
		t.Fatalf("offered %+v without VPNs", got)
	}

	sweden, err := m.Add(f.ctx, "Sweden", fmt.Sprintf(vpnConfig, 9))
	requireOK(t, err)
	got := g.wait(t, "vpn").(vpnMsg).VPN
	requireEqual(t, got.ID, 0)
	requireEqual(t, got.State, "")
	requireEqual(t, len(got.Choices), 1)
	requireEqual(t, got.Choices[0], VPNChoice{ID: sweden.ID, Name: "Sweden"})
	h.wait(t, "vpn")

	// It takes the remote right, and nobody else owning the remote.
	f.r.Handle(f.ctx, guest, ClientMsg{Type: "vpn", ID: sweden.ID})
	expectError(t, g, notAllowed)
	other, o := f.join(f.remote("other"))
	f.r.setHost(holder.ID)
	f.r.Handle(f.ctx, other, ClientMsg{Type: "vpn", ID: sweden.ID, Ref: 7})
	refused := o.wait(t, "error").(errorMsg)
	requireEqual(t, refused.Message, "holder nick owns the remote.")
	requireEqual(t, refused.Ref, 7)
	if id, _ := m.Room(f.r.Name); id != 0 {
		t.Fatal("switched without the right to")
	}

	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn", ID: sweden.ID})
	got = g.wait(t, "vpn").(vpnMsg).VPN
	requireEqual(t, got.ID, sweden.ID)
	requireEqual(t, got.State, vpn.Connecting)
	requireEqual(t, g.wait(t, "vpn_switched").(vpnSwitchedMsg), vpnSwitchedMsg{Type: "vpn_switched", By: "holder nick", Name: "Sweden"})
	// Who joins now is told at once.
	_, late := f.join(anon("late"))
	requireEqual(t, late.wait(t, "welcome").(welcomeMsg).VPN.ID, sweden.ID)

	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn", ID: 99})
	expectError(t, h, "That VPN was removed.")
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn"})
	requireEqual(t, g.wait(t, "vpn_switched").(vpnSwitchedMsg).Name, "")
	if id, _ := m.Room(f.r.Name); id != 0 {
		t.Fatal("still on a VPN")
	}
	requireEqual(t, h.count("vpn_switched"), 0)

	// The last one removed: no longer offered.
	requireOK(t, m.Remove(f.ctx, sweden.ID, f.h.VPNRooms()))
	for got = g.wait(t, "vpn").(vpnMsg).VPN; got != nil; got = g.wait(t, "vpn").(vpnMsg).VPN {
	}
}

// A room that does not go out through the server's proxy would not use the
// VPN: it is not offered one.
func TestVPNOnlyForProxiedRooms(t *testing.T) {
	f := newFixture(t, store.RoomSettings{})
	m := withVPNs(t, f)
	f.r.proxied = false
	info, err := m.Add(f.ctx, "Sweden", fmt.Sprintf(vpnConfig, 9))
	requireOK(t, err)
	c, rec := f.join(f.remote("holder"))
	if got := rec.wait(t, "welcome").(welcomeMsg).VPN; got != nil {
		t.Fatalf("offered %+v", got)
	}
	requireEqual(t, len(f.h.VPNRooms()), 0)
	f.r.Handle(f.ctx, c, ClientMsg{Type: "vpn", ID: info.ID})
	expectError(t, rec, "This room cannot use a VPN.")
}

// remote is a user who may use the remote.
func (f *fixture) remote(name string) auth.Identity {
	id := f.user(name)
	f.permission(id, store.Permission{Remote: true})
	return id
}
