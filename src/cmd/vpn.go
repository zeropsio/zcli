package cmd

import (
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/i18n"
)

func vpnCmd(h vpnHost) *cmdBuilder.Cmd {
	return cmdBuilder.NewCmd().
		Use("vpn").
		Short(i18n.T(i18n.CmdDescVpn)).
		HelpFlag(i18n.T(i18n.CmdHelpVpn)).
		AddChildrenCmd(vpnUpCmd(h)).
		AddChildrenCmd(vpnDownCmd(h)).
		AddChildrenCmd(vpnStatusCmd(h)).
		AddChildrenCmd(vpnConfigCmd()).
		AddChildrenCmd(vpnClearCmd(h)).
		AddChildrenCmd(vpnKeyCmd())
}
