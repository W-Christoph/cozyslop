// Package vpntest is a VPN service for tests, in the process: a WireGuard
// server with a name server and a website behind it, which nothing but the
// VPN reaches.
package vpntest

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"cozycast/internal/tunnel"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// Site is the website's address, and every name's.
const Site = "93.184.216.34"

// Server answers with its name on every page of the website but /trace,
// which is like the one vpn.Manager.Test asks.
type Server struct {
	Name   string
	Config string // for the client

	dev  *device.Device
	mu   sync.Mutex
	seen []string // names looked up
}

func New(t testing.TB, name, country string) *Server {
	t.Helper()
	fatal := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	own, err := tunnel.GenerateKey()
	fatal(err)
	client, err := tunnel.GenerateKey()
	fatal(err)
	tdev, tnet, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr("10.64.0.1"), netip.MustParseAddr(Site)}, nil, 1420)
	fatal(err)
	s := &Server{Name: name, dev: device.NewDevice(tdev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))}
	t.Cleanup(s.Stop)
	pub := client.Public()
	fatal(s.dev.IpcSet(fmt.Sprintf("private_key=%s\nlisten_port=0\npublic_key=%s\nallowed_ip=10.66.0.2/32\n",
		hex.EncodeToString(own[:]), hex.EncodeToString(pub[:]))))
	fatal(s.dev.Up())
	var port int
	text, err := s.dev.IpcGet()
	fatal(err)
	for _, line := range strings.Split(text, "\n") {
		fmt.Sscanf(line, "listen_port=%d", &port)
	}
	s.Config = fmt.Sprintf("[Interface]\n# Device: Test Device\nPrivateKey = %s\nAddress = 10.66.0.2/32\nDNS = 10.64.0.1\n\n"+
		"[Peer]\nPublicKey = %s\nAllowedIPs = 0.0.0.0/0,::0/0\nEndpoint = 127.0.0.1:%d\n", client, own.Public(), port)

	dns, err := tnet.ListenUDPAddrPort(netip.MustParseAddrPort("10.64.0.1:53"))
	fatal(err)
	go s.answerNames(dns)
	web, err := tnet.ListenTCPAddrPort(netip.MustParseAddrPort(Site + ":80"))
	fatal(err)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trace" {
			fmt.Fprintf(w, "fl=1\nip=198.51.100.7\nloc=%s\n", country)
			return
		}
		io.WriteString(w, s.Name)
	})}
	go srv.Serve(web)
	t.Cleanup(func() { srv.Close() })
	return s
}

// Stop is the server going away without a word.
func (s *Server) Stop() { s.dev.Close() }

// Seen are the names looked up so far.
func (s *Server) Seen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.seen...)
}

// answerNames gives every name the site's address, and no IPv6 one.
func (s *Server) answerNames(c net.PacketConn) {
	buf := make([]byte, 1500)
	for {
		n, from, err := c.ReadFrom(buf)
		if err != nil {
			return
		}
		q := buf[:n]
		name, end := "", 12
		for end < n && q[end] != 0 {
			label := int(q[end])
			name += string(q[end+1:end+1+label]) + "."
			end += label + 1
		}
		end += 5 // the last, empty label, type and class
		kind := binary.BigEndian.Uint16(q[end-4:])
		s.mu.Lock()
		s.seen = append(s.seen, name)
		s.mu.Unlock()
		answer := append([]byte{q[0], q[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, q[12:end]...)
		if kind == 1 {
			answer[7] = 1
			answer = append(answer, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4)
			site := netip.MustParseAddr(Site).As4()
			answer = append(answer, site[:]...)
		}
		c.WriteTo(answer, from)
	}
}
