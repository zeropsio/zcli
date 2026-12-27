package cmd

import (
	"context"
	stderrors "errors"
	"os"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/terminal"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/models/selector"
	"github.com/zeropsio/zcli/src/uxBlock/models/table"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/wg"
)

func vpnDownCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("down").
		Short(i18n.T(i18n.CmdDescVpnDown)).
		Arg(cmdBuilder.ProjectArgName, cmdBuilder.OptionalArg()).
		BoolFlag(vpnFlagAll, false, i18n.T(i18n.VpnDownAllFlag)).
		HelpFlag(i18n.T(i18n.CmdHelpVpnDown)).
		BoolFlag(vpnFlagSkipDnsSetup, false, "skip DNS configuration - you will need to use IP addresses to connect to services instead of domain names").
		BoolFlag(vpnFlagSkipCheckInstallation, false, "skip WireGuard installation check").
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)
			dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)

			vpns, err := connectedVpns(cmdData.VpnKeys)
			if err != nil {
				return err
			}
			chosen, err := chooseVpns(ctx, cmdData, vpns)
			if err != nil {
				return err
			}

			connected := slices.Clone(vpns)
			for _, vpn := range chosen {
				// A VPN that cannot be disconnected does not keep the others connected.
				if downErr := disconnectVpn(ctx, cmdData.UxBlocks, vpn, dnsSetup, checkInstallation); downErr != nil {
					err = stderrors.Join(err, downErr)
					continue
				}
				connected = slices.DeleteFunc(connected, func(other connectedVpn) bool { return other.tunnel == vpn.tunnel })
			}
			if len(connected) > 0 && len(connected) < len(vpns) {
				cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnStillConnected), vpnProjectNames(ctx, cmdData, connected)))
			}
			return err
		})
}

// chooseVpns asks if several VPNs are connected, or one whose project zcli does not know.
// Without a terminal, no argument means the VPN without --multi, because existing scripts know no other.
func chooseVpns(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, vpns []connectedVpn) ([]connectedVpn, error) {
	targets, given := cmdData.Args[cmdBuilder.ProjectArgName]
	all := typedFlag(cmdData.Params, vpnFlagAll)
	switch {
	case len(vpns) == 0 && (given || all):
		return nil, errors.New(i18n.T(i18n.VpnNoneConnected))
	case len(vpns) == 0:
		// wg-quick reports the error.
		return []connectedVpn{{tunnel: constants.WgInterfaceName}}, nil
	case all && !given:
		return vpns, nil
	case !given && terminal.IsInteractive():
		if len(vpns) == 1 && vpns[0].ours() {
			return vpns, nil
		}
		return selectVpns(ctx, cmdData, vpns)
	}
	chosen := gn.FilterSlice(vpns, func(vpn connectedVpn) bool {
		if given {
			return !all && vpn.project.Id != "" && vpn.project.Id.Native() == targets[0]
		}
		return vpn.tunnel == constants.WgInterfaceName
	})
	if len(chosen) == 0 {
		return nil, errors.New(i18n.T(i18n.VpnNotConnected, vpnProjectNames(ctx, cmdData, vpns)))
	}
	return chosen, nil
}

func selectVpns(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, vpns []connectedVpn) ([]connectedVpn, error) {
	header, body := vpnTableRows(ctx, cmdData, vpns)
	body.AddCellsRow(
		table.NewCell(i18n.T(i18n.VpnDownAll)).
			SetStyle(styles.DefaultStyle().Foreground(styles.GreenColor).Bold(true)).
			SetPretty(true),
	)
	selected, err := uxBlock.Run(
		selector.NewRoot(
			ctx,
			body,
			selector.WithLabel(i18n.T(i18n.ProjectSelectorPrompt)),
			selector.WithHeader(header),
			selector.WithSetEnableFiltering(true),
		),
		selector.GetOneSelectedFunc,
	)
	if err != nil {
		return nil, err
	}
	if selected == len(vpns) {
		return vpns, nil
	}
	return vpns[selected : selected+1], nil
}

func vpnProjectNames(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, vpns []connectedVpn) string {
	names := gn.TransformSlice(vpns, func(vpn connectedVpn) string { return vpnProjectName(ctx, cmdData, vpn) })
	return strings.Join(names, ", ")
}

func disconnectVpn(ctx context.Context, uxBlocks uxBlock.UxBlocks, vpn connectedVpn, dnsSetup, checkInstallation bool) error {
	err := wg.CheckWgInstallation(checkInstallation, dnsSetup)
	if err != nil {
		return err
	}

	filePath, fileMode, err := vpnConfigFilePath(vpn.tunnel)
	if err != nil {
		return err
	}
	// Before a person answers, another zcli can connect another project.
	if config, _ := wg.ReadConfig(filePath); vpn.privateKey != "" && config.PrivateKey != vpn.privateKey {
		return errors.New(i18n.T(i18n.VpnReplaced))
	}

	// create empty file if not exists, only thing wg-quick needs is a proper file name
	f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return err
	}
	defer f.Close()
	// If another user connected the VPN, its config is not here.
	if info, err := f.Stat(); err == nil && info.Size() == 0 {
		if _, err := f.WriteString(wg.DownConfig); err != nil {
			return errors.WithStack(err)
		}
		defer func() { _ = f.Truncate(0) }()
	}

	_, err = cmdRunner.Run(wg.DownCmd(ctx, filePath, vpn.tunnel))
	// If the process of the tunnel died, the tunnel is still listed, and wg-quick disconnects it only after it connected it again.
	tunnels, _ := vpnTunnelNames()
	dead := err != nil && strings.Contains(err.Error(), "is not a WireGuard interface") && slices.Contains(tunnels, vpn.tunnel)
	if dead && vpn.tunnel != constants.WgInterfaceName {
		if _, upErr := cmdRunner.Run(wg.UpCmd(ctx, filePath)); upErr == nil {
			_, err = cmdRunner.Run(wg.DownCmd(ctx, filePath, vpn.tunnel))
		}
	}
	if err != nil {
		return wg.ExplainWgQuickError(err)
	}

	uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnDown)))

	return nil
}
