package hub

import (
	"context"
	"fmt"
	"strconv"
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

	sweden, err := m.Add(f.ctx, "wg-SE-1", fmt.Sprintf(vpnConfig, 9))
	requireOK(t, err)
	got := g.wait(t, "vpn").(vpnMsg).VPN
	requireEqual(t, got.Choice, "")
	requireEqual(t, got.State, "")
	requireEqual(t, len(got.Services), 1)
	requireEqual(t, got.Services[0].Countries[0].Code, "SE")
	requireEqual(t, got.Services[0].Countries[0].Servers, 1)
	place := got.Services[0].ID + ":SE"
	id := strconv.FormatInt(sweden.ID, 10)
	h.wait(t, "vpn")

	// It takes the remote right, and nobody else owning the remote.
	f.r.Handle(f.ctx, guest, ClientMsg{Type: "vpn", Choice: id})
	expectError(t, g, notAllowed)
	other, o := f.join(f.remote("other"))
	f.r.setHost(holder.ID)
	f.r.Handle(f.ctx, other, ClientMsg{Type: "vpn", Choice: id, Ref: 7})
	refused := o.wait(t, "error").(errorMsg)
	requireEqual(t, refused.Message, "holder nick owns the remote.")
	requireEqual(t, refused.Ref, 7)
	if m.Room(f.r.Name).Choice != "" {
		t.Fatal("switched without the right to")
	}

	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn", Choice: id})
	got = g.wait(t, "vpn").(vpnMsg).VPN
	requireEqual(t, got.Choice, id)
	requireEqual(t, got.Server.Name, "wg-SE-1")
	requireEqual(t, got.State, vpn.Connecting)
	requireEqual(t, g.wait(t, "vpn_switched").(vpnSwitchedMsg), vpnSwitchedMsg{Type: "vpn_switched", By: "holder nick", Country: "SE", Name: "wg-SE-1"})
	// Who joins now is told at once.
	_, late := f.join(anon("late"))
	requireEqual(t, late.wait(t, "welcome").(welcomeMsg).VPN.Choice, id)

	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn", Choice: "99"})
	expectError(t, h, "That VPN was removed.")
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn"})
	requireEqual(t, g.wait(t, "vpn_switched").(vpnSwitchedMsg).Name, "")
	if m.Room(f.r.Name).Choice != "" {
		t.Fatal("still on a VPN")
	}
	requireEqual(t, h.count("vpn_switched"), 0)

	// A country: any server there.
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn", Choice: place})
	requireEqual(t, g.wait(t, "vpn_switched").(vpnSwitchedMsg), vpnSwitchedMsg{Type: "vpn_switched", By: "holder nick", Country: "SE"})
	for got = g.wait(t, "vpn").(vpnMsg).VPN; got.Server == nil; got = g.wait(t, "vpn").(vpnMsg).VPN {
	}
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn_servers", Choice: place})
	requireEqual(t, h.wait(t, "vpn_servers").(vpnServersMsg).Servers[0].ID, id)
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn_test", Choice: place})
	requireEqual(t, h.wait(t, "vpn_tested").(vpnTestedMsg).Place, place)
	// Nobody answers there, so there is nothing to check; and not too often.
	for range 3 {
		f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn_check"})
		expectError(t, h, "The VPN is not connected.")
	}
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn_check"})
	expectError(t, h, "The connection was checked several times just now. Try again in 20 seconds.")
	for _, ask := range []string{"vpn_servers", "vpn_test", "vpn_check"} {
		f.r.Handle(f.ctx, guest, ClientMsg{Type: ask, Choice: place})
		expectError(t, g, notAllowed)
	}
	f.r.Handle(f.ctx, holder, ClientMsg{Type: "vpn"})
	g.wait(t, "vpn_switched")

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
	info, err := m.Add(f.ctx, "wg-SE-1", fmt.Sprintf(vpnConfig, 9))
	requireOK(t, err)
	c, rec := f.join(f.remote("holder"))
	if got := rec.wait(t, "welcome").(welcomeMsg).VPN; got != nil {
		t.Fatalf("offered %+v", got)
	}
	requireEqual(t, len(f.h.VPNRooms()), 0)
	f.r.Handle(f.ctx, c, ClientMsg{Type: "vpn", Choice: fmt.Sprint(info.ID)})
	expectError(t, rec, "This room cannot use a VPN.")
}

// remote is a user who may use the remote.
func (f *fixture) remote(name string) auth.Identity {
	id := f.user(name)
	f.permission(id, store.Permission{Remote: true})
	return id
}
