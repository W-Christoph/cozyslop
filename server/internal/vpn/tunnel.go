// Package vpn leads rooms' connections to the internet through WireGuard
// VPNs, such as Mullvad's or Proton's (docs/architecture.md, "VPN"). Like
// internal/tunnel it runs in the process, in userspace (wireguard-go on
// gVisor's network stack): no root, capability, kernel module or network
// interface. Nothing but the rooms' browsing goes through it.
package vpn

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"cozycast/internal/tunnel"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

type State string

const (
	Connecting State = "connecting"
	Up         State = "up"
	Down       State = "down"
)

// Variables for tests.
var (
	// How long a server may take for its first answer.
	connectTime = 15 * time.Second
	// A WireGuard session ends this long after its handshake. It is renewed
	// after two minutes, so one this old was not.
	sessionTime = 3 * time.Minute
	// A server that got something and has nothing to say answers after 10 s
	// with a keepalive. Without one WireGuard asks for a new session, after
	// 15 s and again after 20: nothing at all for this long, and it is gone.
	answerTime = 25 * time.Second
)

// Our own keepalive, the one thing sent that gets no answer. Anything else is
// more than two of them.
const keepaliveSize = 32

// Tunnel is a connection to a VPN's server. It is an egress.Way.
type Tunnel struct {
	cfg    Config
	dev    *device.Device
	net    *netstack.Net
	opened time.Time

	mu sync.Mutex
	// What State saw last, and since when something sent has had no answer;
	// zero = nothing has.
	sent, received uint64
	unanswered     time.Time
}

// Open starts connecting to the config's server. It does not wait for it to
// answer: see State.
func Open(ctx context.Context, cfg Config) (*Tunnel, error) {
	endpoint, err := resolve(ctx, cfg.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("vpn: find the server: %w", err)
	}
	tdev, tnet, err := netstack.CreateNetTUN(cfg.Addresses, cfg.DNS, cfg.MTU)
	if err != nil {
		return nil, fmt.Errorf("vpn: %w", err)
	}
	log := slog.With("component", "vpn")
	dev := device.NewDevice(tdev, conn.NewDefaultBind(), &device.Logger{
		Verbosef: func(string, ...any) {},
		Errorf:   func(format string, args ...any) { log.Warn(fmt.Sprintf(format, args...)) },
	})
	var b strings.Builder
	fmt.Fprintf(&b, "private_key=%s\npublic_key=%s\nendpoint=%s\npersistent_keepalive_interval=%d\n",
		hex.EncodeToString(cfg.PrivateKey[:]), hex.EncodeToString(cfg.PublicKey[:]), endpoint, cfg.Keepalive)
	if cfg.PresharedKey != (tunnel.Key{}) {
		fmt.Fprintf(&b, "preshared_key=%s\n", hex.EncodeToString(cfg.PresharedKey[:]))
	}
	for _, p := range cfg.AllowedIPs {
		fmt.Fprintf(&b, "allowed_ip=%s\n", p)
	}
	if err := errors.Join(dev.IpcSet(b.String()), dev.Up()); err != nil {
		dev.Close()
		return nil, fmt.Errorf("vpn: %w", err)
	}
	return &Tunnel{cfg: cfg, dev: dev, net: tnet, opened: time.Now()}, nil
}

// resolve finds the server, which has to be done outside the VPN.
func resolve(ctx context.Context, endpoint string) (netip.AddrPort, error) {
	if ap, err := netip.ParseAddrPort(endpoint); err == nil {
		return ap, nil
	}
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil {
		return netip.AddrPort{}, err
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return netip.AddrPort{}, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return netip.AddrPort{}, err
	}
	ip := ips[0]
	for _, other := range ips {
		// A container often has no IPv6.
		if other.Unmap().Is4() {
			ip = other
			break
		}
	}
	return netip.AddrPortFrom(ip.Unmap(), uint16(n)), nil
}

