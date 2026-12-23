package cmd

import (
	"context"
	"sync"
	"time"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity/repository"
	"github.com/zeropsio/zcli/src/errorsx"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/nettools"
	"github.com/zeropsio/zcli/src/uxBlock/models/table"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/types/uuid"
)

func vpnStatusCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("status").
		Short(i18n.T(i18n.CmdDescVpnStatus)).
		HelpFlag(i18n.T(i18n.CmdHelpVpnStatus)).
		Arg(vpnTunnelArgName, cmdBuilder.OptionalArg(), cmdBuilder.OptionalArgLabel(i18n.T(i18n.VpnTunnelArg))).
		// It reads this computer, so it needs no sign-in. It asks the API only for the name of a project whose key an older zcli saved.
		GuestRunFunc(func(ctx context.Context, cmdData *cmdBuilder.GuestCmdData) error {
			active := h.zeropsVpn(cmdData.CliStorage.Data().ProjectVpnKeyRegistry)
			if active.ProjectId != "" && active.ProjectName == "" {
				active.ProjectName = projectNameFromApi(ctx, cmdData, active.ProjectId)
			}
			tunnels, err := h.upTunnels()
			if err != nil {
				return err
			}
			if target, ok := cmdData.Args[vpnTunnelArgName]; ok {
				if !active.Up || (target[0] != constants.WgInterfaceName && (active.ProjectId == "" || target[0] != active.ProjectId.Native())) {
					active = zeropsVpn{}
				}
				t, found := findTunnel(tunnels, target[0])
				tunnels = tunnels[:0]
				if found {
					tunnels = append(tunnels, t)
				}
			}

			// After vpn up --skip-dns-setup the zerops VPN has no names, and its config names no DNS server to ask instead.
			activeNames := true
			if c, ok := h.zeropsVpnConfig(); ok && !c.DnsServer.IsValid() {
				activeNames = false
			}
			rows := h.statusRows(ctx, active, activeNames, tunnels)
			if len(rows) == 0 {
				if target, ok := cmdData.Args[vpnTunnelArgName]; ok {
					return errors.New(i18n.T(i18n.VpnTunnelNotFound, target[0]))
				}
				cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnNoneConnected)))
				return nil
			}
			body := table.NewBody()
			allWork := true
			for _, row := range rows {
				body.AddStringsRow(row.vpn, row.project, row.status)
				allWork = allWork && row.works
			}
			cmdData.Stdout.Println(table.Render(body, table.WithHeader(table.NewRowFromStrings("vpn", "project", "status"))))

			if active.Up && activeNames {
				cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnStatusShortNames, active.projectName())))
				if active.Domain != "" {
					cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnStatusLongNames, active.projectName(), active.projectName(), "<service>."+active.Domain)))
				}
			}
			for _, t := range tunnels {
				switch {
				case t.ProjectId == "":
					cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelForeignConfig, t.Name, t.Name)))
				case t.DnsSetup:
					cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnTunnelServices, t.ProjectName), "<service>."+t.Domain))
				default:
					cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnTunnelDnsServer, t.ProjectName), t.DnsServer.String()))
				}
			}
			// A script reads from the exit code whether every VPN of the project works.
			if _, ok := cmdData.Args[vpnTunnelArgName]; ok && !allWork {
				return errorsx.NewExitError(1)
			}
			return nil
		})
}

type statusRow struct {
	vpn, project, status string
	works                bool
}

// statusRows checks every VPN at once. A row says what was checked, and a VPN that cannot be checked does not count as working.
func (h vpnHost) statusRows(ctx context.Context, active zeropsVpn, activeNames bool, tunnels []wg.Tunnel) []statusRow {
	var rows []statusRow
	var activeErr error
	var wait sync.WaitGroup
	if active.Up && activeNames {
		wait.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			activeErr = nettools.Ping(ctx, vpnCheckAddress)
		})
	}
	works := h.worksAll(ctx, tunnels)
	wait.Wait()

	if active.Up {
		row := statusRow{vpn: constants.WgInterfaceName, project: active.ProjectName, status: i18n.T(i18n.VpnStatusWorks), works: activeErr == nil}
		if active.ProjectName == "" {
			row.project = active.ProjectId.Native()
		}
		switch {
		case !activeNames:
			row.status, row.works = i18n.T(i18n.VpnStatusNotChecked), false
		case activeErr != nil:
			row.status = i18n.T(i18n.VpnStatusDoesNotAnswer)
		}
		rows = append(rows, row)
	}
	for i, t := range tunnels {
		row := statusRow{vpn: t.Name, project: t.ProjectName, status: i18n.T(i18n.VpnStatusWorks), works: works[i] == nil}
		switch {
		case t.ProjectId == "":
			row.status, row.works = i18n.T(i18n.VpnStatusNotChecked), false
		case errors.Is(works[i], errNoNames):
			row.status = i18n.T(i18n.VpnStatusNoNames)
		case works[i] != nil:
			row.status = i18n.T(i18n.VpnStatusDoesNotAnswer)
		}
		rows = append(rows, row)
	}
	return rows
}

// projectNameFromApi asks for the name of a project if a login is stored. Without an answer in 2 seconds, the name stays empty.
func projectNameFromApi(ctx context.Context, cmdData *cmdBuilder.GuestCmdData, projectId uuid.ProjectId) string {
	data := cmdData.CliStorage.Data()
	if data.Token == "" && data.LoginSession.RefreshToken == "" && cmdBuilder.EnvToken() == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	restApiClient, _ := cmdBuilder.NewRestApiClient(data, cmdData.CliStorage)
	project, err := repository.GetProjectById(ctx, restApiClient, projectId)
	if err != nil {
		return ""
	}
	return project.Name.Native()
}
