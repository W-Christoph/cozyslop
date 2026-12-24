// Package node is the agent on a computer that runs a room for a CozyCast
// server elsewhere (docs/home-hosting.md). It pairs with the server once,
// showing a code an admin accepts, then keeps a WireGuard tunnel to it up
// for good: the server reaches the room's neko through the tunnel, and the
// room gets its settings from the server through it.
package node

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"cozycast/internal/egress"
	"cozycast/internal/fwd"
	"cozycast/internal/pairing"
	"cozycast/internal/tunnel"
)

type Config struct {
	Hub      string // the server: "cozy.example.com", or a URL like "http://192.0.2.1:8080"
	Name     string // proposed room name
	StateDir string // keys and pairing, kept across restarts
	EnvFile  string // the room's settings, for its container
	// Forward maps ports on this computer's tunnel address to where the
	// room listens (neko 8080, title 8081, play 8082, hibernate 8083).
	Forward map[int]string
	// ProxyListen is where the room's apps find their HTTP proxy, e.g.
	// ":3128"; it is carried to the server's, the room's only way out.
	ProxyListen string
	// RoomHost is where the room's media port is forwarded to.
	RoomHost string
	Out      io.Writer // messages for the person running it
	// In is where that person answers, nil if nobody can (a container in the
	// background): then it does not pair over plain HTTP.
	In io.Reader

	CheckEvery time.Duration // how often the server is asked for settings; 15 s
	RetryEvery time.Duration // waits after failures; 5 s
}

// state is what the agent remembers in StateDir.
type state struct {
	Hub        string `json:"hub"` // base URL that worked
	PrivateKey string `json:"privateKey"`
	HubKey     string `json:"hubKey,omitempty"`
	TunnelPort int    `json:"tunnelPort,omitempty"`
	Address    string `json:"address,omitempty"`
	HubAddress string `json:"hubAddress,omitempty"`
	Network    string `json:"network,omitempty"`
	Room       string `json:"room,omitempty"`
	Rejected   bool   `json:"rejected,omitempty"`
}

// ErrRejected: an admin said no. The agent remembers it, so that a
// restart does not ask again; deleting its state does.
var ErrRejected = errors.New("an admin rejected this computer; delete the node's state to ask again")

func (c *Config) say(format string, args ...any) {
	fmt.Fprintf(c.Out, format+"\n", args...)
}

// Run pairs if needed, then keeps the tunnel up until ctx ends.
func Run(ctx context.Context, cfg Config) error {
	st, err := paired(ctx, &cfg)
	if err != nil {
		return err
	}
	return connect(ctx, &cfg, st)
}

// Pair only pairs, if that is not done yet: for a terminal, before the agent
// runs in the background.
func Pair(ctx context.Context, cfg Config) error {
	_, err := paired(ctx, &cfg)
	return err
}

// paired returns the state of a paired computer, pairing it if needed.
func paired(ctx context.Context, cfg *Config) (state, error) {
	if cfg.CheckEvery == 0 {
		cfg.CheckEvery = 15 * time.Second
	}
	if cfg.RetryEvery == 0 {
		cfg.RetryEvery = 5 * time.Second
	}
	if cfg.Out == nil {
		cfg.Out = os.Stdout
	}
	st, err := loadState(cfg.StateDir)
	if err != nil {
		return st, err
	}
	if st.Address == "" && !st.Rejected && cfg.Hub != "" && cfg.In == nil && !provesItself(hubURL(cfg.Hub)) {
		cfg.say(`Not paired: %[1]s is plain HTTP, so someone on the way could pose as it.
Pairing asks for the admin's code in a terminal on this computer. Run
  ./cozycast.sh connect %[1]s
or, without the script,
  COZYCAST_HUB=%[1]s docker compose -f compose.node.yaml run --rm agent pair
Waiting until that is done.`, hubURL(cfg.Hub))
		// The terminal's own container writes the state.
		for st.Address == "" && !st.Rejected {
			if err := sleep(ctx, cfg.RetryEvery); err != nil {
				return st, err
			}
			if st, err = loadState(cfg.StateDir); err != nil {
				return st, err
			}
		}
	}
	if st.Rejected {
		return st, ErrRejected
	}
	if st.Address == "" {
		return st, pair(ctx, cfg, &st)
	}
	if cfg.Hub != "" && hubURL(cfg.Hub) != st.Hub {
		cfg.say("This computer is paired with %s and stays with it; %s is not used.\nTo change servers: ./cozycast.sh forget, then connect again.", st.Hub, hubURL(cfg.Hub))
	}
	return st, nil
}

