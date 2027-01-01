package egress

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

// wayTo leads every address and name to one server; to none if it is empty.
type wayTo string

func (w wayTo) Lookup(context.Context, string) ([]netip.Addr, error) {
	if w == "" {
		return nil, ErrDown
	}
	return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
}

func (w wayTo) Dial(ctx context.Context, _ netip.AddrPort) (net.Conn, error) {
	if w == "" {
		return nil, ErrDown
	}
	return Direct.Dial(ctx, netip.MustParseAddrPort(string(w)))
}

func site(t *testing.T, name string) wayTo {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, name) }))
	t.Cleanup(srv.Close)
	return wayTo(srv.Listener.Addr().String())
}

func exitProxy(t *testing.T, exit *Exit) (client *http.Client, address string) {
	p := New()
	p.Exit = func(context.Context, netip.Addr) (*Exit, error) {
		if exit == nil {
			return nil, errors.New("nobody's")
		}
		return exit, nil
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	proxyURL, _ := url.Parse(srv.URL)
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}, srv.Listener.Addr().String()
}

func get(t *testing.T, c *http.Client) (int, string) {
	t.Helper()
	res, err := c.Get("http://site.example/")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(body)
}

// After a switch nothing goes the old way any more: not the connection plain
// HTTP keeps for the next request, and not an open tunnel.
func TestSwitchLeavesNothingBehind(t *testing.T) {
	before, after := site(t, "before"), site(t, "after")
	exit := NewExit(before)
	client, address := exitProxy(t, exit)
	if _, body := get(t, client); body != "before" {
		t.Fatalf("at first: %q", body)
	}
	conn, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprint(conn, "CONNECT site.example:443 HTTP/1.1\r\nHost: site.example:443\r\n\r\n")
	in := bufio.NewReader(conn)
	if res, err := http.ReadResponse(in, &http.Request{Method: http.MethodConnect}); err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("tunnel: %v %v", res, err)
	}

	exit.Switch(after)
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := in.ReadByte(); !errors.Is(err, io.EOF) {
		t.Errorf("the tunnel outlived the switch: %v", err)
	}
	if _, body := get(t, client); body != "after" {
		t.Errorf("after the switch: %q", body)
	}
	// No way at all is not the way before.
	exit.Switch(wayTo(""))
	if status, body := get(t, client); status != http.StatusBadGateway || body != "The room's VPN is not connected.\n" {
		t.Errorf("without a way: %d %q", status, body)
	}
}

// A connection that was being made when the way changed is not used.
func TestSwitchWhileConnecting(t *testing.T) {
	dialing, finish := make(chan struct{}), make(chan struct{})
	slow := slowWay{wayTo: site(t, "before"), dialing: dialing, finish: finish}
	exit := NewExit(slow)
	p := New()
	failed := make(chan error, 1)
	go func() {
		_, err := p.dial(context.Background(), exit, "site.example:80")
		failed <- err
	}()
	<-dialing
	exit.Switch(wayTo(""))
	close(finish)
	if err := <-failed; !errors.Is(err, errSwitched) {
		t.Fatalf("got %v", err)
	}
	if len(exit.open) != 0 {
		t.Fatal("it is still open")
	}
}

type slowWay struct {
	wayTo
	dialing, finish chan struct{}
}

func (w slowWay) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	close(w.dialing)
	<-w.finish
	return w.wayTo.Dial(ctx, to)
}

func TestClosedConnectionsAreForgotten(t *testing.T) {
	exit := NewExit(site(t, "x"))
	c, err := New().dial(context.Background(), exit, "site.example:80")
	if err != nil || len(exit.open) != 1 {
		t.Fatalf("%v, %d open", err, len(exit.open))
	}
	c.Close()
	if len(exit.open) != 0 {
		t.Fatal("still kept")
	}
}

func TestClientWithoutExitIsRefused(t *testing.T) {
	client, _ := exitProxy(t, nil)
	if status, _ := get(t, client); status != http.StatusServiceUnavailable {
		t.Fatalf("status %d", status)
	}
}

// deafWay answers on one address only; the others never do.
type deafWay struct {
	wayTo
	ips    []netip.Addr
	answer netip.Addr
}

func (w deafWay) Lookup(context.Context, string) ([]netip.Addr, error) { return w.ips, nil }
func (w deafWay) Dial(ctx context.Context, to netip.AddrPort) (net.Conn, error) {
	if to.Addr() != w.answer {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return w.wayTo.Dial(ctx, to)
}

// Addresses that lead nowhere do not hold up the one that answers.
func TestDeafAddressesAreNotWaitedFor(t *testing.T) {
	was := dialStagger
	dialStagger = 5 * time.Millisecond
	defer func() { dialStagger = was }()
	ip := netip.MustParseAddr
	way := deafWay{site(t, "x"), []netip.Addr{ip("2606:4700::1"), ip("2606:4700::2"), ip("1.1.1.1")}, ip("1.1.1.1")}
	began := time.Now()
	c, err := New().dial(context.Background(), NewExit(way), "site.example:80")
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if took := time.Since(began); took > 2*time.Second {
		t.Fatalf("took %s", took)
	}
	turns := takeTurns([]netip.AddrPort{netip.AddrPortFrom(way.ips[0], 1), netip.AddrPortFrom(way.ips[1], 1), netip.AddrPortFrom(way.ips[2], 1)})
	if !turns[1].Addr().Is4() {
		t.Errorf("IPv4 is not second: %v", turns)
	}
}
