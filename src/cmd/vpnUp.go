package cmd

import (
	"context"
	"os"
	"slices"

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
		BoolFlag(vpnFlagMulti, false, i18n.T(i18n.VpnMultiFlag)).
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

			root := h.newRoot()
			// Only a typed --multi counts. From a config file it would give scripts the short names of another project.
			if cmdData.Params.OnCommandLine(vpnFlagMulti) && cmdData.Params.GetBool(vpnFlagMulti) {
				if cmdData.Params.OnCommandLine(vpnFlagAutoDisconnect) && cmdData.Params.GetBool(vpnFlagAutoDisconnect) {
					return errors.New(i18n.T(i18n.VpnMultiAndAutoDisconnect))
				}
				return h.tunnelUp(ctx, cmdData, root, project)
			}

			vpnActive, err := h.zeropsUp()
			if err != nil {
				return err
			}
			zeropsGoesDown := false
			if vpnActive {
				answer := vpnAnswerDisconnect
				if !cmdData.Params.GetBool(vpnFlagAutoDisconnect) {
					if answer, err = h.askAboutActiveVpn(ctx, cmdData, project); err != nil {
						return err
					}
				}
				switch answer {
				case vpnAnswerConnectBoth:
					return h.tunnelUp(ctx, cmdData, root, project)
				case vpnAnswerDisconnect:
					if err := disconnectVpn(ctx, root, uxBlocks, dnsSetup, checkInstallation); err != nil {
						return err
					}
					zeropsGoesDown = root.batch
				default:
					cmdData.UxBlocks.PrintInfoText("VPN is still connected")
					return nil
				}
			}

			_, hadKey := cmdData.VpnKeys[project.Id]
			privateKey, err := getOrCreatePrivateVpnKey(project.Id, cmdData)
			if err != nil {
				return err
			}

			publicKey := privateKey.PublicKey()

			vpnSettings, err := postProjectVpn(ctx, cmdData, project.Id, publicKey)
			if err != nil {
				return err
			}

			// Only the tunnels of other projects can share the network or addresses. Without tunnels, nothing is checked,
			// so a zerops VPN that Windows still takes down in the background never counts.
			var others []otherVpn
			if tunnels, _ := h.upTunnels(); len(tunnels) > 0 {
				others = h.otherVpns(cmdData.VpnKeys, tunnels, project.Id)
			}
			// In a batch, the zerops VPN that this command disconnects is still up here. Without a batch it is down already, and a VPN up now is somebody else's.
			others = slices.DeleteFunc(others, func(v otherVpn) bool { return zeropsGoesDown && v.name == constants.WgInterfaceName })
			if err := checkNetwork(ctx, cmdData, project, vpnSettings, others, publicKey, !hadKey); err != nil {
				return err
			}

			filePath, fileMode, err := constants.WgConfigFilePath()
			if err != nil {
				return err
			}

			undo := func() {}
			if root.batch && vpnActive {
				undo = undoOnFailure(filePath)
			}
			f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, fileMode)
			if err != nil {
				return err
			}
			defer f.Close()

			if err := wg.GenerateConfig(f, privateKey, vpnSettings, cmdData.Params.GetInt(vpnFlagMtu), dnsSetup); err != nil {
				undo()
				return err
			}

			uxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnConfigSaved), filePath))

			if err := saveVpnKey(cmdData, project, privateKey); err != nil {
				undo()
				return err
			}

			if err := wgQuickUp(ctx, root, filePath, checkInstallation, dnsSetup); err != nil {
				undo()
				return err
			}
			if err := root.run(ctx); err != nil {
				undo()
				return err
			}
			if len(others) > 0 {
				h.warnAboutSharedAddressesOf(ctx, uxBlocks, project, vpnSettings, others)
			}

			if vpnTest && dnsSetup {
				// wait for the vpn to be up
				if isVpnUp(ctx, uxBlocks, func(ctx context.Context) error { return nettools.Ping(ctx, vpnCheckAddress) }) {
					uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnUp)))
				} else {
					uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPingFailed)))
					// The routes of the project's tunnel are longer, so a broken tunnel also breaks the zerops VPN.
					up, _ := h.upTunnels()
					if t, ok := findTunnel(up, project.Id.Native()); ok {
						uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelTakesTraffic, tunnelLabel(t), t.Name)))
					}
				}
			}

			return nil
		})
}

// The answers of askAboutActiveVpn, by their place in the dialog. NO and YES keep their places, so the keys that people press by habit do the same as before.
const (
	vpnAnswerStay = iota
	vpnAnswerDisconnect
	vpnAnswerConnectBoth
)

// askAboutActiveVpn asks what to do with the connected zerops VPN before the project is connected.
func (h vpnHost) askAboutActiveVpn(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project) (int, error) {
	active := h.zeropsVpnNamed(ctx, cmdData)
	activeName, name := active.projectName(), project.Name.Native()

	question := i18n.T(i18n.VpnActivePrompt, activeName, name)
	answers := []string{"NO", "YES"}
	var noTerminal string
	switch {
	case active.ProjectId == project.Id:
		question = i18n.T(i18n.VpnActiveSamePrompt, activeName)
		noTerminal = i18n.T(i18n.VpnActiveSameNoTerminal, activeName)
	case h.tunnelWorks(ctx, project):
		question = i18n.T(i18n.VpnActiveNextPrompt, activeName, name, activeName, name)
		noTerminal = i18n.T(i18n.VpnActiveNextNoTerminal, name, activeName, name)
	default:
		answers = append(answers, i18n.T(i18n.VpnActiveConnectBoth))
		noTerminal = i18n.T(i18n.VpnActiveNoTerminalMulti, activeName, name)
	}

	if !terminal.IsTerminal() {
		return vpnAnswerStay, errors.New(noTerminal)
	}
	return uxHelpers.ChoicePrompt(ctx, question, answers)
}

// tunnelWorks reports whether the project's tunnel is up and works.
func (h vpnHost) tunnelWorks(ctx context.Context, project entity.Project) bool {
	up, _ := h.upTunnels()
	t, ok := findTunnel(up, project.Id.Native())
	return ok && t.ProjectId != "" && h.works(ctx, t) == nil
}