func statePath(dir string) string { return filepath.Join(dir, "node.json") }

// loadState reads the remembered state, creating a key on first start.
func loadState(dir string) (state, error) {
	var st state
	data, err := os.ReadFile(statePath(dir))
	if err == nil {
		err = json.Unmarshal(data, &st)
		return st, err
	}
	if !errors.Is(err, os.ErrNotExist) {
		return st, err
	}
	key, err := tunnel.GenerateKey()
	if err != nil {
		return st, err
	}
	st.PrivateKey = key.String()
	return st, saveState(dir, st)
}

func saveState(dir string, st state) error {
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(statePath(dir), data)
}

// writeFile replaces path atomically, readable by its owner only.
func writeFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// hubURL is the server's address: HTTPS unless given otherwise. It never
// falls back to plain HTTP by itself: anyone on the way could force that by
// blocking HTTPS, and then pose as the server.
func hubURL(hub string) string {
	hub = strings.TrimRight(strings.TrimSpace(hub), "/")
	if strings.Contains(hub, "://") {
		return hub
	}
	return "https://" + hub
}

// provesItself reports whether nobody in between can pose as the server:
// with HTTPS, or if it is on this same computer.
func provesItself(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(u.Hostname())
	return u.Scheme == "https" || u.Hostname() == "localhost" || (err == nil && ip.Unmap().IsLoopback())
}

type pairAnswer struct {
	ID         string `json:"id"`
	Secret     string `json:"secret"`
	HubKey     string `json:"hubKey"`
	Nonce      string `json:"nonce"`
	TunnelPort int    `json:"tunnelPort"`
	Error      string `json:"error"`
}

type pairStatus struct {
	Status     string `json:"status"`
	Room       string `json:"room"`
	Address    string `json:"address"`
	HubAddress string `json:"hubAddress"`
	Network    string `json:"network"`
	Error      string `json:"error"`
}

// pair asks the server until an admin answers.
func pair(ctx context.Context, cfg *Config, st *state) error {
	if cfg.Hub == "" {
		return errors.New("set COZYCAST_HUB to the server's address, e.g. cozy.example.com")
	}
	key, err := tunnel.ParseKey(st.PrivateKey)
	if err != nil {
		return err
	}
	client := &http.Client{Timeout: 40 * time.Second}
	var typed <-chan string
	if cfg.In != nil {
		typed = readLines(ctx, cfg.In)
	}
	for {
		base, ans, err := requestPairing(ctx, client, cfg, key.Public())
		if err != nil {
			return err
		}
		hubKey, err := tunnel.ParseKey(ans.HubKey)
		nonce, nerr := base64.StdEncoding.DecodeString(ans.Nonce)
		if err != nil || nerr != nil {
			return errors.New("the server sent an invalid pairing answer")
		}
		cfg.say("Pairing with %s as %q.", base, cfg.Name)
		// Computed here, from the keys as this computer received them.
		code := pairing.Code(hubKey, key.Public(), nonce)
		cfg.say("Code: %s", code)
		if provesItself(base) {
			cfg.say("Ask an admin to accept this code under Admin > Rooms. Waiting...")
		} else {
			if err := confirmCode(ctx, cfg, typed, base, code); err != nil {
				return err
			}
			cfg.say("The codes match. Ask the admin to accept it now. Waiting...")
		}
		status, err := waitPairing(ctx, client, cfg, base, ans)
		if err != nil {
			return err
		}
		switch status.Status {
		case "accepted":
			st.Hub, st.HubKey, st.TunnelPort = base, ans.HubKey, ans.TunnelPort
			st.Address, st.HubAddress, st.Network, st.Room = status.Address, status.HubAddress, status.Network, status.Room
			if err := saveState(cfg.StateDir, *st); err != nil {
				return err
			}
			cfg.say("Accepted as room %q.", status.Room)
			return nil
		case "rejected":
			st.Rejected = true
			if err := saveState(cfg.StateDir, *st); err != nil {
				return err
			}
			return ErrRejected
		}
		cfg.say("The request expired; asking again.")
	}
}

