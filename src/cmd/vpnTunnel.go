package cmd

import (
	"context"
	stderrors "errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"

	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/dto/output"
)

const (
	vpnFlagMulti     = "multi"
	vpnTunnelArgName = "tunnel"
)

// configDir finds the directory of the tunnels' config files. Without such a directory and without an interface of a tunnel, this computer has no tunnels.
// A tunnel that another user started has only its interface, and wg-quick needs a directory for the empty file that takes it down.
func (h vpnHost) configDir(names []string) (string, bool) {
	if dir, ok := constants.ExistingWgConfigDir(); ok {
		return dir, true
	}
	if !slices.ContainsFunc(names, wg.IsTunnelName) {
		return "", false
	}
	dir, err := constants.WgConfigDir()
	return dir, err == nil
}

func (h vpnHost) tunnelsIn(dir string) ([]wg.Tunnel, error) {
	names, err := h.interfaceNames()
	if err != nil {
		return nil, err
	}
	addrs, err := h.interfaceAddrs()
	if err != nil {
		return nil, err
	}
	return wg.Tunnels(dir, names, addrs)
}

// upTunnels lists the tunnels that are up. Without an interface of a tunnel, it does not look into the config directory at all.
func (h vpnHost) upTunnels() ([]wg.Tunnel, error) {
	names, err := h.interfaceNames()
	if err != nil || !slices.ContainsFunc(names, wg.IsTunnelName) {
		return nil, err
	}
	dir, ok := h.configDir(names)
	if !ok {
		return nil, nil
	}
	tunnels, err := h.tunnelsIn(dir)
	return slices.DeleteFunc(tunnels, func(t wg.Tunnel) bool { return !t.Up }), err
}

// lockTunnels lists the tunnels and keeps other zcli processes from changing them until unlock. Without tunnels, nothing is locked.
func (h vpnHost) lockTunnels(ctx context.Context, uxBlocks uxBlock.UxBlocks) (tunnels []wg.Tunnel, unlock func(), err error) {
	names, err := h.interfaceNames()
	if err != nil {
		return nil, nil, err
	}
	dir, ok := h.configDir(names)
	if !ok {
		return nil, func() {}, nil
	}
	// A computer with only the zerops VPN gets no lock file.
	if files, _ := filepath.Glob(filepath.Join(dir, constants.WgInterfaceName+"-*.conf")); len(files) == 0 && !slices.ContainsFunc(names, wg.IsTunnelName) {
		return nil, func() {}, nil
	}
	return h.lockTunnelsIn(ctx, uxBlocks, dir)
}

func (h vpnHost) lockTunnelsIn(ctx context.Context, uxBlocks uxBlock.UxBlocks, dir string) (tunnels []wg.Tunnel, unlock func(), err error) {
	unlock, err = wg.LockTunnels(ctx, dir, func() {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelWaiting)))
	})
	if err != nil {
		return nil, nil, err
	}
	tunnels, err = h.tunnelsIn(dir)
	if err != nil {
		unlock()
	}
	return tunnels, unlock, err
}

// findTunnel finds a tunnel by its name or by the ID of its project.
func findTunnel(tunnels []wg.Tunnel, target string) (wg.Tunnel, bool) {
	i := slices.IndexFunc(tunnels, func(t wg.Tunnel) bool {
		return t.Name == target || t.Name == wg.TunnelName(target)
	})
	if i < 0 {
		return wg.Tunnel{}, false
	}
	return tunnels[i], true
}

// tunnelLabel names a tunnel in a sentence: VPN of blog. If the project is unknown, it uses the name of the interface.
func tunnelLabel(t wg.Tunnel) string {
	if t.ProjectName == "" {
		return i18n.T(i18n.VpnNamed, t.Name)
	}
	return i18n.T(i18n.VpnOfProject, t.ProjectName)
}

// tunnelList names tunnels in a list, each by the name that vpn down accepts and its project.
func tunnelList(tunnels []wg.Tunnel) string {
	names := make([]string, 0, len(tunnels))
	for _, t := range tunnels {
		if t.ProjectName == "" {
			names = append(names, t.Name)
			continue
		}
		names = append(names, t.Name+" ("+t.ProjectName+")")
	}
	return strings.Join(names, ", ")
}