// Resolve looks the server's name up again, if it has one: it may have moved.
func (t *Tunnel) Resolve(ctx context.Context) error {
	if _, err := netip.ParseAddrPort(t.cfg.Endpoint); err == nil {
		return nil
	}
	endpoint, err := resolve(ctx, t.cfg.Endpoint)
	if err != nil {
		return err
	}
	return t.dev.IpcSet(fmt.Sprintf("public_key=%s\nupdate_only=true\nendpoint=%s\n", hex.EncodeToString(t.cfg.PublicKey[:]), endpoint))
}

// Close ends the connection. What still goes through it fails.
func (t *Tunnel) Close() { t.dev.Close() }

// stats is when the server last shook hands, zero if never, and the bytes
// sent to it and received from it.
func (t *Tunnel) stats() (handshake time.Time, sent, received uint64) {
	text, err := t.dev.IpcGet()
	if err != nil {
		return
	}
	sc := bufio.NewScanner(strings.NewReader(text))
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), "=")
		switch k {
		case "last_handshake_time_sec":
			if sec, _ := strconv.ParseInt(v, 10, 64); sec > 0 {
				handshake = time.Unix(sec, 0)
			}
		case "tx_bytes":
			sent, _ = strconv.ParseUint(v, 10, 64)
		case "rx_bytes":
			received, _ = strconv.ParseUint(v, 10, 64)
		}
	}
	return
}

// State says whether the server answers. It goes by what changed since it
// was last asked: ask every second or so.
func (t *Tunnel) State() State {
	t.mu.Lock()
	defer t.mu.Unlock()
	handshake, sent, received := t.stats()
	if received != t.received {
		t.unanswered = time.Time{}
	} else if sent-t.sent > 2*keepaliveSize && t.unanswered.IsZero() {
		t.unanswered = time.Now()
	}
	t.sent, t.received = sent, received
	switch {
	case handshake.IsZero():
		if time.Since(t.opened) < connectTime {
			return Connecting
		}
		return Down
	case time.Since(handshake) > sessionTime, !t.unanswered.IsZero() && time.Since(t.unanswered) > answerTime:
		return Down
	}
	return Up
}

// Lookup asks the VPN's name servers, through the VPN.
func (t *Tunnel) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	names, err := t.net.LookupContextHost(ctx, host)
	if err != nil {
		return nil, err
	}
	var ips []netip.Addr
	for _, name := range names {
		if ip, err := netip.ParseAddr(name); err == nil && t.cfg.covers(ip) {
			ips = append(ips, ip)
		}
	}
	return ips, nil
}

// Dial connects through the VPN.
func (t *Tunnel) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	if !t.cfg.covers(to.Addr()) {
		return nil, fmt.Errorf("vpn: the config does not let %s through", to.Addr())
	}
	c, err := t.net.DialContextTCPAddrPort(ctx, to)
	if err != nil {
		return nil, err // not a nil *TCPConn in a net.Conn
	}
	return c, nil
}

// Cloudflare's trace says which address asks, and the country it is in.
const traceURL = "https://www.cloudflare.com/cdn-cgi/trace"

// Outside is the address websites see, and its country, like "SE".
func (t *Tunnel) Outside(ctx context.Context, url string) (address, country string, err error) {
	client := &http.Client{Transport: &http.Transport{DialContext: t.net.DialContext, DisableKeepAlives: true}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", "", err
	}
	res, err := client.Do(req)
	if err != nil {
		return "", "", err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if err != nil {
		return "", "", err
	}
	for _, line := range strings.Split(string(body), "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(line), "="); k {
		case "ip":
			address = v
		case "loc":
			country = v
		}
	}
	if _, err := netip.ParseAddr(address); err != nil {
		return "", "", fmt.Errorf("vpn: the test page answered %d without an address", res.StatusCode)
	}
	if len(country) != 2 {
		country = ""
	}
	return address, country, nil
}
