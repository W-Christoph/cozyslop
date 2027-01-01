package egress

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// Way is a way out to the internet: from this machine (Direct) or through a
// VPN (internal/vpn).
type Way interface {
	// Lookup finds a host name's addresses, asking where the way leads.
	Lookup(ctx context.Context, host string) ([]netip.Addr, error)
	// Dial connects to an address over TCP.
	Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error)
}

// ErrDown is a Way's answer while it leads nowhere. There is no other way
// then: a room with a VPN never goes out without it.
var ErrDown = errors.New("egress: the VPN is not connected")

var errSwitched = errors.New("egress: the way out changed")

// Direct is the way out from this machine: websites see its address.
var Direct Way = direct{}

type direct struct{}

func (direct) Lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func (direct) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", to.String())
}

// Exit is where one room's connections go out, and all it has open: when the
// way changes, none stays on the old one. That includes plain HTTP's kept
// for the next request, so each room has its own.
type Exit struct {
	mu        sync.Mutex
	way       Way
	turn      int // counts the changes of way
	open      map[net.Conn]struct{}
	transport *http.Transport // for plain HTTP; made when first used
}

func NewExit(way Way) *Exit {
	return &Exit{way: way, open: map[net.Conn]struct{}{}}
}

// Switch has everything from now on go out another way, and ends what is
// open.
func (e *Exit) Switch(way Way) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.way = way
	e.turn++
	for c := range e.open {
		c.Close()
	}
	clear(e.open)
	e.transport = nil
}

func (e *Exit) current() (Way, int) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.way, e.turn
}

// keep takes a new connection of that turn, unless the way changed while it
// was being made.
func (e *Exit) keep(c net.Conn, turn int) (net.Conn, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if turn != e.turn {
		c.Close()
		return nil, errSwitched
	}
	e.open[c] = struct{}{}
	return &kept{c, e}, nil
}

// kept is a connection its exit knows of until it is closed.
type kept struct {
	net.Conn
	exit *Exit
}

func (k *kept) Close() error {
	k.exit.mu.Lock()
	delete(k.exit.open, k.Conn)
	k.exit.mu.Unlock()
	return k.Conn.Close()
}

func (e *Exit) http(p *Proxy) *http.Transport {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.transport == nil {
		e.transport = &http.Transport{
			DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
				return p.dial(ctx, e, address)
			},
			MaxIdleConns: 100, IdleConnTimeout: 90 * time.Second,
		}
	}
	return e.transport
}

const dialTimeout = 10 * time.Second

// After this long without an answer the next address is tried beside the
// one before. A variable for tests.
var dialStagger = 250 * time.Millisecond

// dialAny connects to the first of a host's addresses that answers. IPv6 and
// IPv4 take turns: one of them may lead nowhere, without saying so.
func dialAny(ctx context.Context, way Way, to []netip.AddrPort) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	to = takeTurns(to)
	type result struct {
		c   net.Conn
		err error
	}
	results := make(chan result, len(to))
	started, waiting := 0, 0
	timer := time.NewTimer(dialStagger)
	defer timer.Stop()
	next := func() {
		if started == len(to) {
			return
		}
		address := to[started]
		started++
		waiting++
		timer.Reset(dialStagger)
		go func() {
			c, err := way.Dial(ctx, address)
			results <- result{c, err}
		}()
	}
	next()
	for {
		select {
		case <-timer.C:
			next()
		case r := <-results:
			waiting--
			if r.err != nil {
				if next(); waiting == 0 {
					return nil, r.err
				}
				continue
			}
			go func() {
				for range waiting {
					if late := <-results; late.err == nil {
						late.c.Close()
					}
				}
			}()
			return r.c, nil
		}
	}
}

func takeTurns(list []netip.AddrPort) []netip.AddrPort {
	var first, second []netip.AddrPort
	for _, a := range list {
		if a.Addr().Is4() == list[0].Addr().Is4() {
			first = append(first, a)
		} else {
			second = append(second, a)
		}
	}
	turns := make([]netip.AddrPort, 0, len(list))
	for i := range max(len(first), len(second)) {
		if i < len(first) {
			turns = append(turns, first[i])
		}
		if i < len(second) {
			turns = append(turns, second[i])
		}
	}
	return turns
}
