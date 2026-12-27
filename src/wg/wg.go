package wg

import (
	"encoding/json"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types/uuid"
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

var tunnelPattern = regexp.MustCompile(`^` + constants.WgInterfaceName + `(-[a-z0-9]{8})?$`)

// Tunnels returns the names of the active tunnels of zcli: constants.WgInterfaceName, and one with a suffix for each project that is connected with --multi.
func Tunnels() ([]string, error) {
	names, err := interfaceNames()
	if err != nil {
		return nil, err
	}
	names = slices.DeleteFunc(names, func(name string) bool { return !tunnelPattern.MatchString(name) })
	slices.Sort(names)
	return names, nil
}

// Project is the project of a tunnel that belongs to one project alone.
type Project struct {
	Id   uuid.ProjectId `json:"id"`
	Name string         `json:"name"`
	// Domain is <zone>.zerops-project, or zerops in the VPN without --multi, and a service is <service>.<domain>. It is empty after --skip-dns-setup.
	Domain    string     `json:"domain"`
	DnsServer netip.Addr `json:"dnsServer"`
}

// projectHeader starts the first line of a config from GenerateProjectConfig. The project follows as JSON, so its name cannot add a line that wg-quick runs as root.
const projectHeader = "# zcli "

// Config is the part of a config file that tells whose VPN it is. The config of constants.WgInterfaceName does not name its project, so Project has only the domain.
type Config struct {
	Project    Project
	PrivateKey string
	addresses  []netip.Prefix
	routes     []netip.Prefix
}

func ReadConfig(filePath string) (Config, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return Config{}, errors.WithStack(err)
	}
	var config Config
	for line := range strings.Lines(string(content)) {
		if project, found := strings.CutPrefix(line, projectHeader); found {
			if err := json.Unmarshal([]byte(project), &config.Project); err != nil {
				return Config{}, errors.WithStack(err)
			}
		}
		key, value, _ := strings.Cut(line, "=")
		switch strings.TrimSpace(key) {
		case "PostUp", "DNS":
			if config.Project.Id == "" {
				config.Project.Domain = "zerops"
			}
		case "PrivateKey":
			config.PrivateKey = strings.TrimSpace(value)
		case "Address":
			config.addresses = parsePrefixes(value)
		case "AllowedIPs":
			config.routes = parsePrefixes(value)
		}
	}
	if config.PrivateKey == "" {
		return Config{}, errors.Errorf("%s has no private key", filePath)
	}
	return config, nil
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

// InUse reports whether this computer has all addresses of the config. If `vpn config` overwrote the file of a connected VPN, the computer has other ones.
func (c Config) InUse() bool {
	var used []netip.Addr
	addresses, _ := net.InterfaceAddrs()
	for _, address := range addresses {
		if prefix, err := netip.ParsePrefix(address.String()); err == nil {
			used = append(used, prefix.Addr())
		}
	}
	unused := func(own netip.Prefix) bool { return !slices.Contains(used, own.Addr()) }
	return len(c.addresses) > 0 && !slices.ContainsFunc(c.addresses, unused)
}

// ServiceNetworks returns the routes without the networks of the VPN clients, in which this computer has its own addresses.
func (c Config) ServiceNetworks() []netip.Prefix {
	return slices.DeleteFunc(slices.Clone(c.routes), func(route netip.Prefix) bool {
		return slices.ContainsFunc(c.addresses, func(own netip.Prefix) bool { return route.Contains(own.Addr()) })
	})
}

type TemplateData struct {
	// Header is empty in the config of constants.WgInterfaceName, which has the short names of the services.
	Header                    string
	Domain                    string
	DnsServer                 string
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

// GenerateProjectConfig writes the config of a tunnel that belongs to one project alone. It leaves the traffic and the names of other VPNs alone.
func GenerateProjectConfig(f io.Writer, project Project, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int) error {
	data, err := defaultTemplateData(privateKey, vpnSettings, mtu, project.Domain != "")
	if err != nil {
		return err
	}
	header, err := json.Marshal(project)
	if err != nil {
		return errors.WithStack(err)
	}
	data.Header, data.Domain, data.DnsServer = projectHeader+string(header), project.Domain, project.DnsServer.String()
	// wg-quick runs a command with the address as root, so the text from the API has to be an address.
	if data.AssignedIpv4Address != "" {
		address, err := netip.ParseAddr(data.AssignedIpv4Address)
		if err != nil {
			return errors.WithStack(err)
		}
		data.AssignedIpv4Address = address.WithZone("").String()
	}
	// The network of a project's VPN clients can be the network of the services in another project, so the tunnel leaves it out.
	data.ProjectIpv4Network, data.Ipv4Network = halves(data.ProjectIpv4Network)
	data.ProjectIpv6Network, data.Ipv6Network = halves(data.ProjectIpv6Network)
	return template.Must(template.New("wg template").Parse(vpnTmpl)).Execute(f, data)
}

// halves splits a network into two. If constants.WgInterfaceName has a route to the whole network, every system prefers the routes to the halves.
func halves(network string) (first, second string) {
	prefix, err := netip.ParsePrefix(network)
	if err != nil || prefix.IsSingleIP() {
		return network, ""
	}
	half := prefix.Addr().AsSlice()
	half[prefix.Bits()/8] |= 0x80 >> (prefix.Bits() % 8)
	address, _ := netip.AddrFromSlice(half)
	return netip.PrefixFrom(prefix.Addr(), prefix.Bits()+1).String(), netip.PrefixFrom(address, prefix.Bits()+1).String()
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
		Domain:                    "zerops-project",
		DnsServer:                 string(vpnSettings.Project.Ipv4.Network.Gateway),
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
