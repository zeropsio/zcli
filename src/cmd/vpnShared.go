package cmd

import (
	"context"
	"os"
	"slices"
	"time"

	"github.com/pkg/errors"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/uxHelpers"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zcli/src/zeropsRestApiClient"
	"github.com/zeropsio/zerops-go/dto/input/body"
	"github.com/zeropsio/zerops-go/dto/input/path"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
)

// vpnHost is what the VPN commands ask this computer directly, not through a program in PATH.
// Tests pass their own, so that no test sees a VPN of the computer that runs it.
type vpnHost struct {
	interfaceNames func() ([]string, error)
}

func newVpnHost() vpnHost {
	return vpnHost{
		interfaceNames: wg.InterfaceNames,
	}
}

// zeropsUp reports whether the zerops VPN is up. It is the one that zcli vpn up connects.
func (h vpnHost) zeropsUp() (bool, error) {
	names, err := h.interfaceNames()
	return slices.Contains(names, constants.WgInterfaceName), err
}

// postProjectVpn registers the key and returns the VPN setup. The API asks for sudo mode only for a new key.
func postProjectVpn(
	ctx context.Context,
	cmdData *cmdBuilder.LoggedUserCmdData,
	projectId uuid.ProjectId,
	publicKey wgtypes.Key,
) (output.ProjectVpnItem, error) {
	var vpnSettings output.ProjectVpnItem
	err := cmdData.WithSudo(ctx, func() error {
		response, err := cmdData.RestApiClient.PostProjectVpn(
			ctx,
			path.ProjectId{Id: projectId},
			body.PostProjectVpn{PublicKey: types.String(publicKey.String())},
		)
		if err != nil {
			return err
		}
		vpnSettings, err = response.Output()
		return err
	})
	return vpnSettings, err
}

func deleteProjectVpn(ctx context.Context, restApiClient *zeropsRestApiClient.Handler, projectId uuid.ProjectId, publicKey wgtypes.Key) error {
	response, err := restApiClient.DeleteProjectVpn(
		ctx,
		path.ProjectId{Id: projectId},
		body.PostProjectVpn{PublicKey: types.String(publicKey.String())},
	)
	if err != nil {
		return err
	}
	return response.Err()
}

func getOrCreatePrivateVpnKey(projectId uuid.ProjectId, cmdData *cmdBuilder.LoggedUserCmdData) (wgtypes.Key, error) {
	if vpnKey, exists := cmdData.VpnKeys[projectId]; exists {
		wgKey, err := wgtypes.ParseKey(vpnKey.Key)
		if err == nil {
			return wgKey, nil
		}

		cmdData.UxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPrivateKeyCorrupted)))
	}
	return createPrivateVpnKey(cmdData.UxBlocks)
}

func createPrivateVpnKey(uxBlocks uxBlock.UxBlocks) (wgtypes.Key, error) {
	vpnKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return wgtypes.Key{}, err
	}

	uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnPrivateKeyCreated)))

	return vpnKey, nil
}

func saveVpnKey(cmdData *cmdBuilder.LoggedUserCmdData, projectId uuid.ProjectId, privateKey wgtypes.Key) error {
	_, err := cmdData.CliStorage.Update(func(data cliStorage.Data) cliStorage.Data {
		if data.ProjectVpnKeyRegistry == nil {
			data.ProjectVpnKeyRegistry = make(map[uuid.ProjectId]entity.VpnKey)
		}
		data.ProjectVpnKeyRegistry[projectId] = entity.VpnKey{
			ProjectId: projectId,
			Key:       privateKey.String(),
			CreatedAt: time.Now(),
		}

		return data
	})
	return err
}

func wgQuickUp(ctx context.Context, filePath string, checkInstallation, dnsSetup bool) error {
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}
	_, err := cmdRunner.Run(wg.UpCmd(ctx, filePath))
	return wg.ExplainWgQuickError(err)
}

func wgQuickDown(ctx context.Context, filePath string, interfaceName string, checkInstallation, dnsSetup bool) error {
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}
	// create empty file if not exists, only thing wg-quick needs is a proper file name
	f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = cmdRunner.Run(wg.DownCmd(ctx, filePath, interfaceName))
	return wg.ExplainWgQuickError(err)
}

// isVpnUp repeats the check until it passes, six times at most.
func isVpnUp(ctx context.Context, uxBlocks *uxBlock.Blocks, check func(ctx context.Context) error) bool {
	p := []uxHelpers.Process{
		{
			F: func(ctx context.Context, _ *uxHelpers.Process) error {
				for range 6 {
					if check(ctx) == nil {
						return nil
					}

					time.Sleep(time.Millisecond * 500)
				}
				return errors.New(i18n.T(i18n.VpnPingFailed))
			},
			RunningMessage: i18n.T(i18n.VpnCheckingConnection),
		},
	}

	err := uxHelpers.ProcessCheckWithSpinner(ctx, uxBlocks, p)

	return err == nil
}
