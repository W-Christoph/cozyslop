package hub

import (
	"context"
	"errors"
	"reflect"
	"strings"

	"cozycast/internal/vpn"
)

// The room's VPN: what its browsing goes through, chosen among what admins
// saved (internal/vpn) by whoever may use the remote, who could reach any
// website anyway. The stream to the viewers does not go through it.

// vpnLocked is the room's VPN as its tabs are told; nil if there is none to
// switch to.
func (r *Room) vpnLocked() *RoomVPN {
	if r.hub.VPNs == nil || !r.proxied {
		return nil
	}
	c := r.hub.VPNs.Room(r.Name)
	if c.Choice == "" && len(c.Services) == 0 {
		return nil
	}
	return &RoomVPN{Choice: c.Choice, State: c.State, Server: c.Server, Services: c.Services}
}

// vpnsChanged tells the tabs about a VPN that was added or switched, or that
// connected.
func (h *Hub) vpnsChanged() {
	for _, r := range h.Rooms() {
		r.zoneSoon()
		r.mu.Lock()
		if view := r.vpnLocked(); !reflect.DeepEqual(view, r.vpnSent) {
			r.vpnSent = view
			r.broadcastLocked(vpnMsg{Type: "vpn", VPN: view}, nil)
		}
		r.mu.Unlock()
	}
}

// VPNRooms are the rooms that can be switched to a VPN.
func (h *Hub) VPNRooms() []string {
	list := []string{}
	for _, r := range h.Rooms() {
		if h.VPNs != nil && r.proxied {
			list = append(list, r.Name)
		}
	}
	return list
}

// switchVPN switches the room to a country, a city, a VPN's server or none
// ("") for a tab. That changes what everyone watches, like the remote does: it needs
// that right, and respects who owns the remote.
func (r *Room) switchVPN(ctx context.Context, c *Client, choice string) error {
	r.mu.Lock()
	allowed, owner := c.m.rights.Remote, r.remoteOwnerLocked(c)
	r.mu.Unlock()
	if !allowed {
		return ErrNotAllowed
	}
	if owner != "" {
		return &userError{owner + " owns the remote."}
	}
	if r.hub.VPNs == nil || !r.proxied {
		return &userError{"This room cannot use a VPN."}
	}
	was := r.hub.VPNs.Room(r.Name)
	if !r.vpnSwitch.Allow(r.Name) {
		return &userError{"The VPN was switched many times just now. Try again in a few seconds."}
	}
	// Finished even if the tab hangs up: half a switch would be neither.
	err := r.hub.VPNs.Use(context.WithoutCancel(ctx), r.Name, choice)
	if errors.Is(err, vpn.ErrNotFound) {
		return &userError{"That VPN was removed."}
	}
	if err != nil {
		return err
	}
	if was.Choice == choice {
		// For a nearer server, at most: the tab waits for an answer.
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.clients[c.ID] == c {
			c.send(vpnMsg{Type: "vpn", VPN: r.vpnLocked()})
		}
		return nil
	}
	r.log.Info("switched VPN", "vpn", choice)
	msg := vpnSwitchedMsg{Type: "vpn_switched"}
	if now := r.hub.VPNs.Room(r.Name); now.Choice == choice && choice != "" {
		if now.Server != nil && now.Server.ID == choice {
			msg.Country, msg.Name = now.Server.Country, now.Server.Name
		} else {
			_, place, _ := strings.Cut(choice, ":")
			msg.Country, _, _ = strings.Cut(place, "/")
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	msg.By = r.userLocked(c.m).Nickname
	r.broadcastLocked(msg, c.m)
	return nil
}

// listVPNServers tells a tab which servers there are in a country.
func (r *Room) listVPNServers(ctx context.Context, c *Client, place string) error {
	if err := r.mayUseVPNs(c); err != nil {
		return err
	}
	r.tellVPN(c, vpnServersMsg{Type: "vpn_servers", Place: place, Servers: r.hub.VPNs.In(place)})
	return nil
}

// testVPNs measures for a tab how far the servers in a place are, and tells
// everyone. Only on request: each ping is a greeting to a server that is not
// used.
func (r *Room) testVPNs(ctx context.Context, c *Client, place string) error {
	if err := r.mayUseVPNs(c); err != nil {
		return err
	}
	if !r.vpnTest.Allow(r.Name) {
		return &userError{"The servers were tested just now. Try again in a few seconds."}
	}
	r.hub.VPNs.Ping(ctx, place)
	if country, _, _ := strings.Cut(place, "/"); !strings.HasSuffix(country, ":") {
		if err := r.listVPNServers(ctx, c, country); err != nil {
			return err
		}
	}
	r.tellVPN(c, vpnTestedMsg{Type: "vpn_tested", Place: place})
	return nil
}

// checkVPN counts for a tab how many packets the room's VPN loses, and tells it
// while it does.
func (r *Room) checkVPN(ctx context.Context, c *Client) error {
	if err := r.mayUseVPNs(c); err != nil {
		return err
	}
	if !r.vpnCheck.Allow(r.Name) {
		return &userError{"The connection was checked several times just now. Try again in 20 seconds."}
	}
	err := r.hub.VPNs.Check(ctx, r.Name, func(server string, check vpn.Check) {
		r.tellVPN(c, vpnCheckMsg{Type: "vpn_check", Server: server, Check: check})
	})
	switch {
	case errors.Is(err, context.Canceled):
		return nil // the tab is gone
	case errors.Is(err, vpn.ErrNoAnswer):
		return &userError{"The VPN is not connected."}
	case errors.Is(err, vpn.ErrNoNames):
		return &userError{"The VPN's name server does not answer, so the connection cannot be checked."}
	}
	return err
}

func (r *Room) mayUseVPNs(c *Client) error {
	r.mu.Lock()
	allowed := c.m.rights.Remote
	r.mu.Unlock()
	if !allowed {
		return ErrNotAllowed
	}
	if r.hub.VPNs == nil || !r.proxied {
		return &userError{"This room cannot use a VPN."}
	}
	return nil
}

func (r *Room) tellVPN(c *Client, msg any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.clients[c.ID] == c {
		c.send(msg)
	}
}
