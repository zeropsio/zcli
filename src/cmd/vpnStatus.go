package cmd

import (
	"cmp"
	"context"
	"time"

	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/entity/repository"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock/models/table"
)

func vpnStatusCmd() *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("status").
		Short(i18n.T(i18n.CmdDescVpnStatus)).
		HelpFlag(i18n.T(i18n.CmdHelpVpnStatus)).
		LoggedUserRunFunc(func(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) error {
			vpns, err := connectedVpns(cmdData.VpnKeys)
			if err != nil {
				return err
			}
			if len(vpns) == 0 {
				cmdData.UxBlocks.PrintInfoText(i18n.T(i18n.VpnNoneConnected))
				return nil
			}

			header, body := vpnTableRows(ctx, cmdData, vpns)
			for i, row := range body.Rows() {
				row.AddStringCell(vpnStatus(ctx, vpns[i]))
			}
			cmdData.Stdout.Println(table.Render(body, table.WithHeader(header.AddStringCell("status"))))
			return nil
		})
}

// vpnTableRows shows the same names as the project list. If the API does not answer in time, the config still tells most of them.
func vpnTableRows(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, vpns []connectedVpn) (*table.Row, *table.Body) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	projects, _ := repository.GetAllProjects(ctx, cmdData.RestApiClient)
	body := table.NewBody()
	for _, vpn := range vpns {
		project, _ := gn.FindFirst(projects, func(project entity.Project) bool { return project.Id == vpn.project.Id })
		services := ""
		if vpn.project.Domain != "" {
			services = "<service>." + vpn.project.Domain
		}
		body.AddStringsRow(
			cmp.Or(vpn.project.Id.Native(), i18n.T(i18n.VpnStatusUnknown)),
			cmp.Or(project.Name.Native(), vpn.project.Name),
			project.OrgName.Native(),
			services,
		)
	}
	return table.NewRowFromStrings("id", "name", "org name", "services"), body
}

func vpnStatus(ctx context.Context, vpn connectedVpn) string {
	switch {
	case vpn.project.Domain == "" && !vpn.project.DnsServer.IsValid():
		return i18n.T(i18n.VpnStatusUnknown)
	case vpnAnswers(ctx, vpn):
		return i18n.T(i18n.VpnStatusConnected)
	default:
		return i18n.T(i18n.VpnStatusNoAnswer)
	}
}