// confirmCode has the person here type the code that the admin sees. Over
// plain HTTP the answer "accepted" proves nothing: whoever is in between can
// send it, with a key of their own. But then the admin's page has another
// code, or none.
func confirmCode(ctx context.Context, cfg *Config, typed <-chan string, base, code string) error {
	cfg.say(`Warning: %s is plain HTTP: someone on the way could pose as it.
Ask an admin which code is under Admin > Rooms, by phone or chat, and type
what they tell you, not the code above.`, base)
	for {
		cfg.say("The admin's code:")
		select {
		case <-ctx.Done():
			return ctx.Err()
		case line, ok := <-typed:
			switch {
			case !ok:
				return errors.New("no code was typed; pairing over plain HTTP needs a terminal: ./cozycast.sh connect " + base)
			case plainCode(line) == plainCode(code):
				return nil
			case plainCode(line) != "":
				cfg.say(`That is not this computer's code. If it is no typing mistake, or the admin
sees no request, stop here (Ctrl+C): someone is posing as the server.`)
			}
		}
	}
}

// plainCode is a code without what people add or leave out when typing it.
func plainCode(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, s)
}

// readLines sends what is typed until it ends or ctx does.
func readLines(ctx context.Context, in io.Reader) <-chan string {
	lines := make(chan string)
	go func() {
		defer close(lines)
		for sc := bufio.NewScanner(in); sc.Scan(); {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	return lines
}

// requestPairing files the request, retrying while the server cannot be
// reached.
func requestPairing(ctx context.Context, client *http.Client, cfg *Config, pub tunnel.Key) (string, pairAnswer, error) {
	body, _ := json.Marshal(map[string]string{"name": cfg.Name, "nodeKey": pub.String()})
	base := hubURL(cfg.Hub)
	hinted := strings.Contains(cfg.Hub, "://")
	for {
		var ans pairAnswer
		status, err := doJSON(ctx, client, http.MethodPost, base+"/api/nodes/pair", "", body, &ans)
		switch {
		case err != nil:
		case status == http.StatusCreated:
			return base, ans, nil
		case status == http.StatusTooManyRequests:
			err = fmt.Errorf("%q", ans.Error) // quoted: no control characters
			hinted = true                     // reached
		default:
			return "", ans, fmt.Errorf("the server refused: %q", ans.Error)
		}
		cfg.say("Cannot reach %s (%v); retrying.", base, err)
		if !hinted {
			cfg.say("If this server has no HTTPS, give its address as http://%s instead.", strings.TrimPrefix(base, "https://"))
			hinted = true
		}
		if err := sleep(ctx, cfg.RetryEvery*6); err != nil {
			return "", pairAnswer{}, err
		}
	}
}

func waitPairing(ctx context.Context, client *http.Client, cfg *Config, base string, ans pairAnswer) (pairStatus, error) {
	for {
		var st pairStatus
		code, err := doJSON(ctx, client, http.MethodGet, base+"/api/nodes/pair/"+url.PathEscape(ans.ID), ans.Secret, nil, &st)
		switch {
		case err != nil:
			if ctx.Err() != nil {
				return st, ctx.Err()
			}
			cfg.say("Lost the server (%v); still waiting.", err)
			if err := sleep(ctx, cfg.RetryEvery); err != nil {
				return st, err
			}
		case code == http.StatusNotFound:
			// Forgotten (the server restarted): ask again.
			return pairStatus{Status: "expired"}, nil
		case code != http.StatusOK:
			return st, fmt.Errorf("the server refused: %q", st.Error)
		case st.Status != "pending":
			return st, nil
		}
	}
}

func doJSON(ctx context.Context, client *http.Client, method, url, bearer string, body []byte, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	res, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(out); err != nil {
		return res.StatusCode, fmt.Errorf("not a CozyCast server? %w", err)
	}
	return res.StatusCode, nil
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// connect keeps the tunnel up and the room's settings current.
func connect(ctx context.Context, cfg *Config, st state) error {
	key, err := tunnel.ParseKey(st.PrivateKey)
	if err != nil {
		return err
	}
	hubKey, err := tunnel.ParseKey(st.HubKey)
	if err != nil {
		return err
	}
	addr, err := netip.ParseAddr(st.Address)
	if err != nil {
		return err
	}
	hubAddr, err := netip.ParseAddr(st.HubAddress)
	if err != nil {
		return err
	}
	network, err := netip.ParsePrefix(st.Network)
	if err != nil {
		return err
	}
	tun, err := tunnel.Open(tunnel.Config{PrivateKey: key, Address: addr, Network: network})
	if err != nil {
		return err
	}
	defer tun.Close()
	peer := tunnel.Peer{Key: hubKey, Address: hubAddr, Keepalive: 25 * time.Second}
	setEndpoint := func() {
		ep, err := hubEndpoint(ctx, st)
		if err != nil {
			cfg.say("Cannot look up %s (%v); retrying.", st.Hub, err)
			return
		}
		if ep != peer.Endpoint {
			peer.Endpoint = ep
			if err := tun.SetPeer(peer); err != nil {
				cfg.say("Tunnel: %v", err)
			}
		}
	}
	setEndpoint()
	for port, target := range cfg.Forward {
		l, err := tun.Listen(port)
		if err != nil {
			return err
		}
		defer l.Close()
		go fwd.TCP(ctx, l, func(ctx context.Context) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", target)
		})
	}
	if cfg.ProxyListen != "" {
		l, err := net.Listen("tcp", cfg.ProxyListen)
		if err != nil {
			return err
		}
		defer l.Close()
		egressAddr := net.JoinHostPort(hubAddr.String(), strconv.Itoa(egress.Port))
		go fwd.TCP(ctx, l, func(ctx context.Context) (net.Conn, error) {
			return tun.DialContext(ctx, "tcp", egressAddr)
		})
	}

	// A new boot ID tells the server this agent started anew, so that it
	// drops connections through the old tunnel at once.
	boot := make([]byte, 8)
	rand.Read(boot)
	configURL := "http://" + net.JoinHostPort(hubAddr.String(), "80") + "/node/config?boot=" + hex.EncodeToString(boot)
	client := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{DialContext: tun.DialContext}}
	// Viewers' media arrives through the tunnel on the room's media port.
	mediaPort, stopMedia := 0, func() {}
	defer func() { stopMedia() }()
	forwardMedia := func(port int) error {
		stopMedia()
		mediaPort, stopMedia = port, func() {}
		if port == 0 {
			return nil
		}
		pc, err := tun.ListenUDP(port)
		if err != nil {
			return err
		}
		l, err := tun.Listen(port)
		if err != nil {
			pc.Close()
			return err
		}
		mctx, cancel := context.WithCancel(ctx)
		target := net.JoinHostPort(cfg.RoomHost, strconv.Itoa(port))
		var d net.Dialer
		go fwd.UDP(mctx, pc, func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "udp", target) }, time.Minute)
		go fwd.TCP(mctx, l, func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp", target) })
		stopMedia = func() { cancel(); pc.Close(); l.Close() }
		return nil
	}

	failures, connected := 0, false
	var lostSince time.Time
	// What the room was started with, if it ran before.
	previous, _ := os.ReadFile(cfg.EnvFile)
	env := string(previous)
	for {
		var res struct {
			Room      string `json:"room"`
			NekoToken string `json:"nekoToken"`
			MediaPort int    `json:"mediaPort"`
			PublicIP  string `json:"publicIp"`
			Error     string `json:"error"`
		}
		// The check is also what brings the tunnel back after the server
		// restarted: WireGuard only renews a dead session for real data.
		code, err := doJSON(ctx, client, http.MethodGet, configURL, "", nil, &res)
		if err == nil && code == http.StatusOK && (!plain.MatchString(res.Room) || !plain.MatchString(res.NekoToken)) {
			err = errors.New("it sent an invalid room name or token")
		}
		switch {
		case ctx.Err() != nil:
			return nil
		case err == nil && code == http.StatusOK:
			if !connected {
				cfg.say("Connected to %s as room %q.", st.Hub, res.Room)
			}
			connected, failures, lostSince = true, 0, time.Time{}
			next := roomEnv(res.Room, res.NekoToken, res.MediaPort, res.PublicIP)
			if res.MediaPort != mediaPort {
				if err := forwardMedia(res.MediaPort); err != nil {
					return err
				}
			}
			if next != env {
				if env != "" {
					cfg.say("The room's settings changed; restart the room container.")
				}
				if err := writeFile(cfg.EnvFile, []byte(next)); err != nil {
					return err
				}
				env = next
			}
		default:
			if err == nil {
				err = errors.New(res.Error)
			}
			failures++
			if lostSince.IsZero() {
				lostSince = time.Now()
				cfg.say("No contact with the server (%v); retrying.", err)
			}
			connected = false
			// The server may have moved: look its address up again.
			if failures%4 == 0 {
				setEndpoint()
			}
			if failures%20 == 0 {
				cfg.say("No contact with the server since %s. If this computer was removed there, delete the node's state and start it again to pair anew.", lostSince.Format(time.DateTime))
			}
		}
		if err := sleep(ctx, cfg.CheckEvery); err != nil {
			return nil
		}
	}
}

