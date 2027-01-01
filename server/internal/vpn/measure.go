package vpn

import (
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"cozycast/internal/tunnel"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"
)

// target is a server to ping.
type target struct {
	id  string
	cfg Config
}

type answer struct {
	id   string
	took time.Duration
}

// How long servers have to answer a ping. A variable for tests.
var pingTime = 2 * time.Second

// ping greets servers as a client does (WireGuard's handshake, one packet each
// way) and passes on who answers, and how fast, as it comes in; it closes the
// channel at the end. Not for servers a room is connected to: with the same
// key from elsewhere, they would answer here instead.
func ping(ctx context.Context, targets []target) <-chan answer {
	answers := make(chan answer, len(targets))
	byKey := map[tunnel.Key][]target{}
	for _, t := range targets {
		byKey[t.cfg.PrivateKey] = append(byKey[t.cfg.PrivateKey], t)
	}
	go func() {
		defer close(answers)
		ctx, cancel := context.WithTimeout(ctx, pingTime)
		defer cancel()
		done := make(chan struct{})
		for _, group := range byKey {
			go func() {
				defer func() { done <- struct{}{} }()
				if err := pingAs(ctx, group, answers); err != nil {
					slog.Warn("ping VPN servers", "err", err)
				}
			}()
		}
		for range byKey {
			<-done
		}
	}()
	return answers
}

// pingAs pings servers that know the same key.
func pingAs(ctx context.Context, targets []target, answers chan<- answer) error {
	cfg := targets[0].cfg
	tdev, _, err := netstack.CreateNetTUN(cfg.Addresses, cfg.DNS, cfg.MTU)
	if err != nil {
		return err
	}
	dev := device.NewDevice(tdev, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	defer dev.Close()
	if err := dev.IpcSet("private_key=" + hex.EncodeToString(cfg.PrivateKey[:]) + "\n"); err != nil {
		return err
	}
	if err := dev.Up(); err != nil {
		return err
	}
	type sent struct {
		id string
		at time.Time
	}
	waiting := map[string]sent{} // by public key
	for _, t := range targets {
		endpoint, err := resolve(ctx, t.cfg.Endpoint)
		if err != nil {
			continue
		}
		key := hex.EncodeToString(t.cfg.PublicKey[:])
		peer := fmt.Sprintf("public_key=%s\nendpoint=%s\n", key, endpoint)
		if t.cfg.PresharedKey != (tunnel.Key{}) {
			peer += fmt.Sprintf("preshared_key=%s\n", hex.EncodeToString(t.cfg.PresharedKey[:]))
		}
		waiting[key] = sent{t.id, time.Now()}
		// Keeping alive a connection that is not there greets the server.
		if err := dev.IpcSet(peer + "persistent_keepalive_interval=60\n"); err != nil {
			delete(waiting, key)
		}
	}
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for len(waiting) > 0 {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
		text, err := dev.IpcGet()
		if err != nil {
			return err
		}
		for key, at := range handshakes(text) {
			if s, ok := waiting[key]; ok {
				delete(waiting, key)
				answers <- answer{s.id, max(at.Sub(s.at), time.Millisecond)}
			}
		}
	}
	return nil
}

// handshakes reads when each peer, by its public key, last shook hands.
func handshakes(text string) map[string]time.Time {
	list := map[string]time.Time{}
	var key string
	var sec, nsec int64
	for _, line := range strings.Split(text, "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "public_key":
			key, sec = v, 0
		case "last_handshake_time_sec":
			fmt.Sscan(v, &sec)
		case "last_handshake_time_nsec":
			if fmt.Sscan(v, &nsec); sec > 0 {
				list[key] = time.Unix(sec, nsec)
			}
		}
	}
	return list
}