// errNoNames says that the project's DNS server answers, but the system does not find the project's names.
var errNoNames = errors.New("the system does not find the names of the project")

// works checks what a program needs. The answer of the project's DNS server proves the tunnel, because only the tunnel has a route to that server.
// If the server answers and the system does not find the name, the error is errNoNames. Without DNS setup, the system does not know the names.
func (h vpnHost) works(ctx context.Context, t wg.Tunnel) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	host := "core." + t.Domain
	if err := h.askDnsServer(ctx, netip.AddrPortFrom(t.DnsServer, 53), host); err != nil || !t.DnsSetup {
		return err
	}
	if err := h.lookupHost(ctx, host); err != nil {
		return errors.Wrap(errNoNames, err.Error())
	}
	return nil
}

// tunnelUp connects the project next to all other VPNs of this computer.
func (h vpnHost) tunnelUp(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project) error {
	uxBlocks := cmdData.UxBlocks
	dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)
	checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)
	mtu := cmdData.Params.GetInt(vpnFlagMtu)

	if !wg.TunnelsSupported {
		return errors.New(i18n.T(i18n.VpnMultiNotSupported))
	}
	// A new key needs an approval in the browser, so first make sure that this computer can use it.
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}
	if err := wg.CheckIpv6(); err != nil {
		return err
	}
	dir, err := constants.WgConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tunnels, unlock, err := h.lockTunnelsIn(ctx, uxBlocks, dir)
	if err != nil {
		return err
	}
	defer unlock()

	known, _ := findTunnel(tunnels, project.Id.Native())
	if known.Up && known.ProjectId == "" {
		return h.foreignTunnelUp(ctx, cmdData, project, known)
	}
	knownWorks := known.Up && h.works(ctx, known) == nil
	if knownWorks && known.DnsSetup == dnsSetup && known.Mtu == mtu {
		h.printConnected(ctx, cmdData, known, i18n.T(i18n.VpnTunnelAlreadyConnected, tunnelLabel(known)))
		return nil
	}

	privateKey := known.PrivateKey
	if known.ProjectId == "" {
		if privateKey, err = createPrivateVpnKey(uxBlocks); err != nil {
			return err
		}
	}
	vpnSettings, err := postProjectVpn(ctx, cmdData, project.Id, privateKey.PublicKey())
	if err != nil {
		return err
	}
	tunnel, err := wg.NewTunnel(dir, project, privateKey, vpnSettings, dnsSetup, mtu)
	if err != nil {
		return err
	}
	// A new key is saved as soon as Zerops holds it, so that the next vpn up needs no new approval.
	// The file of a running tunnel is replaced only after the tunnel is down, because wg-quick down reads the file to know what to remove.
	if !known.Up {
		if err := h.saveTunnel(uxBlocks, tunnel, vpnSettings); err != nil {
			return err
		}
	}

	if known.Up {
		if knownWorks {
			uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelNewSettings, tunnelLabel(known))))
		} else {
			uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelReplacing, tunnelLabel(known))))
		}
		if err := tunnelWgQuickDown(ctx, known); err != nil {
			return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(known), err))
		}
		if err := h.saveTunnel(uxBlocks, tunnel, vpnSettings); err != nil {
			return err
		}
	}
	if err := cleanUpDeadTunnel(ctx, known); err != nil {
		return err
	}

	addrs, _ := h.interfaceAddrs()
	reconnect := hasAddressIn(addrs, string(vpnSettings.Peer.Ipv6.Network.Network))
	if _, err := cmdRunner.Run(wg.UpCmd(ctx, tunnel.Path())); err != nil {
		return err
	}
	if reconnect {
		uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelReconnect, project.Name.Native())))
	}

	if cmdData.Params.GetBool(vpnFlagSkipVpnTest) {
		h.printConnected(ctx, cmdData, tunnel, i18n.T(i18n.VpnTunnelNotChecked, tunnelLabel(tunnel)))
		return nil
	}
	var worksErr error
	isVpnUp(ctx, uxBlocks, func(ctx context.Context) error {
		worksErr = h.works(ctx, tunnel)
		return worksErr
	})
	if worksErr != nil {
		uxBlocks.PrintWarning(styles.WarningLine(h.whyNotWorking(tunnel, vpnSettings, worksErr)))
		return nil
	}
	h.printConnected(ctx, cmdData, tunnel, i18n.T(i18n.VpnUp))
	return nil
}

