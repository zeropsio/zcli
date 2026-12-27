package cmd

import (
	"context"
	"os"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/errorsx"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/dto/input/body"
	"github.com/zeropsio/zerops-go/dto/input/path"
	"github.com/zeropsio/zerops-go/errorCode"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func vpnClearCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("clear").
		Short("Disconnects the project and removes its VPN keys from Zerops and from this computer. Other projects stay connected.").
		ScopeLevel(cmdBuilder.ScopeProject()).
		Arg(cmdBuilder.ProjectArgName, cmdBuilder.OptionalArg()).
		HelpFlag("Help for the 'vpn clear' command.").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			project, err := cmdData.Project.Expect("project is null")
			if err != nil {
				return err
			}

			tunnel, _, _ := vpnMultiTunnel(project)
			filePath, _, err := vpnConfigFilePath(tunnel)
			if err != nil {
				return err
			}
			// The file exists only if the project was connected with --multi.
			if _, err := os.Stat(filePath); err == nil {
				unlock, err := lockMultiVpns(ctx, cmdData.UxBlocks, filePath)
				if err != nil {
					return err
				}
				defer unlock()
			}
			vpns, err := connectedVpns(cmdData.VpnKeys)
			if err != nil {
				return err
			}
			vpn, connected := findVpn(vpns, tunnel)
			if connected && vpn.project.Id != project.Id {
				return errors.New(i18n.T(i18n.VpnUnknownProject))
			}
			if config, err := wg.ReadConfig(filePath); err == nil && config.Project.Id == project.Id {
				if connected {
					// If the VPN stayed connected without its config, zcli would not know its project.
					if err := disconnectVpn(ctx, cmdData.UxBlocks, vpn, false, false); err != nil {
						return err
					}
				}
				// If an earlier clear was interrupted, Zerops does not have the key any more.
				err := deleteProjectVpn(ctx, cmdData, project.Id, config.PrivateKey)
				if err != nil && !errorsx.Is(err, errorsx.ErrorCode(errorCode.VpnPublicKeyNotFound)) {
					return err
				}
				if err := os.Remove(filePath); err != nil {
					return errors.WithStack(err)
				}
			}

			// If nothing is connected, wg-quick reports it. The VPN of another project stays connected.
			plain, plainConnected := findVpn(vpns, constants.WgInterfaceName)
			if len(vpns) == 0 || plainConnected && (plain.project.Id == "" || plain.project.Id == project.Id) {
				if vpnDownErr := disconnectVpn(ctx, cmdData.UxBlocks, plain, false, false); vpnDownErr != nil {
					cmdData.UxBlocks.PrintWarningTextf("vpn down: %s", vpnDownErr)
				}
			}

			if vpnKey, ok := cmdData.CliStorage.Data().ProjectVpnKeyRegistry[project.Id]; ok {
				if err := deleteProjectVpn(ctx, cmdData, project.Id, vpnKey.Key); err != nil {
					return err
				}

				_, err = cmdData.CliStorage.Update(func(data cliStorage.Data) cliStorage.Data {
					delete(data.ProjectVpnKeyRegistry, project.Id)
					cmdData.UxBlocks.PrintSuccessText("Deleted locally stored wg keys.")
					return data
				})
				if err != nil {
					return err
				}
			}

			return nil
		})
}

func deleteProjectVpn(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, projectId uuid.ProjectId, privateKey string) error {
	wgKey, err := wgtypes.ParseKey(privateKey)
	if err != nil {
		return err
	}

	deleteResponse, err := cmdData.RestApiClient.DeleteProjectVpn(
		ctx,
		path.ProjectId{Id: projectId},
		body.PostProjectVpn{PublicKey: types.String(wgKey.PublicKey().String())},
	)
	if err != nil {
		return err
	}
	if err := deleteResponse.Err(); err != nil {
		return err
	}

	cmdData.UxBlocks.PrintSuccessTextf("Removed registered public key from project via API: %s", wgKey.PublicKey().String())
	return nil
}
