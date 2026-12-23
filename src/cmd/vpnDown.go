package cmd

import (
	"context"

	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
)

func vpnDownCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("down").
		Short(i18n.T(i18n.CmdDescVpnDown)).
		HelpFlag(i18n.T(i18n.CmdHelpVpnDown)).
		BoolFlag(vpnFlagSkipDnsSetup, false, "skip DNS configuration - you will need to use IP addresses to connect to services instead of domain names").
		BoolFlag(vpnFlagSkipCheckInstallation, false, "skip WireGuard installation check").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)
			dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)
			return disconnectVpn(ctx, cmdData.UxBlocks, dnsSetup, checkInstallation)
		})
}

func disconnectVpn(ctx context.Context, uxBlocks uxBlock.UxBlocks, dnsSetup, checkInstallation bool) error {
	filePath, _, err := constants.WgConfigFilePath()
	if err != nil {
		return err
	}
	if err := wgQuickDown(ctx, filePath, constants.WgInterfaceName, checkInstallation, dnsSetup); err != nil {
		return err
	}

	uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnDown)))

	return nil
}
