package cmd

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/pkg/errors"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/entity/repository"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/flagParams"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/nettools"
	"github.com/zeropsio/zcli/src/terminal"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/models/prompt"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/uxHelpers"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/dto/input/body"
	"github.com/zeropsio/zerops-go/dto/input/path"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
)

const vpnCheckAddress = "logger.core.zerops"

const (
	vpnFlagMtu                   = "mtu"
	vpnFlagAutoDisconnect        = "auto-disconnect"
	vpnFlagMulti                 = "multi"
	vpnFlagAll                   = "all"
	vpnFlagSkipDnsSetup          = "skip-dns-setup"
	vpnFlagSkipVpnTest           = "skip-vpn-test"
	vpnFlagSkipCheckInstallation = "skip-check-installation"
	vpnFlagSkipConnect           = "skip-connect"
	vpnFlagOutput                = "output"
)

func vpnUpCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("up").
		Short(i18n.T(i18n.CmdDescVpnUp)).
		ScopeLevel(cmdBuilder.ScopeProject()).
		Arg(cmdBuilder.ProjectArgName, cmdBuilder.OptionalArg()).
		IntFlag(vpnFlagMtu, 1420, i18n.T(i18n.VpnMtuFlag)).
		BoolFlag(vpnFlagAutoDisconnect, false, i18n.T(i18n.VpnAutoDisconnectFlag)).
		BoolFlag(vpnFlagMulti, false, i18n.T(i18n.VpnMultiFlag)).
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

			if typedFlag(cmdData.Params, vpnFlagMulti) {
				if typedFlag(cmdData.Params, vpnFlagAutoDisconnect) {
					return errors.New(i18n.T(i18n.VpnMultiAndAutoDisconnect))
				}
				return connectMultiVpn(ctx, cmdData, project)
			}

			vpns, err := connectedVpns(cmdData.VpnKeys)
			if err != nil {
				return err
			}
			if active, connected := findVpn(vpns, constants.WgInterfaceName); connected {
				answer := vpnReplace
				if !cmdData.Params.GetBool(vpnFlagAutoDisconnect) {
					answer, err = askAboutActiveVpn(ctx, cmdData, active, project)
					if err != nil {
						return err
					}
				}
				switch answer {
				case vpnConnectBoth:
					return connectMultiVpn(ctx, cmdData, project)
				case vpnReplace:
					if err := disconnectVpn(ctx, uxBlocks, active, dnsSetup, checkInstallation); err != nil {
						return err
					}
				default:
					cmdData.UxBlocks.PrintInfoText("VPN is still connected")
					return nil
				}
			}

			privateKey, err := getOrCreatePrivateVpnKey(project, cmdData)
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

			_, err = cmdData.CliStorage.Update(func(data cliStorage.Data) cliStorage.Data {
				if data.ProjectVpnKeyRegistry == nil {
					data.ProjectVpnKeyRegistry = make(map[uuid.ProjectId]entity.VpnKey)
				}
				data.ProjectVpnKeyRegistry[project.Id] = entity.VpnKey{
					ProjectId: project.Id,
					Key:       privateKey.String(),
					CreatedAt: time.Now(),
				}

				return data
			})
			if err != nil {
				return err
			}

			if err := checkVpnNetwork(ctx, cmdData, vpns, constants.WgInterfaceName, project, vpnSettings); err != nil {
				return err
			}

			if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
				return err
			}

			c := wg.UpCmd(ctx, filePath)
			_, err = cmdRunner.Run(c)
			if err != nil {
				return wg.ExplainWgQuickError(err)
			}

			if vpnTest && dnsSetup {
				// wait for the vpn to be up
				if waitForVpn(ctx, uxBlocks, 6, pingVpn) == nil {
					uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnUp)))
				} else {
					uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPingFailed)))
				}
			}

			return nil
		})
}

// typedFlag ignores .zcli.yml and environment variables. From there, --multi and --all would change what the VPN commands in existing scripts do.
func typedFlag(params flagParams.ParamsReader, name string) bool {
	return params.OnCommandLine(name) && params.GetBool(name)
}

