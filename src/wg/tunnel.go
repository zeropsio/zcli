package wg

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

const (
	tunnelHeader = "# zcli "
	// TunnelMtu is the MTU of a new tunnel without --mtu. 1280 is the smallest MTU of IPv6, so every network carries its packets.
	TunnelMtu = 1280
)

var (
	tunnelNamePattern = regexp.MustCompile(`^` + constants.WgInterfaceName + `-[0-9a-f]{8}$`)
	zonePattern       = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)
)

// Tunnel is the VPN of one project next to the zerops VPN. Its config file is the only record of it, the private key included.
// Of a tunnel that another user of the computer started, only Name and Up are known.
type Tunnel struct {
	Name string
	Up   bool
	// Dead is true if the interface has a name, but this computer holds no address from the config file.
	// On macOS the process of the tunnel died, on Linux the interface lost its addresses.
	Dead       bool
	PrivateKey wgtypes.Key
	TunnelInfo
	path      string
	addresses []netip.Addr
	routes    []netip.Prefix
}

// TunnelInfo is the first line of the config file. It is JSON, so a project name cannot add a line that wg-quick would run as root.
type TunnelInfo struct {
	ProjectId   uuid.ProjectId `json:"projectId"`
	ProjectName string         `json:"projectName"`
	// Domain is <zone>.zerops-project. A service of the project has the name <service>.<zone>.zerops-project.
	Domain    string     `json:"domain"`
	DnsServer netip.Addr `json:"dnsServer"`
	// DnsSetup is false after vpn up --skip-dns-setup. The system then does not know the names of the project.
	DnsSetup bool `json:"dnsSetup"`
	Mtu      int  `json:"mtu"`
}

// TunnelName derives the name of the interface from the project, so the name alone says whose tunnel it is. An interface name has at most 15 characters.
func TunnelName(projectId string) string {
	sum := sha256.Sum256([]byte(projectId))
	return constants.WgInterfaceName + "-" + hex.EncodeToString(sum[:4])
}

// TunnelDomain is the domain of a project's long service names: <zone>.zerops-project, from the project's public zone.
func TunnelDomain(publicZone string) (string, error) {
	zone, _, _ := strings.Cut(publicZone, ".")
	if !zonePattern.MatchString(zone) {
		return "", errors.Errorf("invalid public zone of the project: %q", publicZone)
	}
	return zone + ".zerops-project", nil
}

// NewTunnel describes the tunnel of a project from what Zerops returned for its key.
func NewTunnel(dir string, project entity.Project, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, dnsSetup bool, mtu int) (Tunnel, error) {
	// wg-quick runs the domain and the DNS server in commands as root, so both are checked here.
	dnsServer, err := netip.ParseAddr(string(vpnSettings.Project.Ipv6.Network.Gateway))
	if err == nil && dnsServer.Zone() != "" {
		err = errors.Errorf("%q has a zone", dnsServer)
	}
	if err != nil {
		return Tunnel{}, errors.Wrap(err, "invalid IPv6 gateway of the project")
	}
	domain, err := TunnelDomain(project.PublicZone.Native())
	if err != nil {
		return Tunnel{}, err
	}

	name := TunnelName(project.Id.Native())
	return Tunnel{
		Name:       name,
		PrivateKey: privateKey,
		TunnelInfo: TunnelInfo{
			ProjectId:   project.Id,
			ProjectName: project.Name.Native(),
			Domain:      domain,
			DnsServer:   dnsServer,
			DnsSetup:    dnsSetup,
			Mtu:         mtu,
		},
		path: tunnelPath(dir, name),
	}, nil
}

func (t Tunnel) Path() string {
	return t.path
}

// Save writes the config file. It is the only place where the private key is kept.
func (t Tunnel) Save(vpnSettings output.ProjectVpnItem) error {
	return file.Replace(t.path, 0600, func(f io.Writer) error {
		return t.generateConfig(f, runtime.GOOS, vpnSettings)
	})
}

