package hub

import (
	"context"
	"net/http"
	"net/url"
	"time"
)

// The room's time zone: its browser tells websites the one of where they see
// the room, its VPN's server or this server (vpn.Manager.Zone). The room's
// helper (worker/play.py) hands it to Firefox, which changes it in open tabs
// too. Only what websites see changes, not the desktop's clock.

// The room is told again every so often, as its helper may have restarted,
// and sooner if it did not answer. Variables for tests.
var (
	zoneInterval = 30 * time.Second
	zoneRetry    = 5 * time.Second
)

func (r *Room) watchZone(ctx context.Context) {
	told := ""
	for {
		wait := zoneInterval
		if !r.tellZone(ctx, &told) {
			wait = zoneRetry
		}
		select {
		case <-ctx.Done():
			return
		case <-r.zoneDue:
		case <-time.After(wait):
		}
	}
}

// zoneSoon has the room told its time zone now: it may have changed.
func (r *Room) zoneSoon() {
	select {
	case r.zoneDue <- struct{}{}:
	default: // about to be
	}
}

// tellZone reports whether the room's helper answered, or did not need to.
func (r *Room) tellZone(ctx context.Context, told *string) bool {
	if r.Hibernating() {
		return true // so is the helper; waking up tells it
	}
	zone, ok := r.hub.VPNs.Zone(ctx, r.Name)
	if !ok {
		return true
	}
	status, _, err := askHelper(ctx, r.helperTransport(true), http.MethodPost, r.zoneURL+"?zone="+url.QueryEscape(zone), r.playToken, 5*time.Second)
	if err != nil {
		return false
	}
	// Anything else is a room image from before this.
	if status == http.StatusNoContent && zone != *told {
		*told = zone
		r.log.Info("time zone for websites", "zone", zone)
	}
	return true
}