const (
	vpnKeep = iota
	vpnReplace
	vpnConnectBoth
)

// askAboutActiveVpn returns the place of the answer in the dialog.
func askAboutActiveVpn(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, active connectedVpn, project entity.Project) (int, error) {
	activeName := vpnProjectName(ctx, cmdData, active)
	question, answers := i18n.T(i18n.VpnSwitchPrompt, activeName, project.Name, project.Id), []string{vpnKeep: "NO", vpnReplace: "YES", vpnConnectBoth: "CONNECT BOTH"}
	noTerminal := i18n.T(i18n.VpnActiveNoTerminal, activeName, project.Name, project.Id)
	if active.project.Id == project.Id {
		question, answers = i18n.T(i18n.VpnDisconnectionPrompt), answers[:vpnConnectBoth]
		noTerminal = i18n.T(i18n.VpnActiveSameNoTerminal, activeName)
	}
	if !terminal.IsTerminal() {
		return vpnKeep, errors.New(noTerminal)
	}
	return uxBlock.Run(prompt.NewRoot(ctx, question, answers), prompt.GetChoiceCursor)
}

// vpnProjectName returns the name with the ID, because projects of different organizations can have the same name.
func vpnProjectName(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, vpn connectedVpn) string {
	if vpn.project.Id == "" {
		return i18n.T(i18n.VpnUnknownProjectName)
	}
	name := vpn.project.Name
	if name == "" {
		ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		defer cancel()
		if project, err := repository.GetProjectById(ctx, cmdData.RestApiClient, vpn.project.Id); err == nil {
			name = project.Name.Native()
		}
	}
	return strings.TrimSpace(name + " [" + vpn.project.Id.Native() + "]")
}

func pingVpn(ctx context.Context) error {
	return nettools.Ping(ctx, vpnCheckAddress)
}

func waitForVpn(ctx context.Context, uxBlocks *uxBlock.Blocks, attempts int, check func(ctx context.Context) error) error {
	p := []uxHelpers.Process{
		{
			F: func(ctx context.Context, _ *uxHelpers.Process) (err error) {
				for i := 0; i < attempts; i++ {
					err = check(ctx)
					if err == nil {
						return nil
					}

					time.Sleep(time.Millisecond * 500)
				}
				return err
			},
			RunningMessage: i18n.T(i18n.VpnCheckingConnection),
		},
	}

	return uxHelpers.ProcessCheckWithSpinner(ctx, uxBlocks, p)
}

// postProjectVpn registers the key and returns the VPN setup. The API asks for sudo mode only for a new key.
func postProjectVpn(
	ctx context.Context,
	cmdData *cmdBuilder.LoggedUserCmdData,
	projectId uuid.ProjectId,
	publicKey wgtypes.Key,
) (output.ProjectVpnItem, error) {
	var vpnSettings output.ProjectVpnItem
	err := cmdData.WithSudo(ctx, func() error {
		response, err := cmdData.RestApiClient.PostProjectVpn(
			ctx,
			path.ProjectId{Id: projectId},
			body.PostProjectVpn{PublicKey: types.String(publicKey.String())},
		)
		if err != nil {
			return err
		}
		vpnSettings, err = response.Output()
		return err
	})
	return vpnSettings, err
}

func getOrCreatePrivateVpnKey(project entity.Project, cmdData *cmdBuilder.LoggedUserCmdData) (wgtypes.Key, error) {
	projectId := project.Id

	if vpnKey, exists := cmdData.VpnKeys[projectId]; exists {
		wgKey, err := wgtypes.ParseKey(vpnKey.Key)
		if err == nil {
			return wgKey, nil
		}

		cmdData.UxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPrivateKeyCorrupted)))
	}

	vpnKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return wgtypes.Key{}, err
	}

	cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnPrivateKeyCreated)))

	return vpnKey, nil
}
