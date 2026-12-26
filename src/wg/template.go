package wg

import (
	"io"
	"runtime"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// GenerateConfig writes the config of the zerops VPN for the system that zcli runs on.
func GenerateConfig(f io.Writer, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	return generateConfig(f, runtime.GOOS, privateKey, vpnSettings, mtu, dnsSetup)
}

func generateConfig(f io.Writer, goos string, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	data, err := defaultTemplateData(privateKey, vpnSettings, mtu, dnsSetup)
	if err != nil {
		return err
	}
	return executeTemplate(f, goos, data)
}

func executeTemplate(f io.Writer, goos string, data TemplateData) error {
	vpnTmpl, ok := vpnTemplates[goos]
	if !ok {
		return errors.Errorf("unsupported operating system %s", goos)
	}
	return template.Must(template.New("wg template").Parse(vpnTmpl)).Execute(f, data)
}

// The templates of all systems are here without build tags, so that tests on any system check all of them.
// Three lines of the macOS template end with a space. Keep them, because the config of the zerops VPN must not change.
var vpnTemplates = map[string]string{
	"darwin":  darwinVpnTmpl,
	"linux":   linuxVpnTmpl,
	"windows": windowsVpnTmpl,
}

const darwinVpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if and .DnsSetup .ShortNames -}}
PostUp = mkdir -p /etc/resolver 
PostUp = echo "nameserver {{.DnsServer}}" > /etc/resolver/{{.Domain}} 
PostUp = echo "domain {{.Domain}}" >> /etc/resolver/{{.Domain}}
PostUp = echo "search {{.Domain}}" >> /etc/resolver/{{.Domain}}
PostDown = rm /etc/resolver/{{.Domain}} 
{{end -}}
{{if and .DnsSetup .MatchDomain -}}
PostUp = printf 'd.init\nd.add ServerAddresses * {{.DnsServer}}\nd.add SupplementalMatchDomains * {{.MatchDomain}}\nd.add SupplementalMatchDomainsNoSearch \043 1\nset State:/Network/Service/{{.Name}}/DNS\n' | scutil
PostDown = printf 'remove State:/Network/Service/{{.Name}}/DNS\n' | scutil
{{end -}}
{{if and .AssignedIpv4Address (not .ShortNames) -}}
PostUp = route -q -n delete -host {{.AssignedIpv4Address}} || true
{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}{{if .Ipv4Network}}, {{.Ipv4Network}}{{end}}{{if .Ipv6Network}}, {{.Ipv6Network}}{{end}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`

const linuxVpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if and .DnsSetup .ShortNames -}}
PostUp = resolvectl dns %i {{.DnsServer}}
PostUp = resolvectl domain %i {{.Domain}}{{if .MatchDomain}} '~{{.MatchDomain}}'{{end}}
{{else if .DnsSetup -}}
PostUp = resolvectl dnsovertls %i no || true
PostUp = resolvectl dnssec %i no || true
PostUp = resolvectl dns %i {{.DnsServer}} || true
PostUp = resolvectl domain %i '~{{.MatchDomain}}' || true
{{end}}
[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}{{if .Ipv4Network}}, {{.Ipv4Network}}{{end}}{{if .Ipv6Network}}, {{.Ipv6Network}}{{end}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`

const windowsVpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if and .DnsSetup .ShortNames -}}
DNS = {{.DnsServer}}, {{.Domain}}
### Alternative DNS
# PostUp = powershell -command "Add-DnsClientNrptRule -Namespace '{{.Domain}}' -NameServers '{{.DnsServer}}'"
# PostDown = powershell -command "Get-DnsClientNrptRule | Where { $_.Namespace -match '.*{{.Domain}}' } | Remove-DnsClientNrptRule -force"
{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}{{if .Ipv4Network}}, {{.Ipv4Network}}{{end}}{{if .Ipv6Network}}, {{.Ipv6Network}}{{end}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`