const (
	// Cloudflare's trace says which address asks, and the country it is in.
	traceURL = "https://www.cloudflare.com/cdn-cgi/trace"
	// A large file on a network that is near everywhere and does not refuse
	// VPNs, as speed tests do.
	speedURL = "https://dl.google.com/linux/direct/google-chrome-stable_current_amd64.deb"

	speedTime = 4 * time.Second
	maxSpeed  = 40 << 20 // bytes to load at most
)

// TestResult is how a VPN's server looks from a room.
type TestResult struct {
	Address string `json:"address"` // what websites see
	Country string `json:"country"` // like "SE"; "" if unknown
	Ping    int    `json:"ping"`    // ms to a website nearby and back; 0 = not known
	Speed   int64  `json:"speed"`   // bit/s; 0 = not known
}

// dial connects to host:port through the VPN, and says how long the website
// took to answer.
func (t *Tunnel) dial(ctx context.Context, address string) (net.Conn, time.Duration, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, 0, err
	}
	ips, err := t.Lookup(ctx, host)
	if err != nil {
		return nil, 0, err
	}
	n, err := net.DefaultResolver.LookupPort(ctx, "tcp", port)
	if err != nil {
		return nil, 0, err
	}
	err = fmt.Errorf("vpn: %s has no address", host)
	for _, ip := range ips {
		began := time.Now()
		var c net.Conn
		if c, err = t.Dial(ctx, netip.AddrPortFrom(ip, uint16(n))); err == nil {
			return c, time.Since(began), nil
		}
	}
	return nil, 0, err
}

func (t *Tunnel) get(ctx context.Context, url string) (*http.Response, error) {
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, address string) (net.Conn, error) {
			c, _, err := t.dial(ctx, address)
			return c, err
		}}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// readTrace reads the address and the country from Cloudflare's trace; "" for
// what it does not say.
func readTrace(body string) (address, country string) {
	for _, line := range strings.Split(body, "\n") {
		switch k, v, _ := strings.Cut(strings.TrimSpace(line), "="); k {
		case "ip":
			address = v
		case "loc":
			if isCountry(v) {
				country = v
			}
		}
	}
	return address, country
}

// outside is the address websites see, its country, and how far they are.
func (t *Tunnel) outside(ctx context.Context, page string) (TestResult, error) {
	var r TestResult
	res, err := t.get(ctx, page)
	if err != nil {
		return r, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<10))
	if err != nil {
		return r, err
	}
	r.Address, r.Country = readTrace(string(body))
	if _, err := netip.ParseAddr(r.Address); err != nil {
		return TestResult{}, fmt.Errorf("vpn: the test page answered %d without an address", res.StatusCode)
	}
	// Connected by now: the way there and back is all that is left.
	if u, err := url.Parse(page); err == nil {
		port := u.Port()
		if port == "" {
			port = u.Scheme
		}
		if c, took, err := t.dial(ctx, net.JoinHostPort(u.Hostname(), port)); err == nil {
			c.Close()
			r.Ping = int(max(took, time.Millisecond).Milliseconds())
		}
	}
	return r, nil
}

// speed loads a file for a few seconds: what its best second made, in bit/s.
func (t *Tunnel) speed(ctx context.Context, url string) (int64, error) {
	ctx, cancel := context.WithTimeout(ctx, speedTime+5*time.Second)
	defer cancel()
	res, err := t.get(ctx, url)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("vpn: the speed test's page answered %d", res.StatusCode)
	}
	began := time.Now()
	windowBegan, window, total := began, 0, 0
	var best float64
	buf := make([]byte, 64<<10)
	for {
		n, err := res.Body.Read(buf)
		window += n
		total += n
		spent := time.Since(windowBegan)
		over := err != nil || total >= maxSpeed || time.Since(began) > speedTime
		// A second's worth; less only for a file that was there sooner.
		if spent >= time.Second || (over && best == 0 && spent > 0) {
			best = max(best, float64(window)*8/spent.Seconds())
			windowBegan, window = time.Now(), 0
		}
		if over {
			if err != nil && err != io.EOF && best == 0 {
				return 0, err
			}
			return int64(best), nil
		}
	}
}
