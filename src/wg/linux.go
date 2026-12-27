//go:build linux

package wg

import (
	"context"
	"io"
	"net"
	"os/exec"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func CheckWgInstallation(checkInstallation, dnsSetup bool) error {
	if !checkInstallation {
		return nil
	}
	if _, err := exec.LookPath("wg-quick"); err != nil {
		return errors.New(i18n.T(i18n.VpnWgQuickIsNotInstalled))
	}
	// Debian does not have it by default anymore
	if dnsSetup {
		if _, err := exec.LookPath("resolvectl"); err != nil {
			return errors.New(i18n.T(i18n.VpnResolveCtlIsNotInstalled))
		}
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

func interfaceNames() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, errors.Wrap(err, "Can't resolve net interfaces")
	}
	return gn.TransformSlice(interfaces, func(in net.Interface) string { return in.Name }), nil
}

// DownConfig is empty, because the names go with the interface.
const DownConfig = ""

var vpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if .DnsSetup -}}
PostUp = resolvectl dns %i {{.DnsServer}}
PostUp = resolvectl domain %i {{if .Header}}'~{{.Domain}}'{{else}}zerops{{end}}
{{end}}
[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`
