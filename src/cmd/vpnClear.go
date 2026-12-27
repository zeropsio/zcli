package cmd

import (
	"context"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/dto/input/body"
	"github.com/zeropsio/zerops-go/dto/input/path"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func vpnClearCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("clear").
		Short("Disconnects the VPN of the project, removes its registered public key from the project via API and deletes the locally stored wg key.").
		ScopeLevel(cmdBuilder.ScopeProject()).
		HelpFlag("Help for the 'vpn clear' command.").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			project, err := cmdData.Project.Expect("project is null")
			if err != nil {
				return err
			}

			if otherProjectId, ok := otherConnectedProject(cmdData.CliStorage.Data().ProjectVpnKeyRegistry, project.Id); ok {
				cmdData.UxBlocks.PrintInfoText(i18n.T(i18n.VpnClearOtherProjectConnected, otherProjectId))
			} else if vpnDownErr := disconnectVpn(ctx, cmdData.UxBlocks, false, false); vpnDownErr != nil {
				cmdData.UxBlocks.PrintWarningTextf("vpn down: %s", vpnDownErr)
			}

			if vpnKey, ok := cmdData.CliStorage.Data().ProjectVpnKeyRegistry[project.Id]; ok {
				wgKey, err := wgtypes.ParseKey(vpnKey.Key)
				if err != nil {
					return err
				}

				deleteResponse, err := cmdData.RestApiClient.DeleteProjectVpn(
					ctx,
					path.ProjectId{Id: project.Id},
					body.PostProjectVpn{PublicKey: types.String(wgKey.PublicKey().String())},
				)
				if err != nil {
					return err
				}
				if err := deleteResponse.Err(); err != nil {
					return err
				}

				cmdData.UxBlocks.PrintSuccessTextf("Removed registered public key from project via API: %s", wgKey.PublicKey().String())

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

// otherConnectedProject returns the project whose key the connected VPN uses, if it is not the given project.
// If the project of the connected VPN cannot be told, clear disconnects it, because sudo or another user could have connected the given project.
func otherConnectedProject(registry map[uuid.ProjectId]entity.VpnKey, projectId uuid.ProjectId) (uuid.ProjectId, bool) {
	filePath, _, err := constants.WgConfigFilePath()
	if err != nil {
		return "", false
	}
	privateKey, connected := wg.ConnectedKey(filePath)
	if !connected {
		return "", false
	}
	for id, vpnKey := range registry {
		if vpnKey.Key == privateKey {
			return id, id != projectId
		}
	}
	return "", false
}
