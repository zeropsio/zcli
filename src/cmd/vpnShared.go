package cmd

import (
	"slices"

	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/wg"
)

// vpnHost is what the VPN commands ask this computer directly, not through a program in PATH.
// Tests pass their own, so that no test sees a VPN of the computer that runs it.
type vpnHost struct {
	interfaceNames func() ([]string, error)
}

func newVpnHost() vpnHost {
	return vpnHost{
		interfaceNames: wg.InterfaceNames,
	}
}

// zeropsUp reports whether the zerops VPN is up. It is the one that zcli vpn up connects.
func (h vpnHost) zeropsUp() (bool, error) {
	names, err := h.interfaceNames()
	return slices.Contains(names, constants.WgInterfaceName), err
}
