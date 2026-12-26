package cmd

import (
	"context"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func vpnClearCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("clear").
		Short(i18n.T(i18n.CmdDescVpnClear)).
		ScopeLevel(cmdBuilder.ScopeProject()).
		BoolFlag(vpnFlagMulti, false, i18n.T(i18n.VpnClearMultiFlag)).
		HelpFlag("Help for the 'vpn clear' command.").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			project, err := cmdData.Project.Expect("project is null")
			if err != nil {
				return err
			}

			onlyTunnel := cmdData.Params.OnCommandLine(vpnFlagMulti) && cmdData.Params.GetBool(vpnFlagMulti)
			tunnels, unlock, err := h.lockTunnels(ctx, cmdData.UxBlocks)
			if err != nil {
				return err
			}
			defer unlock()
			root := h.newRoot()
			hadTunnel, err := h.clearTunnel(ctx, cmdData, root, tunnels, project.Id)
			if err != nil {
				return err
			}
			// Without a batch the tunnel is gone already, so other zcli commands need not wait for the rest.
			if !root.batch {
				unlock()
			}
			if onlyTunnel {
				if err := root.run(ctx); err != nil {
					return err
				}
				if !hadTunnel {
					cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnClearNoTunnel, project.Name.Native())))
				}
				return nil
			}

			// The zerops VPN of another project stays connected. If its project is unknown, it may be this one.
			if active := h.zeropsVpn(cmdData.VpnKeys); active.Up && (active.ProjectId == "" || active.ProjectId == project.Id) {
				err := disconnectVpnThen(ctx, root, false, false, func(err error) error {
					if err != nil {
						cmdData.UxBlocks.PrintWarningTextf("vpn down: %s", err)
						return nil
					}
					cmdData.UxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnDown)))
					return nil
				})
				if err != nil {
					cmdData.UxBlocks.PrintWarningTextf("vpn down: %s", err)
				}
			}
			if err := root.run(ctx); err != nil {
				return err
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