func (h vpnHost) saveTunnel(uxBlocks uxBlock.UxBlocks, t wg.Tunnel, vpnSettings output.ProjectVpnItem) error {
	if err := t.Save(vpnSettings); err != nil {
		return err
	}
	uxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnConfigSaved), t.Path()))
	return nil
}

// foreignTunnelUp answers for a tunnel that another user or sudo started, because its config with the key is in another directory.
// zcli makes no key and writes no file for it, and asks the system for the project's long name.
func (h vpnHost) foreignTunnelUp(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project, t wg.Tunnel) error {
	t.ProjectName = project.Name.Native()
	domain, err := wg.TunnelDomain(project.PublicZone.Native())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := h.lookupHost(ctx, "core."+domain); err != nil {
		return errors.New(i18n.T(i18n.VpnTunnelForeignConfig, t.Name, t.Name))
	}
	cmdData.UxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnTunnelAlreadyConnected, tunnelLabel(t))))
	cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelForeignConnected, tunnelLabel(t))))
	return nil
}

// whyNotWorking names the half of works that failed. Trying again cures neither of them.
func (h vpnHost) whyNotWorking(t wg.Tunnel, vpnSettings output.ProjectVpnItem, err error) string {
	if !errors.Is(err, errNoNames) {
		return i18n.T(i18n.VpnTunnelDoesNotAnswer, tunnelLabel(t), vpnSettings.Project.Ipv4.SharedEndpoint)
	}
	switch h.resolverProblem(t.Name) {
	case wg.ResolverNotAsked:
		return i18n.T(i18n.VpnTunnelResolverNotAsked)
	case wg.ResolverNotRunning:
		return i18n.T(i18n.VpnTunnelResolverNotRunning, t.DnsServer)
	case wg.ResolverDnssec:
		return i18n.T(i18n.VpnTunnelDnssec, tunnelLabel(t), t.Name)
	case wg.ResolverDnsOverTls:
		return i18n.T(i18n.VpnTunnelDnsOverTls, tunnelLabel(t), t.Name)
	case wg.ResolverUnknown:
	}
	return i18n.T(i18n.VpnTunnelNoNames, "core."+t.Domain, t.DnsServer)
}

// printConnected says how the services of the tunnel's project are named, and which names do not lead there.
func (h vpnHost) printConnected(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, t wg.Tunnel, status string) {
	cmdData.UxBlocks.PrintInfo(styles.SuccessLine(status))
	if !t.DnsSetup {
		cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnTunnelDnsServer, t.ProjectName), t.DnsServer.String()))
		return
	}
	cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.VpnTunnelServices, t.ProjectName), "<service>."+t.Domain))
	if active := h.zeropsVpnNamed(ctx, cmdData); active.Up {
		cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelShortNames, active.projectName(), t.ProjectName)))
	} else {
		cmdData.UxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelNoShortNames, t.ProjectName)))
	}
}

func disconnectTunnel(ctx context.Context, uxBlocks uxBlock.UxBlocks, t wg.Tunnel, checkInstallation bool) error {
	if !t.Up {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelNotConnected, tunnelLabel(t))))
		return cleanUpDeadTunnel(ctx, t)
	}
	if err := wg.CheckWgInstallation(checkInstallation, false); err != nil {
		return err
	}
	if err := tunnelWgQuickDown(ctx, t); err != nil {
		return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(t), err))
	}
	uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnTunnelDown, tunnelLabel(t))))
	// Without a config file, wg-quick got an empty one, which zcli removes again. The config of another user stays.
	// An empty config runs no PostDown, so the DNS entry of the tunnel goes with CleanupCmd. Its failure leaves only an entry without a server.
	if info, err := os.Stat(t.Path()); t.ProjectId == "" && err == nil && info.Size() == 0 {
		if cleanup := wg.CleanupCmd(ctx, t.Name); wg.EmptyDownLeavesDns && cleanup != nil {
			_, _ = cmdRunner.Run(cleanup)
		}
		return t.Forget()
	}
	return nil
}

