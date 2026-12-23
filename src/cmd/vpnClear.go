package cmd

import (
	"context"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func vpnClearCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("clear").
		Short("Disconnects Zerops VPN, removes registered public key from the project via API and deletes locally stored wg key.").
		ScopeLevel(cmdBuilder.ScopeProject()).
		HelpFlag("Help for the 'vpn clear' command.").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			project, err := cmdData.Project.Expect("project is null")
			if err != nil {
				return err
			}

			// The zerops VPN of another project stays connected. If its project is unknown, it may be this one.
			if active := h.zeropsVpn(cmdData.VpnKeys); active.Up && (active.ProjectId == "" || active.ProjectId == project.Id) {
				if vpnDownErr := disconnectVpn(ctx, cmdData.UxBlocks, false, false); vpnDownErr != nil {
					cmdData.UxBlocks.PrintWarningTextf("vpn down: %s", vpnDownErr)
				}
			}

			if vpnKey, ok := cmdData.CliStorage.Data().ProjectVpnKeyRegistry[project.Id]; ok {
				wgKey, err := wgtypes.ParseKey(vpnKey.Key)
				if err != nil {
					return err
				}

				if err := deleteProjectVpn(ctx, cmdData.RestApiClient, project.Id, wgKey.PublicKey()); err != nil {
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
