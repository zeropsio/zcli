//go:build darwin

package wg

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"

	"github.com/zeropsio/zcli/src/i18n"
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