// hubEndpoint is the server's WireGuard address: its host name looked up,
// with the tunnel port.
func hubEndpoint(ctx context.Context, st state) (netip.AddrPort, error) {
	u, err := url.Parse(st.Hub)
	if err != nil {
		return netip.AddrPort{}, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		return netip.AddrPort{}, err
	}
	if len(ips) == 0 {
		return netip.AddrPort{}, errors.New("no address")
	}
	// Prefer IPv4: home connections and VPS firewalls handle it most often.
	ip := ips[0]
	for _, candidate := range ips {
		if candidate.Unmap().Is4() {
			ip = candidate.Unmap()
			break
		}
	}
	return netip.AddrPortFrom(ip, uint16(st.TunnelPort)), nil
}

// PortsFromEnv parses "8080=room:8080,8081=room:8081".
func PortsFromEnv(s string) (map[int]string, error) {
	m := map[int]string{}
	for _, part := range strings.Split(s, ",") {
		port, target, ok := strings.Cut(strings.TrimSpace(part), "=")
		p, err := strconv.Atoi(port)
		if !ok || err != nil || p < 1 || p > 65535 || target == "" {
			return nil, fmt.Errorf("invalid forward %q (want port=host:port)", part)
		}
		m[p] = target
	}
	return m, nil
}

// plain is what room names and tokens are made of. The room's entrypoint
// reads its settings as shell, as root: anything else could be a command,
// and the server is not to run any on this computer.
var plain = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// roomEnv is the room's settings for its entrypoint (COZYCAST_ENV_FILE):
// its name and neko token, and for viewers' media the server's address and
// the port the server forwards here. neko only answers connectivity checks
// (ICE lite): the server's address is the only one it has.
func roomEnv(room, token string, mediaPort int, publicIP string) string {
	env := fmt.Sprintf("COZYCAST_ROOM='%s'\nCOZYCAST_NEKO_TOKEN='%s'\n", room, token)
	if mediaPort != 0 {
		env += fmt.Sprintf("NEKO_WEBRTC_UDPMUX='%d'\nNEKO_WEBRTC_TCPMUX='%d'\nNEKO_WEBRTC_ICELITE='true'\n", mediaPort, mediaPort)
	}
	if ip, err := netip.ParseAddr(publicIP); err == nil {
		env += fmt.Sprintf("NEKO_WEBRTC_NAT1TO1='%s'\n", ip)
	}
	return env
}
