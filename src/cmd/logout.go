package cmd

import (
	"context"
	stderrors "errors"
	"slices"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/loginSession"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zcli/src/zeropsRestApiClient"
)

func logoutCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("logout").
		Short(i18n.T(i18n.CmdDescLogout)).
		HelpFlag(i18n.T(i18n.CmdHelpLogout)).
		GuestRunFunc(func(ctx context.Context, cmdData *cmdBuilder.GuestCmdData) error {
			uxBlocks := cmdData.UxBlocks
			data := cmdData.CliStorage.Data()
			envToken := cmdBuilder.EnvToken()
			hasStoredLogin := data.Token != "" || data.LoginSession.IsSet()

			// The tunnels of another user stay, because their keys are not in this user's files. If the lock fails, all tunnels stay.
			tunnels, unlock, lockErr := h.lockTunnels(ctx, uxBlocks)
			if lockErr == nil {
				defer unlock()
			}
			tunnels = slices.DeleteFunc(tunnels, func(t wg.Tunnel) bool { return t.ProjectId == "" })
			// The keys are removed at Zerops while the login still works.
			var keysLeft []wg.Tunnel
			if envToken != "" || hasStoredLogin {
				restApiClient, _ := cmdBuilder.NewRestApiClient(data, cmdData.CliStorage)
				keysLeft = deleteTunnelKeys(ctx, restApiClient, tunnels)
			} else {
				// An older zcli logged out first, so every key stays at Zerops.
				keysLeft = tunnels
			}

			// Personal tokens stay valid, only a browser login is revoked on the server.
			if data.LoginSession.IsSet() {
				revokeLoginSession(ctx, uxBlocks, cmdData.CliStorage, data.RegionData.Address)
			}

			_, err := cmdData.CliStorage.Clear()
			if err != nil {
				return err
			}

			uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.LogoutVpnDisconnecting)))
			vpnActive, err := h.zeropsUp()
			if err != nil {
				return err
			}
			vpnLeft := false
			root := h.newRoot()
			if vpnActive {
				err := disconnectVpnThen(ctx, root, false, false, func(err error) error {
					if err == nil {
						uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnDown)))
					}
					vpnLeft = vpnLeft || err != nil
					return nil
				})
				vpnLeft = vpnLeft || err != nil
			}
			tunnelsErr := eachTunnel(tunnels, func(t wg.Tunnel) error { return forgetTunnel(ctx, root, uxBlocks, t, false) })
			if err := stderrors.Join(tunnelsErr, root.run(ctx)); err != nil {
				uxBlocks.PrintWarning(styles.WarningLine(err.Error()))
				vpnLeft = true
			}
			for _, t := range keysLeft {
				uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelKeyLeft, t.ProjectName, t.PrivateKey.PublicKey().String(), t.ProjectId.Native())))
			}

			switch {
			case envToken != "":
				uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.LogoutEnvToken, constants.CliTokenEnvVar)))
			case !hasStoredLogin:
				uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.LogoutNotLoggedIn)))
			case vpnLeft:
				uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.LogoutSuccessVpnLeft)))
			default:
				uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.LogoutSuccess)))
			}
			return nil
		})
}

// revokeLoginSession goes through the refreshing source, because logging out with an expired access token would leave its refresh token valid.
func revokeLoginSession(ctx context.Context, uxBlocks uxBlock.UxBlocks, storage *cliStorage.Handler, host string) {
	if host == "" {
		host = constants.DefaultRegion
	}
	source := loginSession.New(storage, zeropsRestApiClient.NewClient(host))
	response, err := zeropsRestApiClient.NewTokenSourceClient(source, host).PostAuthLogout(ctx)
	if err == nil {
		_, err = response.Output()
	}
	if err != nil && !source.Expired() {
		uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.LogoutRevokeFailed, err.Error())))
	}
}