// tunnelWgQuickDown takes a tunnel down with its own config file, or with an empty one if the file is in another user's directory.
func tunnelWgQuickDown(ctx context.Context, t wg.Tunnel) error {
	if err := ensureConfigFile(t.Path()); err != nil {
		return err
	}
	_, err := cmdRunner.Run(wg.DownCmd(ctx, t.Path(), t.Name))
	return err
}

// cleanUpDeadTunnel removes what a dead tunnel left. A restart leaves nothing to remove.
func cleanUpDeadTunnel(ctx context.Context, t wg.Tunnel) error {
	cleanup := wg.CleanupCmd(ctx, t.Name)
	if !t.Dead || cleanup == nil {
		return nil
	}
	if _, err := cmdRunner.Run(cleanup); err != nil {
		return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(t), err))
	}
	return nil
}

// disconnectTarget disconnects what the target names: a VPN by its name, or every VPN of a project by the project's ID.
func (h vpnHost) disconnectTarget(ctx context.Context, cmdData *cmdBuilder.GuestCmdData, target string, dnsSetup, checkInstallation bool) error {
	tunnels, unlock, err := h.lockTunnels(ctx, cmdData.UxBlocks)
	if err != nil {
		return err
	}
	defer unlock()

	found := false
	var errs []error
	active := h.zeropsVpn(cmdData.CliStorage.Data().ProjectVpnKeyRegistry)
	if active.Up && (target == constants.WgInterfaceName || (active.ProjectId != "" && target == active.ProjectId.Native())) {
		found = true
		errs = append(errs, disconnectVpn(ctx, cmdData.UxBlocks, dnsSetup, checkInstallation))
	}
	if t, ok := findTunnel(tunnels, target); ok {
		found = true
		errs = append(errs, disconnectTunnel(ctx, cmdData.UxBlocks, t, checkInstallation))
	}
	if !found {
		return errors.New(i18n.T(i18n.VpnTunnelNotFound, target))
	}
	return stderrors.Join(errs...)
}

// disconnectAll disconnects the tunnels, also those that another user started, and the zerops VPN.
func (h vpnHost) disconnectAll(ctx context.Context, uxBlocks uxBlock.UxBlocks, dnsSetup, checkInstallation bool) error {
	tunnels, unlock, err := h.lockTunnels(ctx, uxBlocks)
	if err != nil {
		return err
	}
	defer unlock()
	tunnels = slices.DeleteFunc(tunnels, func(t wg.Tunnel) bool { return !t.Up && !t.Dead })
	zeropsUp, err := h.zeropsUp()
	if err != nil {
		return err
	}
	if !zeropsUp && len(tunnels) == 0 {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnNoneConnected)))
		return nil
	}
	tunnelsErr := eachTunnel(tunnels, func(t wg.Tunnel) error { return disconnectTunnel(ctx, uxBlocks, t, checkInstallation) })
	if zeropsUp {
		err = disconnectVpn(ctx, uxBlocks, dnsSetup, checkInstallation)
	}
	return stderrors.Join(tunnelsErr, err)
}

// eachTunnel goes on after an error, so one tunnel that stays up does not keep the others up.
func eachTunnel(tunnels []wg.Tunnel, do func(t wg.Tunnel) error) error {
	var errs []error
	for _, t := range tunnels {
		errs = append(errs, do(t))
	}
	return stderrors.Join(errs...)
}

func hasAddressIn(addrs []netip.Addr, network string) bool {
	prefix, err := netip.ParsePrefix(network)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addrs, prefix.Contains)
}
