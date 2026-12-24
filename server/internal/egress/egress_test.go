package egress_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"cozycast/internal/egress"
)

func TestPublic(t *testing.T) {
	for addr, want := range map[string]bool{
		"93.184.216.34": true, "1.1.1.1": true, "2606:4700::1111": true,
		"127.0.0.1": false, "::1": false, "10.77.0.1": false, "172.17.0.1": false, "192.168.1.1": false,
		"169.254.169.254": false, "fe80::1": false, "fd00::1": false, "100.64.0.1": false,
		"0.0.0.0": false, "224.0.0.1": false, "255.255.255.255": false, "203.0.113.5": false,
		"::ffff:192.168.1.1": false, "::ffff:1.1.1.1": true,
	} {
		if got := egress.Public(netip.MustParseAddr(addr)); got != want {
			t.Errorf("Public(%s) = %v", addr, got)
		}
	}
}

// A proxy that may reach the test's loopback "internet" only; what it logs
// goes to log, if not nil.
func proxy(t *testing.T, allowed string, log ...io.Writer) *httptest.Server {
	p := egress.New()
	p.Allow = func(ip netip.Addr) bool { return ip.String() == allowed }
	if len(log) > 0 {
		p.Log = slog.New(slog.NewTextHandler(log[0], nil))
	}
	srv := httptest.NewServer(p)
	t.Cleanup(srv.Close)
	return srv
}

func TestPlainHTTPAndRefusals(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "hello %s", r.URL.Path)
	}))
	defer site.Close()
	var log strings.Builder
	srv := proxy(t, "127.0.0.1", &log)
	proxyURL, _ := url.Parse(srv.URL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	res, err := client.Get(site.URL + "/page")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "hello /page" {
		t.Fatalf("through the proxy: %d %q", res.StatusCode, body)
	}
	// Not allowed: another address (the "home network"), and port 25.
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(site.URL, "http://"))
	for _, target := range []string{"http://127.0.0.2:" + port + "/", "http://127.0.0.1:25/"} {
		res, err := client.Get(target)
		if err != nil || res.StatusCode != http.StatusForbidden {
			t.Errorf("%s: %v %v", target, res.StatusCode, err)
		}
		res.Body.Close()
	}
	// Refusals say the port, never the host.
	if got := log.String(); strings.Count(got, "egress refused") != 2 ||
		!strings.Contains(got, "port="+port) || !strings.Contains(got, "port=25") || strings.Contains(got, "127.0.0") {
		t.Errorf("log: %s", got)
	}
	// Not a proxy request at all.
	res, err = http.Get(srv.URL + "/")
	if err != nil || res.StatusCode != http.StatusBadRequest {
		t.Fatalf("direct request: %v %v", res.StatusCode, err)
	}
}

func TestConnect(t *testing.T) {
	site := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "secret page") }))
	defer site.Close()
	srv := proxy(t, "127.0.0.1")
	proxyURL, _ := url.Parse(srv.URL)
	transport := site.Client().Transport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxyURL)
	res, err := (&http.Client{Transport: transport}).Get(site.URL)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "secret page" {
		t.Fatalf("CONNECT: %q", body)
	}

	// Refused before anything is tunneled.
	conn, err := net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "CONNECT 169.254.169.254:80 HTTP/1.1\r\nHost: 169.254.169.254:80\r\n\r\n")
	reply, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil || reply.StatusCode != http.StatusForbidden {
		t.Fatalf("metadata address: %v %v", reply, err)
	}
}

// A name is checked by the address it resolves to, and that address is the
// one dialed.
func TestNamesAreCheckedByAddress(t *testing.T) {
	p := egress.New()
	p.Allow = func(ip netip.Addr) bool { return false }
	if _, err := p.Dial(context.Background(), "tcp", "localhost:80"); err == nil {
		t.Fatal("dialed a name that resolves to loopback")
	}
}

// The server's own address leads past the firewall in front of it: only its
// website is reachable there.
func TestOwnAddress(t *testing.T) {
	p := egress.New()
	p.Own = netip.MustParseAddr("127.0.0.1")
	p.Allow = func(netip.Addr) bool { return true }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	_, port, _ := net.SplitHostPort(l.Addr().String())
	for _, host := range []string{"127.0.0.1", "::ffff:127.0.0.1"} {
		if c, err := p.Dial(context.Background(), "tcp", net.JoinHostPort(host, port)); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("%s: %v %v", host, c, err)
		}
	}
	// The website's ports are tried: refused by nobody listening, if at all.
	if c, err := p.Dial(context.Background(), "tcp", "127.0.0.1:443"); err == nil {
		c.Close()
	} else if strings.Contains(err.Error(), "not allowed") {
		t.Error("the server's website is out of reach")
	}
}

// One room cannot take all of the server's open files.
func TestMaxPerClient(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "hello") }))
	defer site.Close()
	p := egress.New()
	p.Allow = func(netip.Addr) bool { return true }
	p.MaxPerClient = 2
	srv := httptest.NewServer(p)
	defer srv.Close()
	connect := func() (net.Conn, int) {
		conn, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		fmt.Fprintf(conn, "CONNECT %[1]s HTTP/1.1\r\nHost: %[1]s\r\n\r\n", site.Listener.Addr())
		reply, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodConnect})
		if err != nil {
			t.Fatal(err)
		}
		return conn, reply.StatusCode
	}
	proxyURL, _ := url.Parse(srv.URL)
	client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	get := func() int {
		res, err := client.Get(site.URL)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	first, status := connect()
	if status != http.StatusOK {
		t.Fatalf("first tunnel: %d", status)
	}
	if got := get(); got != http.StatusOK {
		t.Fatalf("request beside a tunnel: %d", got)
	}
	// The request before is over for the client a moment before it is for
	// the proxy.
	eventually(t, "second tunnel", func() bool { _, status := connect(); return status == http.StatusOK })
	if _, status := connect(); status != http.StatusServiceUnavailable {
		t.Errorf("third tunnel: %d", status)
	}
	if got := get(); got != http.StatusServiceUnavailable {
		t.Errorf("request beside two tunnels: %d", got)
	}
	first.Close()
	eventually(t, "request after a tunnel ended", func() bool { return get() == http.StatusOK })
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("refused: " + what)
		}
	}
}
