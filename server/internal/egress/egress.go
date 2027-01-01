// Package egress is the way out to the internet for the rooms. A room on the
// server has no network but the one to the server, and its apps use this
// proxy. A room on another computer (docs/home-hosting.md) has none but the
// one to its agent, which carries a proxy there through the tunnel to this
// one. Websites therefore see the server's address, or that of the VPN the
// room is switched to (Exit, internal/vpn), host names are looked up there,
// and nothing reaches private networks: neither the home's nor the server's.
package egress

import (
	"bufio"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"strconv"
	"sync"
)

// Port is where the proxy listens on the server's tunnel address.
const Port = 3128

var errDenied = errors.New("egress: destination not allowed")

// Not public, though Go does not flag them: carrier-grade NAT, the IETF
// protocol block, benchmarking, documentation and reserved ranges.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("2001:db8::/32"),
}

// Public reports whether ip is an ordinary internet address: not loopback,
// private, link-local (cloud metadata lives there), multicast or otherwise
// special.
func Public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, p := range special {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// Proxy is an HTTP proxy (CONNECT, and plain HTTP with absolute URLs).
type Proxy struct {
	// Allow decides which addresses may be reached; nil means Public.
	Allow func(netip.Addr) bool
	// BlockedPorts are never reached, e.g. 25: mail from a VPS invites
	// abuse complaints.
	BlockedPorts map[uint16]bool
	// Own is the server's public address, if known. From here it leads to
	// the machine itself, past a firewall in front of it: only its website
	// may be reached.
	Own netip.Addr
	// MaxPerClient bounds the connections and requests one address (a room)
	// has under way at once: each costs the server two open files, and the
	// website needs some too. 0 means no bound.
	MaxPerClient int
	// Exit finds the exit of the room at an address; its error refuses the
	// request. nil = all share one, straight from this machine.
	Exit func(ctx context.Context, client netip.Addr) (*Exit, error)
	Log  *slog.Logger

	shared *Exit

	mu     sync.Mutex
	active map[string]int // connections and requests under way, by address
}

// New is the proxy with the defaults: public addresses, no port 25, and far
// more connections than Firefox opens through a proxy (32, and WebSockets).
func New() *Proxy {
	return &Proxy{BlockedPorts: map[uint16]bool{25: true}, MaxPerClient: 512, shared: NewExit(Direct)}
}

func (p *Proxy) allow(ip netip.Addr) bool {
	if p.Allow != nil {
		return p.Allow(ip)
	}
	return Public(ip)
}

// Dial connects to host:port from this machine, if one of its addresses is
// allowed.
func (p *Proxy) Dial(ctx context.Context, network, address string) (net.Conn, error) {
	return p.dial(ctx, p.shared, address)
}

// dial connects to host:port through the exit if one of its addresses is
// allowed. The address checked is the address dialed, so a name cannot
// resolve to a public address for the check and a private one for the
// connection.
func (p *Proxy) dial(ctx context.Context, exit *Exit, address string) (net.Conn, error) {
	host, portText, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 || p.BlockedPorts[uint16(port)] {
		return nil, errDenied
	}
	way, turn := exit.current()
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else if ips, err = way.Lookup(ctx, host); err != nil {
		return nil, err
	}
	var to []netip.AddrPort
	for _, ip := range ips {
		if !p.allow(ip) || (ip.Unmap() == p.Own && port != 80 && port != 443) {
			continue
		}
		to = append(to, netip.AddrPortFrom(ip.Unmap(), uint16(port)))
	}
	if len(to) == 0 {
		return nil, errDenied
	}
	c, err := dialAny(ctx, way, to)
	if err != nil {
		return nil, err
	}
	return exit.keep(c, turn)
}

// enter counts a connection or request of client, unless it has too many
// already; leave takes it back.
func (p *Proxy) enter(client string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.MaxPerClient > 0 && p.active[client] >= p.MaxPerClient {
		return false
	}
	if p.active == nil {
		p.active = map[string]int{}
	}
	p.active[client]++
	return true
}

func (p *Proxy) leave(client string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active[client]--; p.active[client] == 0 {
		delete(p.active, client)
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	client, _, _ := net.SplitHostPort(r.RemoteAddr)
	if !p.enter(client) {
		http.Error(w, "too many connections at once", http.StatusServiceUnavailable)
		return
	}
	defer p.leave(client)
	exit := p.shared
	if p.Exit != nil {
		ip, _ := netip.ParseAddr(client)
		var err error
		if exit, err = p.Exit(r.Context(), ip.Unmap()); err != nil {
			if p.Log != nil {
				p.Log.Warn("egress refused", "err", err)
			}
			http.Error(w, "no way out for this room", http.StatusServiceUnavailable)
			return
		}
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r, exit)
		return
	}
	if !r.URL.IsAbs() || r.URL.Scheme != "http" {
		http.Error(w, "this is a proxy", http.StatusBadRequest)
		return
	}
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = r.URL
			pr.Out.Host = r.URL.Host
		},
		Transport: exit.http(p),
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			p.refuse(w, r.Host, err)
		},
	}
	rp.ServeHTTP(w, r)
}

func (p *Proxy) connect(w http.ResponseWriter, r *http.Request, exit *Exit) {
	up, err := p.dial(r.Context(), exit, r.Host)
	if err != nil {
		p.refuse(w, r.Host, err)
		return
	}
	defer up.Close()
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "cannot tunnel", http.StatusInternalServerError)
		return
	}
	down, buf, err := hj.Hijack()
	if err != nil {
		return
	}
	defer down.Close()
	if _, err := io.WriteString(down, "HTTP/1.1 200 Connection Established\r\n\r\n"); err != nil {
		return
	}
	splice(down, buf.Reader, up)
}

// splice copies both ways until either side ends; buffered holds what the
// client sent after its request.
func splice(down net.Conn, buffered *bufio.Reader, up net.Conn) {
	done := make(chan struct{}, 2)
	go func() { io.Copy(up, buffered); done <- struct{}{} }()
	go func() { io.Copy(down, up); done <- struct{}{} }()
	<-done
}

// refuse answers a request that cannot go through. A refusal is logged with
// the port only: the host may be where someone in the room tried to go.
func (p *Proxy) refuse(w http.ResponseWriter, host string, err error) {
	if errors.Is(err, errDenied) {
		if p.Log != nil {
			_, port, err := net.SplitHostPort(host)
			if err != nil {
				port = "80" // plain HTTP without one
			}
			p.Log.Info("egress refused", "port", port)
		}
		http.Error(w, "destination not allowed", http.StatusForbidden)
		return
	}
	if errors.Is(err, ErrDown) {
		http.Error(w, "The room's VPN is not connected.", http.StatusBadGateway)
		return
	}
	http.Error(w, "cannot reach "+host, http.StatusBadGateway)
}
