package vpn

import (
	"net/netip"
	"strings"
	"testing"
)

const (
	keyA = "yAnz5TF+lXXJte14tji3zlMNq+hd2rYUIgJBgB3fBmk="
	keyB = "xTIBA5rboUvnH4htodjb6e697QjLERt1NAB4mZqp8Dg="
)

// As Mullvad's and Proton's sites offer them.
const mullvadConfig = "[Interface]\r\n# Device: Happy Seal\r\nPrivateKey = " + keyA + "\r\nAddress = 10.66.12.34/32,fc00:bbbb:bbbb:bb01::3:c21/128\r\nDNS = 10.64.0.1\r\n\r\n" +
	"[Peer]\r\nPublicKey = " + keyB + "\r\nAllowedIPs = 0.0.0.0/0,::0/0\r\nEndpoint = 185.213.154.68:51820\r\n"
const protonConfig = `[Interface]
# Key for test
# Bouncing = 0
# NAT-PMP (Port Forwarding) = off
PrivateKey = ` + keyA + `
Address = 10.2.0.2/32
DNS = 10.2.0.1

[Peer]
# NL-FREE#12
PublicKey = ` + keyB + `
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = 185.107.56.1:51820
PersistentKeepalive = 25
`

func TestParseConfig(t *testing.T) {
	c, err := ParseConfig(mullvadConfig)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Addresses) != 2 || c.Addresses[1].String() != "fc00:bbbb:bbbb:bb01::3:c21" || c.DNS[0].String() != "10.64.0.1" || len(c.DNS) != 1 ||
		c.Endpoint != "185.213.154.68:51820" || c.MTU != 1420 || c.PrivateKey.String() != keyA || c.PublicKey.String() != keyB {
		t.Errorf("mullvad: %+v", c)
	}
	for ip, want := range map[string]bool{"1.1.1.1": true, "2606:4700::1": true} {
		if c.covers(netip.MustParseAddr(ip)) != want {
			t.Errorf("covers %s", ip)
		}
	}
	c, err = ParseConfig(protonConfig)
	if err != nil || c.Addresses[0].String() != "10.2.0.2" || c.Keepalive != 25 {
		t.Errorf("proton: %+v %v", c, err)
	}
	// Without name servers it asks public ones, through the VPN.
	c, err = ParseConfig(strings.Replace(protonConfig, "DNS = 10.2.0.1", "PostUp = rm -rf /\nMTU = 1380", 1))
	if err != nil || len(c.DNS) != 2 || c.MTU != 1380 {
		t.Errorf("no DNS: %+v %v", c, err)
	}
}

func TestParseConfigErrors(t *testing.T) {
	for name, tt := range map[string]struct{ old, new, want string }{
		"no private key": {"PrivateKey = " + keyA, "", "no PrivateKey"},
		"cut key":        {keyA, keyA[:20], "PrivateKey is not valid"},
		"no server":      {"Endpoint = 185.107.56.1:51820", "", "Endpoint"},
		"no port":        {"185.107.56.1:51820", "185.107.56.1", "Endpoint is not valid"},
		"bad address":    {"10.2.0.2/32", "ten", "Address is not valid"},
		"no allowed IPs": {"AllowedIPs = 0.0.0.0/0, ::/0", "", "AllowedIPs"},
		"two peers":      {"[Peer]", "[Peer]\n[Peer]", "more than one"},
		"bad MTU":        {"DNS = 10.2.0.1", "MTU = 9000", "MTU is not valid"},
		"not a config":   {protonConfig, "<html>", "not a WireGuard config"},
		"empty":          {protonConfig, "", "not a WireGuard config"},
	} {
		_, err := ParseConfig(strings.Replace(protonConfig, tt.old, tt.new, 1))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: %v", name, err)
		}
		if err != nil && strings.Contains(err.Error(), keyA[:20]) {
			t.Errorf("%s: the error says the key", name)
		}
	}
}
