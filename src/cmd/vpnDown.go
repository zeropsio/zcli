package cmd

import (
	"context"

	"github.com/pkg/errors"

	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
)

const vpnFlagAll = "all"

func vpnDownCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("down").
		Short(i18n.T(i18n.CmdDescVpnDown)).
		HelpFlag(i18n.T(i18n.CmdHelpVpnDown)).
		Arg(vpnTunnelArgName, cmdBuilder.OptionalArg(), cmdBuilder.OptionalArgLabel(i18n.T(i18n.VpnTunnelArg))).
		BoolFlag(vpnFlagSkipDnsSetup, false, "skip DNS configuration - you will need to use IP addresses to connect to services instead of domain names").
		BoolFlag(vpnFlagSkipCheckInstallation, false, "skip WireGuard installation check").
		BoolFlag(vpnFlagAll, false, i18n.T(i18n.VpnDownAllFlag)).
		// It runs without a sign-in, because the logout of an older zcli leaves tunnels up.
		GuestRunFunc(func(ctx context.Context, cmdData *cmdBuilder.GuestCmdData) error {
			checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)
			dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)
			target, hasTarget := cmdData.Args[vpnTunnelArgName]
			all := cmdData.Params.GetBool(vpnFlagAll)

			switch {
			case all && hasTarget:
				return errors.New(i18n.T(i18n.VpnDownTargetAndAll))
			case all:
				return h.disconnectAll(ctx, cmdData.UxBlocks, dnsSetup, checkInstallation)
			// An empty ID in a script would otherwise match the zerops VPN of an unknown project.
			case hasTarget && target[0] == "":
				return errors.New(i18n.T(i18n.VpnDownEmptyTarget))
			case hasTarget:
				return h.disconnectTarget(ctx, cmdData, target[0], dnsSetup, checkInstallation)
			}
			zeropsUp, err := h.zeropsUp()
			tunnels, _ := h.upTunnels()
			if err == nil && !zeropsUp && len(tunnels) > 0 {
				return errors.New(i18n.T(i18n.VpnDownOnlyTunnels, tunnelList(tunnels), tunnels[0].Name))
			}
			root := h.newRoot()
			if err := disconnectVpn(ctx, root, cmdData.UxBlocks, dnsSetup, checkInstallation); err != nil {
				return err
			}
			if err := root.run(ctx); err != nil {
				return err
			}
			if len(tunnels) > 0 {
				cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnDownOthersStay, tunnelList(tunnels))))
			}
			return nil
		})
}

func disconnectVpn(ctx context.Context, root *rootCommands, uxBlocks uxBlock.UxBlocks, dnsSetup, checkInstallation bool) error {
	return disconnectVpnThen(ctx, root, dnsSetup, checkInstallation, func(err error) error {
		if err != nil {
			return err
		}
		uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnDown)))
		return nil
	})
}

// disconnectVpnThen takes the zerops VPN down and hands the error to done.
func disconnectVpnThen(ctx context.Context, root *rootCommands, dnsSetup, checkInstallation bool, done func(err error) error) error {
	filePath, _, err := constants.WgConfigFilePath()
	if err != nil {
		return err
	}
	return wgQuickDown(ctx, root, filePath, constants.WgInterfaceName, checkInstallation, dnsSetup, done)
}
