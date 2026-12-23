package wg

import (
	"io"
	"net/netip"
	"runtime"
	"strings"
	"text/template"
	"unicode"

	"github.com/pkg/errors"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// GenerateConfig writes the config of the zerops VPN for the system zcli runs on.
func GenerateConfig(f io.Writer, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	return generateConfig(f, runtime.GOOS, privateKey, vpnSettings, mtu, dnsSetup)
}

func generateConfig(f io.Writer, goos string, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	vpnTmpl, ok := vpnTemplates[goos]
	if !ok {
		return errors.Errorf("unsupported operating system %s", goos)
	}
	if err := checkSettings(vpnSettings); err != nil {
		return err
	}
	data, err := defaultTemplateData(privateKey, vpnSettings, mtu, dnsSetup)
	if err != nil {
		return err
	}

	return template.Must(template.New("wg template").Parse(vpnTmpl)).Execute(f, data)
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

// The templates of all systems are here without build tags, so that tests on any system check all of them.
// Three lines of the macOS template end with a space. Keep them, because the config of the zerops VPN must not change.
var vpnTemplates = map[string]string{
	"darwin":  darwinVpnTmpl,
	"linux":   linuxVpnTmpl,
	"windows": windowsVpnTmpl,
}

const darwinVpnTmpl = `
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if .DnsSetup -}}
PostUp = mkdir -p /etc/resolver 
PostUp = echo "nameserver {{.Ipv4NetworkGateway}}" > /etc/resolver/zerops 
PostUp = echo "domain zerops" >> /etc/resolver/zerops
PostUp = echo "search zerops" >> /etc/resolver/zerops
PostDown = rm /etc/resolver/zerops 
{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`

const linuxVpnTmpl = `
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if .DnsSetup -}}
PostUp = resolvectl dns %i {{.Ipv4NetworkGateway}}
PostUp = resolvectl domain %i zerops
{{end}}
[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`

const windowsVpnTmpl = `
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if .DnsSetup -}}
DNS = {{.Ipv4NetworkGateway}}, zerops
### Alternative DNS
# PostUp = powershell -command "Add-DnsClientNrptRule -Namespace 'zerops' -NameServers '{{.Ipv4NetworkGateway}}'"
# PostDown = powershell -command "Get-DnsClientNrptRule | Where { $_.Namespace -match '.*zerops' } | Remove-DnsClientNrptRule -force"
{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`