// generateConfig writes the config of the zerops VPN with other names and routes.
func (t Tunnel) generateConfig(f io.Writer, goos string, vpnSettings output.ProjectVpnItem) error {
	data, err := defaultTemplateData(t.PrivateKey, vpnSettings, t.Mtu, t.DnsSetup)
	if err != nil {
		return err
	}
	header, err := json.Marshal(t.TunnelInfo)
	if err != nil {
		return errors.WithStack(err)
	}
	data.Header = tunnelHeader + string(header)
	data.Name = t.Name
	data.DnsServer = t.DnsServer.String()
	data.Domain = t.Domain
	data.MatchDomain = t.Domain
	data.ShortNames = false

	// The client network of one project is the service network of another, so only the service networks are routed.
	data.Ipv4Network, data.Ipv6Network = "", ""
	if data.ProjectIpv4Network, err = halves(data.ProjectIpv4Network); err != nil {
		return err
	}
	if data.ProjectIpv6Network, err = halves(data.ProjectIpv6Network); err != nil {
		return err
	}
	return executeTemplate(f, goos, data)
}

// halves splits a network into two. The zerops VPN routes the whole network, and every system prefers the longer route to a half.
// If two interfaces have the same route, Linux refuses the second interface and macOS leaves the route out.
func halves(network string) (string, error) {
	if network == "" {
		return "", nil
	}
	prefix, err := netip.ParsePrefix(network)
	if err != nil {
		return "", errors.Wrap(err, "invalid network of the project")
	}
	if prefix.IsSingleIP() {
		return prefix.String(), nil
	}
	first := netip.PrefixFrom(prefix.Addr(), prefix.Bits()+1).Masked()
	last := first.Addr().AsSlice()
	last[prefix.Bits()/8] |= 0x80 >> (prefix.Bits() % 8)
	second, _ := netip.AddrFromSlice(last)
	return first.String() + ", " + netip.PrefixFrom(second, first.Bits()).String(), nil
}

// Forget deletes the config file and the private key in it.
func (t Tunnel) Forget() error {
	if err := os.Remove(t.path); err != nil && !os.IsNotExist(err) {
		return errors.WithStack(err)
	}
	return nil
}

// Tunnels lists the tunnels that have a config file in dir or an interface in interfaceNames.
// A tunnel is up if this computer holds an address from its config file. On macOS the name of a tunnel stays after its process died, and on Linux an interface can lose its addresses.
// Only a tunnel whose file cannot be read is up by its name.
func Tunnels(dir string, interfaceNames []string, interfaceAddrs []netip.Addr) ([]Tunnel, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, errors.WithStack(err)
	}
	names := slices.Clone(interfaceNames)
	for _, e := range entries {
		names = append(names, strings.TrimSuffix(e.Name(), ".conf"))
	}
	names = slices.DeleteFunc(names, func(name string) bool { return !IsTunnelName(name) })
	slices.Sort(names)

	var tunnels []Tunnel
	for _, name := range slices.Compact(names) {
		t := Tunnel{Name: name, Up: slices.Contains(interfaceNames, name), path: tunnelPath(dir, name)}
		// A file that cannot be read belongs to another user, or a person changed it. The tunnel can still be taken down by its name.
		if config, err := readTunnel(t.path); err == nil {
			t.TunnelInfo, t.PrivateKey, t.addresses, t.routes = config.info, config.privateKey, config.addresses, config.routes
			addresses := config.addresses
			named := t.Up
			t.Up = slices.ContainsFunc(addresses, func(a netip.Addr) bool { return slices.Contains(interfaceAddrs, a) })
			t.Dead = named && !t.Up
		}
		tunnels = append(tunnels, t)
	}
	return tunnels, nil
}

func IsTunnelName(name string) bool {
	return tunnelNamePattern.MatchString(name)
}

func tunnelPath(dir, name string) string {
	return filepath.Join(dir, name+".conf")
}

// Networks are the IPv4 networks of services that the tunnel routes.
func (t Tunnel) Networks() []netip.Prefix {
	return serviceNetworks(t.routes, t.addresses)
}

func readTunnel(path string) (config, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return config{}, errors.WithStack(err)
	}
	c, err := parseConfig(string(text))
	if err != nil {
		return config{}, err
	}
	if c.info.ProjectId == "" {
		return config{}, errors.Errorf("%s is not a config of zcli", path)
	}
	return c, nil
}
