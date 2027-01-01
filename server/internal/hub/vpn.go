package hub

import (
	"context"
	"errors"
	"reflect"

	"cozycast/internal/vpn"
)

// The room's VPN: what its browsing goes through, chosen among the ones
// admins saved (internal/vpn) by whoever may use the remote, who could reach
// any website anyway. The stream to the viewers does not go through it.

// vpnLocked is the room's VPN as its tabs are told; nil if there is none to
// switch to.
func (r *Room) vpnLocked() *RoomVPN {
	if r.hub.VPNs == nil || !r.proxied {
		return nil
	}
	list := r.hub.VPNs.List()
	if len(list) == 0 {
		return nil
	}
	view := &RoomVPN{Choices: make([]VPNChoice, len(list))}
	view.ID, view.State = r.hub.VPNs.Room(r.Name)
	for i, v := range list {
		view.Choices[i] = VPNChoice{ID: v.ID, Name: v.Name, Country: v.Country}
	}
	return view
}

// vpnsChanged tells the tabs about a VPN that was added or switched, or that
// connected.
func (h *Hub) vpnsChanged() {
	for _, r := range h.Rooms() {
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

// switchVPN switches the room to a VPN, or to none (0), for a tab. That
// changes what everyone watches, like the remote does: it needs that right,
// and respects who owns the remote.
func (r *Room) switchVPN(ctx context.Context, c *Client, id int64) error {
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
	if !r.vpnSwitch.Allow(r.Name) {
		return &userError{"The VPN was switched many times just now. Try again in a few seconds."}
	}
	if now, _ := r.hub.VPNs.Room(r.Name); now == id {
		return nil
	}
	// Finished even if the tab hangs up: half a switch would be neither.
	err := r.hub.VPNs.Use(context.WithoutCancel(ctx), r.Name, id)
	if errors.Is(err, vpn.ErrNotFound) {
		return &userError{"That VPN was removed."}
	}
	if err != nil {
		return err
	}
	r.log.Info("switched VPN", "vpn", id)
	name := ""
	for _, v := range r.hub.VPNs.List() {
		if v.ID == id {
			name = v.Name
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.broadcastLocked(vpnSwitchedMsg{Type: "vpn_switched", By: r.userLocked(c.m).Nickname, Name: name}, c.m)
	return nil
}
