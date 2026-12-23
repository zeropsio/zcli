//go:build linux

package wg

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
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
	return wgQuickCmd(ctx, "up", filePath)
}

func DownCmd(ctx context.Context, filePath, _ string) (err *cmdRunner.ExecCmd) {
	return wgQuickCmd(ctx, "down", filePath)
}

// appArmorProfile is the AppArmor profile that Ubuntu ships for wg-quick since 25.04. It forbids sudo inside wg-quick and lets wg-quick read configs only in wgConfigDir.
var appArmorProfile = "/etc/apparmor.d/wg-quick"

const wgConfigDir = "/etc/wireguard"

// stagedWgQuickScript runs wg-quick as root with a copy of the config in wgConfigDir and removes the copy when wg-quick ends, also on a signal.
// It never overwrites or removes a file that was there before. Arguments: action, wg-quick, config, copy, the text for a copy that exists already.
const stagedWgQuickScript = `if [ -e "$4" ] || [ -L "$4" ]; then printf '%s\n' "$5" >&2; exit 1; fi
mkdir -p -m 700 "${4%/*}" && (umask 077 && set -C && : > "$4") || exit
trap 'rm -f -- "$4"' EXIT
trap 'exit 1' HUP INT TERM
cat -- "$3" > "$4" || exit
"$2" "$1" "$4"`

// wgQuickCmd runs wg-quick with the config where it is. If the AppArmor profile exists and the config is outside wgConfigDir, it runs stagedWgQuickScript as root instead.
// The profile file is the sign, not whether the profile is loaded or enforced, because the staged run works in every state of the profile.
func wgQuickCmd(ctx context.Context, action, filePath string) *cmdRunner.ExecCmd {
	if _, err := os.Stat(appArmorProfile); err != nil || filepath.Dir(filePath) == wgConfigDir {
		return cmdRunner.CommandContext(ctx, "wg-quick", action, filePath)
	}

	// Root's PATH under sudo may not hold the wg-quick that this user runs.
	wgQuick, err := exec.LookPath("wg-quick")
	if err != nil {
		wgQuick = "wg-quick"
	}
	staged := filepath.Join(wgConfigDir, filepath.Base(filePath))
	args := []string{"-c", stagedWgQuickScript, "zcli", action, wgQuick, filePath, staged, i18n.T(i18n.VpnWgConfigExists, staged)}
	display := wgQuick + " " + action + " " + staged
	if os.Geteuid() == 0 {
		return cmdRunner.CommandContext(ctx, "/bin/sh", args...).SetDisplay(display)
	}
	return cmdRunner.CommandContext(ctx, "sudo", append([]string{"--", "/bin/sh"}, args...)...).SetDisplay("sudo " + display)
}

func InterfaceExists() (bool, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return false, errors.Wrap(err, "Can't resolve net interfaces")
	}
	_, found := gn.FindFirst(interfaces, func(in net.Interface) bool {
		return in.Name == constants.WgInterfaceName
	})
	return found, nil
}

var vpnTmpl = `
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
