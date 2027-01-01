package vpn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"cozycast/internal/tunnel"
)

// Mullvad takes a customer's key and address at all its servers, and
// publishes which there are. So one config file is enough for every country.
const (
	mullvad    = "mullvad"
	proton     = "proton"
	mullvadURL = "https://api.mullvad.net/www/relays/wireguard/"

	listTime  = 15 * time.Second
	maxList   = 8 << 20
	listFresh = 24 * time.Hour // loaded again after that
	listRetry = time.Hour      // and after it could not be
)

// relay is a server on Mullvad's list, and what is saved of it.
type relay struct {
	Name      string `json:"hostname"`
	Country   string `json:"country_code"`
	City      string `json:"city_name"`
	Active    bool   `json:"active"`
	IPv4      string `json:"ipv4_addr_in"`
	IPv6      string `json:"ipv6_addr_in"`
	PublicKey string `json:"pubkey"`
	Line      int    `json:"network_port_speed"`
}

func parseRelays(data []byte) ([]relay, error) {
	var all []relay
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	var list []relay
	for _, r := range all {
		r.Country = strings.ToUpper(r.Country)
		_, keyErr := tunnel.ParseKey(r.PublicKey)
		if _, err := netip.ParseAddr(r.IPv4); err == nil && keyErr == nil && r.Active && r.Name != "" && !strings.Contains(r.Name, "/") && isCountry(r.Country) {
			list = append(list, r)
		}
	}
	if len(list) == 0 {
		return nil, errors.New("no servers in it")
	}
	return list, nil
}

func fetchRelays(ctx context.Context, url string) ([]relay, error) {
	ctx, cancel := context.WithTimeout(ctx, listTime)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("it answered %d", res.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxList))
	if err != nil {
		return nil, err
	}
	return parseRelays(data)
}

var (
	mullvadClients = netip.MustParsePrefix("10.64.0.0/10")
	mullvadDNS     = netip.MustParsePrefix("100.64.0.0/24") // with its blocking on; otherwise 10.64.0.1
)

// LooksLikeMullvad says whether a config is probably one of Mullvad's. Whether
// it is, its list of servers tells.
func LooksLikeMullvad(c Config) bool {
	for _, dns := range c.DNS {
		if mullvadDNS.Contains(dns) || dns == netip.MustParseAddr("10.64.0.1") {
			for _, a := range c.Addresses {
				if mullvadClients.Contains(a) {
					return true
				}
			}
		}
	}
	return false
}

// looksLikeProton says whether a config is one of Proton's, which all have the
// same addresses. They have a key per server, so each leads to one.
func looksLikeProton(c Config) bool {
	return slices.Contains(c.Addresses, netip.MustParseAddr("10.2.0.2")) && slices.Contains(c.DNS, netip.MustParseAddr("10.2.0.1"))
}

// relayEndpoint is where the server answers: at any of its ports, so the
// config's. A variable for tests.
var relayEndpoint = func(r relay, config string) string {
	host, port, _ := net.SplitHostPort(config)
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() && r.IPv6 != "" {
		return net.JoinHostPort(r.IPv6, port)
	}
	return net.JoinHostPort(r.IPv4, port)
}

// at is the config for another of Mullvad's servers.
func (c Config) at(r relay) Config {
	c.PublicKey, _ = tunnel.ParseKey(r.PublicKey)
	c.Endpoint = relayEndpoint(r, c.Endpoint)
	return c
}
