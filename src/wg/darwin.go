//go:build darwin

package wg

import (
	"context"
	"net/netip"
	"os"
	"os/exec"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"

	"github.com/zeropsio/zcli/src/i18n"
)

const wgRunDir = "/var/run/wireguard/"

// EmptyDownLeavesDns is true, because wg-quick down with an empty config runs no PostDown, so the DNS entry of the tunnel stays for CleanupCmd.
const EmptyDownLeavesDns = true

const TunnelsSupported = true

// CleanupCmd removes what a dead tunnel leaves: its DNS entry and the file that names its interface. wg-quick refuses to take down a tunnel whose process died.
// The socket of the interface stays, because another VPN may have the interface by now, and wireguard-go replaces a stale socket.
func CleanupCmd(ctx context.Context, interfaceName string) *cmdRunner.ExecCmd {
	const script = `printf 'remove State:/Network/Service/%s/DNS\n' "$1" | scutil && rm -f "/var/run/wireguard/$1.name"`
	return asRoot(ctx, "sh", "-c", script, "zcli", interfaceName)
}

// CheckIpv6 accepts every computer, because a tunnel gets its IPv6 address also with IPv6 switched off.
func CheckIpv6() error {
	return nil
}

// FindResolverProblem knows no problem, because every program on macOS asks the same resolver.
func FindResolverProblem(context.Context, string) ResolverProblem {
	return ResolverUnknown
}

// InterfaceNetworks knows no networks, because the routes on macOS name a utunN interface, not the name that wg-quick gave it.
func InterfaceNetworks(string) []netip.Prefix {
	return nil
}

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

func UpCmd(ctx context.Context, filePath string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "up", filePath)
}

func DownCmd(ctx context.Context, filePath, _ string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "down", filePath)
}

// InterfaceNames reads the names that wg-quick keeps in its run dir, because macOS calls the interfaces themselves utunN.
func InterfaceNames() ([]string, error) {
	items, err := os.ReadDir(wgRunDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, errors.Wrap(err, "Cannot read /var/run/wireguard/ dir")
	}
	var names []string
	for _, i := range items {
		if i.Type()&os.ModeSocket != 0 {
			continue
		}
		if name, ok := strings.CutSuffix(i.Name(), ".name"); ok {
			names = append(names, name)
		}
	}
	return names, nil
}
