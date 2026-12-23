//go:build linux

package wg

import (
	"context"
	"net"
	"os/exec"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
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

func UpCmd(ctx context.Context, filePath string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "up", filePath)
}

func DownCmd(ctx context.Context, filePath, _ string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "down", filePath)
}

func InterfaceNames() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, errors.Wrap(err, "Can't resolve net interfaces")
	}
	return gn.TransformSlice(interfaces, func(in net.Interface) string {
		return in.Name
	}), nil
}
