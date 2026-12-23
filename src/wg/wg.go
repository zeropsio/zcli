package wg

import (
	"net"
	"net/netip"
	"os"
	"strings"
	"unicode"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// appArmorProfile is the AppArmor profile that Ubuntu ships for wg-quick since 25.04. It forbids sudo inside wg-quick and configs outside /etc/wireguard.
var appArmorProfile = "/etc/apparmor.d/wg-quick"

// ExplainWgQuickError adds the way out to a wg-quick error that Ubuntu's AppArmor profile causes.
func ExplainWgQuickError(err error) error {
	if err == nil || !strings.Contains(err.Error(), "Permission denied") {
		return err
	}
	if _, statErr := os.Stat(appArmorProfile); statErr != nil {
		return err
	}
	return errors.New(err.Error() + "\n" + i18n.T(i18n.VpnWgQuickAppArmor))
}

type TemplateData struct {
	// Header is the first line. It is empty in the config of the zerops VPN.
	Header string
	// Name is the name of the interface. On macOS it is the key of the config's DNS settings.
	Name                      string
	Mtu                       int
	PrivateKey                string
	PublicKey                 string
	AssignedIpv4Address       string
	AssignedIpv6Address       string
	ProjectIpv4Network        string
	ProjectIpv6Network        string
	Ipv4Network               string
	Ipv6Network               string
	ProjectIpv4SharedEndpoint string
	DnsSetup                  bool
	DnsServer                 string
	Domain                    string
	// MatchDomain is the domain whose names the DNS server answers, and the names in it are never short.
	MatchDomain string
	// ShortNames lets programs leave the domain out. Only the zerops VPN sets it, because two projects can have a service of the same name.
	ShortNames bool
}

// checkSettings refuses a value from the API that is not what the config expects there.
// Each line of the config can be a command that wg-quick runs as root, so a key or an endpoint must not hold a control character, and an address must be an address.
func checkSettings(vpnSettings output.ProjectVpnItem) error {
	texts := []struct{ name, value string }{
		{name: "public key", value: string(vpnSettings.Project.PublicKey)},
		{name: "endpoint", value: string(vpnSettings.Project.Ipv4.SharedEndpoint)},
	}
	for _, v := range texts {
		if strings.ContainsFunc(v.value, unicode.IsControl) {
			return errors.Errorf("the %s in the VPN settings of the project holds a control character: %q", v.name, v.value)
		}
	}
	addresses := []struct{ name, value string }{
		{name: "assigned IPv4 address", value: string(vpnSettings.Peer.Ipv4.AssignedIpAddress)},
		{name: "assigned IPv6 address", value: string(vpnSettings.Peer.Ipv6.AssignedIpAddress)},
		{name: "IPv4 gateway", value: string(vpnSettings.Project.Ipv4.Network.Gateway)},
		{name: "IPv6 gateway", value: string(vpnSettings.Project.Ipv6.Network.Gateway)},
	}
	for _, a := range addresses {
		if addr, err := netip.ParseAddr(a.value); a.value != "" && (err != nil || addr.Zone() != "") {
			return errors.Errorf("the %s in the VPN settings of the project is not an address: %q", a.name, a.value)
		}
	}
	return nil
}

func defaultTemplateData(privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) (TemplateData, error) {
	if err := checkSettings(vpnSettings); err != nil {
		return TemplateData{}, err
	}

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
		ProjectIpv4Network:        projectIpv4Network,
		ProjectIpv6Network:        projectIpv6Network,
		Ipv4Network:               ipv4Network,
		Ipv6Network:               ipv6Network,
		ProjectIpv4SharedEndpoint: string(vpnSettings.Project.Ipv4.SharedEndpoint),
		DnsSetup:                  dnsSetup,
		DnsServer:                 string(vpnSettings.Project.Ipv4.Network.Gateway),
		Name:                      constants.WgInterfaceName,
		Domain:                    constants.WgInterfaceName,
		MatchDomain:               "zerops-project",
		ShortNames:                true,
	}, nil
}
