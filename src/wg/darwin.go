//go:build darwin

package wg

import (
	"context"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
)

const wgRunDir = "/var/run/wireguard/"

func CheckWgInstallation(checkInstallation, _ bool) error {
	if !checkInstallation {
		return nil
	}
	_, err := exec.LookPath("wg-quick")
	if err != nil {
		return errors.New(i18n.T(i18n.VpnWgQuickIsNotInstalled))
	}

	return nil
}

func GenerateConfig(f io.Writer, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	data, err := defaultTemplateData(privateKey, vpnSettings, mtu, dnsSetup)
	if err != nil {
		return err
	}

	return template.Must(template.New("wg template").Parse(vpnTmpl)).Execute(f, data)
}

func UpCmd(ctx context.Context, filePath string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "up", filePath)
}

func DownCmd(ctx context.Context, filePath, _ string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "down", filePath)
}

var namesPattern = regexp.MustCompile(`State:/Network/Service/(\S+)/DNS`)

// interfaceNames adds the --multi tunnels that have only their names. An interrupted `wg-quick up` removes the tunnel but not the names.
func interfaceNames() ([]string, error) {
	items, err := os.ReadDir(wgRunDir)
	if err != nil && !os.IsNotExist(err) {
		return nil, errors.Wrap(err, "Cannot read /var/run/wireguard/ dir")
	}
	var names []string
	for _, i := range items {
		if i.Type()&os.ModeSocket != 0 {
			continue
		}
		if name, found := strings.CutSuffix(i.Name(), ".name"); found {
			names = append(names, name)
		}
	}
	list := exec.CommandContext(context.Background(), "scutil")
	list.Stdin = strings.NewReader("list State:/Network/Service/" + constants.WgInterfaceName + "-.*/DNS\n")
	keys, _ := list.Output()
	for _, match := range namesPattern.FindAllStringSubmatch(string(keys), -1) {
		if !slices.Contains(names, match[1]) {
			names = append(names, match[1])
		}
	}
	return names, nil
}

// wg-quick runs removeNames before it removes the tunnel. If it ran it last and was interrupted, the names would stay, and each lookup would wait 30 seconds.
// wg-quick replaces %I with the name of the tunnel, so the line is the same in every config.
const removeNames = `PreDown = printf 'remove State:/Network/Service/%I/DNS\n' | scutil
`

// DownConfig is enough to disconnect a tunnel whose config is in the directory of another user.
const DownConfig = "[Interface]\n" + removeNames

// vpnTmpl sets the server of the long names with scutil, because a file in /etc/resolver stays after a restart, and then each lookup waits 30 seconds.
// The names are the last step of the up, because an interrupted wg-quick removes only the tunnel.
// In its commands, \043 stands for #, which starts a comment in the config.
// The route that it deletes leads to the own address of this computer, and a service of another project can have the same address.
var vpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if and .Header .AssignedIpv4Address -}}
PostUp = route -q -n delete -host {{.AssignedIpv4Address}} || true
{{end -}}
{{if .DnsSetup -}}
{{if not .Header -}}
PostUp = mkdir -p /etc/resolver 
PostUp = echo "nameserver {{.Ipv4NetworkGateway}}" > /etc/resolver/zerops 
PostUp = echo "domain zerops" >> /etc/resolver/zerops
PostUp = echo "search zerops" >> /etc/resolver/zerops
PostDown = rm /etc/resolver/zerops 
{{end -}}
PostUp = printf 'd.init\nd.add ServerAddresses * {{.DnsServer}}\nd.add SupplementalMatchDomains * {{.Domain}}\nd.add SupplementalMatchDomainsNoSearch \043 1\nset State:/Network/Service/%I/DNS\n' | scutil
{{end -}}
{{if or .Header .DnsSetup -}}
` + removeNames + `{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`
