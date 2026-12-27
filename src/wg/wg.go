package wg

import (
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// appArmorProfile is the AppArmor profile that newer releases of Ubuntu and Debian ship for wg-quick. It forbids sudo inside wg-quick and configs outside /etc/wireguard.
var appArmorProfile = "/etc/apparmor.d/wg-quick"

// ExplainWgQuickError adds the way out to a wg-quick error that the AppArmor profile causes.
func ExplainWgQuickError(err error) error {
	if err == nil || !strings.Contains(err.Error(), "Permission denied") {
		return err
	}
	if _, statErr := os.Stat(appArmorProfile); statErr != nil {
		return err
	}
	return errors.New(err.Error() + "\n" + i18n.T(i18n.VpnWgQuickAppArmor))
}

// ConnectedKey returns the private key of the config if this computer has every address of the config, so the VPN of the config is connected.
// vpn config writes the same file without connecting, so the file alone does not tell which VPN is connected.
func ConnectedKey(filePath string) (string, bool) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return "", false
	}
	var privateKey string
	var addresses []netip.Addr
	for line := range strings.Lines(string(content)) {
		name, value, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(name) {
		case "PrivateKey":
			privateKey = strings.TrimSpace(value)
		case "Address":
			for address := range strings.SplitSeq(value, ",") {
				if prefix, err := netip.ParsePrefix(strings.TrimSpace(address)); err == nil {
					addresses = append(addresses, prefix.Addr())
				}
			}
		}
	}
	interfaceAddresses, err := net.InterfaceAddrs()
	if err != nil || privateKey == "" || len(addresses) == 0 {
		return "", false
	}
	var own []netip.Addr
	for _, address := range interfaceAddresses {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil {
			own = append(own, prefix.Addr())
		}
	}
	for _, address := range addresses {
		if !slices.Contains(own, address) {
			return "", false
		}
	}
	return privateKey, true
}

type TemplateData struct {
	Mtu                       int
	PrivateKey                string
	PublicKey                 string
	AssignedIpv4Address       string
	AssignedIpv6Address       string
	Ipv4NetworkGateway        string
	ProjectIpv4Network        string
	ProjectIpv6Network        string
	Ipv4Network               string
	Ipv6Network               string
	DnsSetup                  bool
	ProjectIpv4SharedEndpoint string
}

func defaultTemplateData(privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) (TemplateData, error) {
	projectIpv4Network := ""
	if vpnSettings.Project.Ipv4.Network.Network != "" {
		_, n, err := net.ParseCIDR(string(vpnSettings.Project.Ipv4.Network.Network))
		if err != nil {
			return TemplateData{}, errors.Wrap(err, "failed to parse projectIpv4Network network")
		}
		projectIpv4Network = n.String()
	}

	projectIpv6Network := ""
	if vpnSettings.Project.Ipv6.Network.Network != "" {
		_, n, err := net.ParseCIDR(string(vpnSettings.Project.Ipv6.Network.Network))
		if err != nil {
			return TemplateData{}, errors.Wrap(err, "failed to parse projectIpv6Network network")
		}
		projectIpv6Network = n.String()
	}

	ipv4Network := ""
	if vpnSettings.Peer.Ipv4.Network.Network != "" {
		_, n, err := net.ParseCIDR(string(vpnSettings.Peer.Ipv4.Network.Network))
		if err != nil {
			return TemplateData{}, errors.Wrap(err, "failed to parse Ipv4Network network")
		}
		ipv4Network = n.String()
	}

	ipv6Network := ""
	if vpnSettings.Peer.Ipv6.Network.Network != "" {
		_, n, err := net.ParseCIDR(string(vpnSettings.Peer.Ipv6.Network.Network))
		if err != nil {
			return TemplateData{}, errors.Wrap(err, "failed to parse Ipv6Network network")
		}
		ipv6Network = n.String()
	}

	return TemplateData{
		Mtu:                       mtu,
		PrivateKey:                privateKey.String(),
		PublicKey:                 string(vpnSettings.Project.PublicKey),
		AssignedIpv4Address:       string(vpnSettings.Peer.Ipv4.AssignedIpAddress),
		AssignedIpv6Address:       string(vpnSettings.Peer.Ipv6.AssignedIpAddress),
		Ipv4NetworkGateway:        string(vpnSettings.Project.Ipv4.Network.Gateway),
		ProjectIpv4Network:        projectIpv4Network,
		ProjectIpv6Network:        projectIpv6Network,
		Ipv4Network:               ipv4Network,
		Ipv6Network:               ipv6Network,
		DnsSetup:                  dnsSetup,
		ProjectIpv4SharedEndpoint: string(vpnSettings.Project.Ipv4.SharedEndpoint),
	}, nil
}
