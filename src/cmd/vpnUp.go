package cmd

import (
	"context"
	"os"

	"github.com/pkg/errors"

	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/nettools"
	"github.com/zeropsio/zcli/src/terminal"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/uxHelpers"
	"github.com/zeropsio/zcli/src/wg"
)

const vpnCheckAddress = "logger.core.zerops"

const (
	vpnFlagMtu                   = "mtu"
	vpnFlagAutoDisconnect        = "auto-disconnect"
	vpnFlagSkipDnsSetup          = "skip-dns-setup"
	vpnFlagSkipVpnTest           = "skip-vpn-test"
	vpnFlagSkipCheckInstallation = "skip-check-installation"
	vpnFlagSkipConnect           = "skip-connect"
	vpnFlagOutput                = "output"
)

func vpnUpCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("up").
		Short(i18n.T(i18n.CmdDescVpnUp)).
		ScopeLevel(cmdBuilder.ScopeProject()).
		Arg(cmdBuilder.ProjectArgName, cmdBuilder.OptionalArg()).
		IntFlag(vpnFlagMtu, 1420, i18n.T(i18n.VpnMtuFlag)).
		BoolFlag(vpnFlagAutoDisconnect, false, i18n.T(i18n.VpnAutoDisconnectFlag)).
		BoolFlag(vpnFlagSkipDnsSetup, false, "skip DNS configuration - you will need to use IP addresses to connect to services instead of domain names").
		BoolFlag(vpnFlagSkipVpnTest, false, "skip VPN connectivity test after connection is established").
		BoolFlag(vpnFlagSkipCheckInstallation, false, "skip WireGuard installation check").
		HelpFlag(i18n.T(i18n.CmdHelpVpnUp)).
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)
			vpnTest := !cmdData.Params.GetBool(vpnFlagSkipVpnTest)
			checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)

			uxBlocks := cmdData.UxBlocks
			project, err := cmdData.Project.Expect("project is null")
			if err != nil {
				return err
			}

			vpnActive, err := h.zeropsUp()
			if err != nil {
				return err
			}
			if vpnActive {
				answer := vpnAnswerDisconnect
				if !cmdData.Params.GetBool(vpnFlagAutoDisconnect) {
					if answer, err = h.askAboutActiveVpn(ctx, cmdData, project); err != nil {
						return err
					}
				}
				if answer == vpnAnswerStay {
					cmdData.UxBlocks.PrintInfoText("VPN is still connected")
					return nil
				}
				if err := disconnectVpn(ctx, uxBlocks, dnsSetup, checkInstallation); err != nil {
					return err
				}
			}

			privateKey, err := getOrCreatePrivateVpnKey(project.Id, cmdData)
			if err != nil {
				return err
			}

			publicKey := privateKey.PublicKey()

			vpnSettings, err := postProjectVpn(ctx, cmdData, project.Id, publicKey)
			if err != nil {
				return err
			}

			filePath, fileMode, err := constants.WgConfigFilePath()
			if err != nil {
				return err
			}

			f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, fileMode)
			if err != nil {
				return err
			}
			defer f.Close()

			if err := wg.GenerateConfig(f, privateKey, vpnSettings, cmdData.Params.GetInt(vpnFlagMtu), dnsSetup); err != nil {
				return err
			}

			uxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnConfigSaved), filePath))

			if err := saveVpnKey(cmdData, project, privateKey); err != nil {
				return err
			}

			if err := wgQuickUp(ctx, filePath, checkInstallation, dnsSetup); err != nil {
				return err
			}

			if vpnTest && dnsSetup {
				// wait for the vpn to be up
				if isVpnUp(ctx, uxBlocks, func(ctx context.Context) error { return nettools.Ping(ctx, vpnCheckAddress) }) {
					uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnUp)))
				} else {
					uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPingFailed)))
				}
			}

			return nil
		})
}

// The answers of askAboutActiveVpn, by their place in the dialog. NO and YES keep their places, so the keys that people press by habit do the same as before.
const (
	vpnAnswerStay = iota
	vpnAnswerDisconnect
)

// askAboutActiveVpn asks what to do with the connected zerops VPN before the project is connected.
func (h vpnHost) askAboutActiveVpn(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project) (int, error) {
	active := h.zeropsVpnNamed(ctx, cmdData)
	activeName := active.projectName()

	question := i18n.T(i18n.VpnActivePrompt, activeName, project.Name.Native())
	noTerminal := i18n.T(i18n.VpnActiveNoTerminal, activeName)
	if active.ProjectId == project.Id {
		question = i18n.T(i18n.VpnActiveSamePrompt, activeName)
		noTerminal = i18n.T(i18n.VpnActiveSameNoTerminal, activeName)
	}
	if !terminal.IsTerminal() {
		return vpnAnswerStay, errors.New(noTerminal)
	}
	return uxHelpers.ChoicePrompt(ctx, question, []string{"NO", "YES"})
}
