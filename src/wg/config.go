package wg

import (
	"encoding/json"
	"net/netip"
	"os"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// config is what zcli reads back from a config file it wrote. The config of the zerops VPN has no first line, so its info is empty.
type config struct {
	info       TunnelInfo
	privateKey wgtypes.Key
	addresses  []netip.Addr
	routes     []netip.Prefix
	dnsServer  netip.Addr
}

func parseConfig(text string) (config, error) {
	var c config
	for line := range strings.Lines(text) {
		if header, ok := strings.CutPrefix(line, tunnelHeader); ok {
			if err := json.Unmarshal([]byte(header), &c.info); err != nil {
				return config{}, errors.WithStack(err)
			}
		}
		name, value, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(name) {
		case "PrivateKey":
			key, err := wgtypes.ParseKey(strings.TrimSpace(value))
			if err != nil {
				return config{}, errors.WithStack(err)
			}
			c.privateKey = key
		case "Address":
			for _, prefix := range parsePrefixes(value) {
				c.addresses = append(c.addresses, prefix.Addr())
			}
		case "AllowedIPs":
			c.routes = append(c.routes, parsePrefixes(value)...)
		case "DNS":
			c.dnsServer, _ = netip.ParseAddr(strings.TrimSpace(strings.Split(value, ",")[0]))
		case "PostUp":
			// The config of the zerops VPN names its DNS server only in the commands that set it up.
			for _, command := range []string{`echo "nameserver `, "resolvectl dns %i "} {
				if rest, ok := strings.CutPrefix(strings.TrimSpace(value), command); ok {
					c.dnsServer, _ = netip.ParseAddr(strings.FieldsFunc(rest, func(r rune) bool { return r == ' ' || r == '"' })[0])
				}
			}
		}
	}
	return c, nil
}

func parsePrefixes(list string) []netip.Prefix {
	var prefixes []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		if prefix, err := netip.ParsePrefix(strings.TrimSpace(item)); err == nil {
			prefixes = append(prefixes, prefix)
		}
	}
	return prefixes
}

// ZeropsVpnConfig is what the config file of the zerops VPN says about its project's network.
type ZeropsVpnConfig struct {
	Addresses []netip.Addr
	// Networks are the IPv4 networks of the project's services.
	Networks []netip.Prefix
	// DnsServer is invalid in the config of vpn up --skip-dns-setup.
	DnsServer netip.Addr
}

func ReadZeropsVpnConfig(filePath string) (ZeropsVpnConfig, error) {
	text, err := os.ReadFile(filePath)
	if err != nil {
		return ZeropsVpnConfig{}, errors.WithStack(err)
	}
	c, err := parseConfig(string(text))
	return ZeropsVpnConfig{Addresses: c.addresses, Networks: serviceNetworks(c.routes, c.addresses), DnsServer: c.dnsServer}, err
}

// serviceNetworks keeps the IPv4 routes that hold none of the addresses.
// The network of a VPN's own address holds the VPN clients of its project, and the next project may have its services there.
func serviceNetworks(routes []netip.Prefix, addrs []netip.Addr) []netip.Prefix {
	var networks []netip.Prefix
	for _, route := range routes {
		if route.Addr().Is4() && !slices.ContainsFunc(addrs, route.Contains) {
			networks = append(networks, route)
		}
	}
	return networks
}

// ConnectedKey returns the private key from the config file of the zerops VPN, if this computer holds an address from the file.
// The address decides, because vpn config writes over the file of a connected VPN without connecting.
func ConnectedKey(filePath string, interfaceAddrs []netip.Addr) (wgtypes.Key, bool) {
	text, err := os.ReadFile(filePath)
	if err != nil {
		return wgtypes.Key{}, false
	}
	c, err := parseConfig(string(text))
	if err != nil {
		return wgtypes.Key{}, false
	}
	return c.privateKey, slices.ContainsFunc(c.addresses, func(a netip.Addr) bool { return slices.Contains(interfaceAddrs, a) })
}
