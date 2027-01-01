package vpn

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"cozycast/internal/tunnel"
)

// Config is what a WireGuard config file (wg-quick's format, as VPN services
// offer for download) says about reaching one server.
type Config struct {
	PrivateKey   tunnel.Key
	PublicKey    tunnel.Key // the server's
	PresharedKey tunnel.Key // zero = none
	Addresses    []netip.Addr
	DNS          []netip.Addr
	AllowedIPs   []netip.Prefix
	Endpoint     string // host:port
	MTU          int
	Keepalive    int // seconds
}

// Names are looked up inside the VPN. A config that does not say where asks
// these, through the VPN: asking this machine's would tell them what the
// room visits.
var defaultDNS = []netip.Addr{netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("9.9.9.9")}

const (
	defaultMTU       = 1420 // wg-quick's, over IPv6
	defaultKeepalive = 25   // keeps the way back open, and State current
)

// ParseConfig reads a config file. Its errors are for whoever gave it. What
// is not about the connection is skipped; the commands of wg-quick (PostUp
// and such) are never run.
func ParseConfig(text string) (Config, error) {
	c := Config{MTU: defaultMTU, Keepalive: defaultKeepalive}
	section := ""
	peers := 0
	for _, line := range strings.Split(strings.TrimPrefix(text, "\ufeff"), "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") {
			section = strings.ToLower(strings.Trim(line, "[] "))
			if section == "peer" {
				peers++
			}
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return c, errors.New("This is not a WireGuard config.")
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if err := c.set(section+"."+strings.ToLower(key), value); err != nil {
			return c, fmt.Errorf("The config's %s is not valid.", key)
		}
	}
	switch {
	case peers > 1:
		return c, errors.New("The config has more than one [Peer]. Only configs with one server work.")
	case c.PrivateKey == (tunnel.Key{}):
		return c, errors.New("This is not a WireGuard config: it has no PrivateKey.")
	case c.PublicKey == (tunnel.Key{}):
		return c, errors.New("The config does not say the server's PublicKey.")
	case c.Endpoint == "":
		return c, errors.New("The config does not say where the server is (Endpoint).")
	case len(c.Addresses) == 0:
		return c, errors.New("The config does not say its Address.")
	case len(c.AllowedIPs) == 0:
		return c, errors.New("The config lets nothing through: it has no AllowedIPs.")
	}
	if len(c.DNS) == 0 {
		c.DNS = defaultDNS
	}
	return c, nil
}

func (c *Config) set(key, value string) (err error) {
	switch key {
	case "interface.privatekey":
		c.PrivateKey, err = tunnel.ParseKey(value)
	case "peer.publickey":
		c.PublicKey, err = tunnel.ParseKey(value)
	case "peer.presharedkey":
		c.PresharedKey, err = tunnel.ParseKey(value)
	case "interface.address":
		for _, item := range items(value) {
			address, _, _ := strings.Cut(item, "/")
			ip, err := netip.ParseAddr(address)
			if err != nil {
				return err
			}
			c.Addresses = append(c.Addresses, ip)
		}
	case "interface.dns":
		for _, item := range items(value) {
			// Names here are domains to search in, not servers.
			if ip, err := netip.ParseAddr(item); err == nil {
				c.DNS = append(c.DNS, ip)
			}
		}
	case "peer.allowedips":
		for _, item := range items(value) {
			prefix, err := netip.ParsePrefix(item)
			if err != nil {
				ip, err := netip.ParseAddr(item)
				if err != nil {
					return err
				}
				prefix = netip.PrefixFrom(ip, ip.BitLen())
			}
			c.AllowedIPs = append(c.AllowedIPs, prefix.Masked())
		}
	case "peer.endpoint":
		host, port, err := net.SplitHostPort(value)
		if err != nil {
			return err
		}
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || host == "" || strings.ContainsAny(host, " \t/") {
			return errors.New("not host:port")
		}
		c.Endpoint = value
	case "interface.mtu":
		c.MTU, err = strconv.Atoi(value)
		if err == nil && (c.MTU < 1280 || c.MTU > 1500) {
			err = errors.New("out of range")
		}
	case "peer.persistentkeepalive":
		if strings.EqualFold(value, "off") {
			return nil
		}
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 || n > 65535 {
			return errors.New("not a number of seconds")
		}
		if n > 0 && n < c.Keepalive {
			c.Keepalive = n
		}
	}
	return err
}

func items(list string) []string {
	return strings.FieldsFunc(list, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

// covers reports whether the VPN's server takes what is sent to ip.
func (c Config) covers(ip netip.Addr) bool {
	for _, p := range c.AllowedIPs {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
