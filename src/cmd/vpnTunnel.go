package cmd

import (
	"context"
	stderrors "errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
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
	"github.com/zeropsio/zcli/src/zeropsRestApiClient"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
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
	leftovers := h.leftovers(names)
	tunnels, err := wg.Tunnels(dir, append(slices.Clone(names), leftovers...), addrs)
	// Without an interface, a tunnel is dead, also if its config is in the directory of another user.
	for i, t := range tunnels {
		if slices.Contains(leftovers, t.Name) {
			tunnels[i].Up, tunnels[i].Dead = false, true
		}
	}
	return tunnels, err
}

// leftovers lists the tunnels that left something behind and have no interface.
func (h vpnHost) leftovers(names []string) []string {
	if h.leftoverTunnels == nil {
		return nil
	}
	return slices.DeleteFunc(h.leftoverTunnels(), func(name string) bool { return slices.Contains(names, name) })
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
	names = append(names, h.leftovers(names)...)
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

// worksAll asks every tunnel at once, so that a list of many tunnels takes as long as the slowest one.
func (h vpnHost) worksAll(ctx context.Context, tunnels []wg.Tunnel) []error {
	errs := make([]error, len(tunnels))
	var wait sync.WaitGroup
	for i, t := range tunnels {
		wait.Go(func() { errs[i] = h.works(ctx, t) })
	}
	wait.Wait()
	return errs
}

// tunnelUp connects the project next to all other VPNs of this computer.
func (h vpnHost) tunnelUp(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, root *rootCommands, project entity.Project) error {
	uxBlocks := cmdData.UxBlocks
	dnsSetup := !cmdData.Params.GetBool(vpnFlagSkipDnsSetup)
	checkInstallation := !cmdData.Params.GetBool(vpnFlagSkipCheckInstallation)
	mtu := cmdData.Params.GetInt(vpnFlagMtu)
	typedMtu := cmdData.Params.OnCommandLine(vpnFlagMtu)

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
	// Only a typed --mtu changes the MTU of a tunnel. A new one starts at the minimum of IPv6, because some networks drop packets of 1420 bytes,
	// and then the tunnel answers the check but large answers never arrive.
	if !typedMtu {
		mtu = wg.TunnelMtu
		if known.ProjectId != "" {
			mtu = known.Mtu
		}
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
	// Zerops gives the network of a deleted project to a new one. The tunnel of the deleted project then has the same DNS server.
	var staying, deleted []wg.Tunnel
	for _, other := range tunnels {
		if other.Up && other.Name != tunnel.Name && other.DnsServer == tunnel.DnsServer {
			deleted = append(deleted, other)
			continue
		}
		staying = append(staying, other)
	}
	others := h.otherVpns(cmdData.VpnKeys, staying, project.Id)
	if err := checkNetwork(ctx, cmdData, project, vpnSettings, others, privateKey.PublicKey(), known.ProjectId == ""); err != nil {
		return err
	}
	// A new key is saved as soon as Zerops holds it, so that the next vpn up needs no new approval.
	// The file of a running tunnel is replaced only after the tunnel is down, because wg-quick down reads the file to know what to remove.
	if !known.Up {
		if err := h.saveTunnel(uxBlocks, tunnel, vpnSettings); err != nil {
			return err
		}
	}
	for _, other := range deleted {
		if err := disconnectTunnel(ctx, root, uxBlocks, other, checkInstallation, nil); err != nil {
			return err
		}
	}

	// In a batch, the down runs only after the new file is written. That is safe, because Windows takes a tunnel down by its name.
	undo := func() {}
	if known.Up {
		if knownWorks {
			uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelNewSettings, tunnelLabel(known))))
		} else {
			uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelReplacing, tunnelLabel(known))))
		}
		err := tunnelWgQuickDown(ctx, root, known, func(err error) error {
			if err != nil {
				return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(known), err))
			}
			return nil
		})
		if err != nil {
			return err
		}
		if root.batch {
			undo = undoOnFailure(tunnel.Path())
		}
		if err := h.saveTunnel(uxBlocks, tunnel, vpnSettings); err != nil {
			return err
		}
	}
	if err := cleanUpDeadTunnel(ctx, root, known, nil); err != nil {
		return err
	}

	addrs, _ := h.interfaceAddrs()
	reconnect := hasAddressIn(addrs, string(vpnSettings.Peer.Ipv6.Network.Network))
	if err := root.add(wg.WithoutPasswordWait(ctx, wg.UpCmd(ctx, tunnel.Path())), func(err error) error { return err }); err != nil {
		return err
	}
	if err := root.run(ctx); err != nil {
		undo()
		return err
	}
	if reconnect {
		uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelReconnect, project.Name.Native())))
	}
	h.warnAboutCollisions(ctx, uxBlocks, tunnel, vpnSettings, others)

	if cmdData.Params.GetBool(vpnFlagSkipVpnTest) {
		h.printConnected(ctx, cmdData, tunnel, i18n.T(i18n.VpnTunnelNotChecked, tunnelLabel(tunnel)))
		return nil
	}
	var worksErr error
	isVpnUp(ctx, uxBlocks, func(ctx context.Context) error {
		worksErr = h.works(ctx, tunnel)
		return worksErr
	})
	// A program reads only the exit code, so a tunnel that does not work ends with an error. It stays up, because its addresses may still work.
	if worksErr != nil {
		return errors.New(h.whyNotWorking(tunnel, vpnSettings, worksErr))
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
	case wg.ResolverPolicyRules:
		return i18n.T(i18n.VpnTunnelPolicyRules, t.Domain, t.DnsServer)
	case wg.ResolverUnknown:
	}
	return i18n.T(i18n.VpnTunnelNoNames, "core."+t.Domain, t.DnsServer)
}

// otherVpn is a VPN of this computer that stays up while a project connects.
type otherVpn struct {
	label string
	// name is the name of the interface, which vpn down accepts.
	name        string
	projectName string
	// domain is empty if zcli does not know the long names of the project.
	domain    string
	dnsServer netip.Addr
	// networks are the IPv4 networks of the project's services.
	networks []netip.Prefix
}

// otherVpns lists the zerops VPN and the tunnels that are up, without those of the project that connects.
// A VPN without a config file in this user's directory is read from its interface.
func (h vpnHost) otherVpns(keys map[uuid.ProjectId]entity.VpnKey, tunnels []wg.Tunnel, projectId uuid.ProjectId) []otherVpn {
	var vpns []otherVpn
	if active := h.zeropsVpn(keys); active.Up && active.ProjectId != projectId {
		v := otherVpn{label: i18n.T(i18n.VpnOfProject, active.projectName()), name: constants.WgInterfaceName, projectName: active.projectName(), domain: active.Domain}
		if c, ok := h.zeropsVpnConfig(); ok {
			v.dnsServer, v.networks = c.DnsServer, c.Networks
		} else {
			v.networks = h.interfaceNetworks(constants.WgInterfaceName)
		}
		vpns = append(vpns, v)
	}
	for _, t := range tunnels {
		if !t.Up || t.Name == wg.TunnelName(projectId.Native()) {
			continue
		}
		v := otherVpn{label: tunnelLabel(t), name: t.Name, projectName: t.ProjectName, domain: t.Domain, dnsServer: t.DnsServer, networks: t.Networks()}
		if t.ProjectId == "" {
			v.networks = h.interfaceNetworks(t.Name)
		}
		vpns = append(vpns, v)
	}
	return vpns
}

// zeropsVpnConfig reads the config of the zerops VPN if this computer holds an address from it.
func (h vpnHost) zeropsVpnConfig() (wg.ZeropsVpnConfig, bool) {
	dir, ok := constants.ExistingWgConfigDir()
	if !ok {
		return wg.ZeropsVpnConfig{}, false
	}
	c, err := wg.ReadZeropsVpnConfig(filepath.Join(dir, constants.WgConfigFile))
	addrs, _ := h.interfaceAddrs()
	return c, err == nil && slices.ContainsFunc(c.Addresses, func(a netip.Addr) bool { return slices.Contains(addrs, a) })
}

// checkNetwork refuses a project whose IPv4 network another VPN of this computer reaches already, because one project would then get the traffic of the other.
// Only the answer for the key tells the network, so a key registered for this vpn up is removed again.
func checkNetwork(
	ctx context.Context,
	cmdData *cmdBuilder.LoggedUserCmdData,
	project entity.Project,
	vpnSettings output.ProjectVpnItem,
	others []otherVpn,
	publicKey wgtypes.Key,
	newKey bool,
) error {
	// A project without an IPv4 network shares none, because an invalid prefix overlaps nothing.
	network, _ := netip.ParsePrefix(string(vpnSettings.Project.Ipv4.Network.Network))
	for _, other := range others {
		if !slices.ContainsFunc(other.networks, network.Overlaps) {
			continue
		}
		if newKey {
			if err := deleteProjectVpn(ctx, cmdData.RestApiClient, project.Id, publicKey); err != nil {
				cmdData.UxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnNewKeyLeft, project.Name.Native(), err, publicKey, project.Id)))
			}
		}
		return errors.New(i18n.T(i18n.VpnTunnelSameNetwork, network.Masked(), other.label, other.name))
	}
	return nil
}

// warnAboutCollisions warns about addresses of the project that this computer reaches somewhere else over IPv4.
func (h vpnHost) warnAboutCollisions(ctx context.Context, uxBlocks uxBlock.UxBlocks, t wg.Tunnel, vpnSettings output.ProjectVpnItem, others []otherVpn) {
	network, err := netip.ParsePrefix(string(vpnSettings.Project.Ipv4.Network.Network))
	if err != nil {
		return
	}
	own, _ := netip.ParseAddr(string(vpnSettings.Peer.Ipv4.AssignedIpAddress))
	// Another network of this computer, an office or a home router, may lie in the project's network.
	gateway, err := netip.ParseAddr(string(vpnSettings.Project.Ipv4.Network.Gateway))
	if err == nil {
		if local, err := h.localAddrFor(gateway); err == nil && local != own {
			uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelOtherNetwork, local, network.Masked(), t.ProjectName)))
		}
	}
	connecting := otherVpn{projectName: t.ProjectName, domain: t.Domain, dnsServer: t.DnsServer, networks: []netip.Prefix{network.Masked()}}
	h.warnAboutSharedAddresses(ctx, uxBlocks, connecting, own, others)
}

// warnAboutSharedAddresses warns about an IPv4 address that is a service of one connected project and an address of this computer in the VPN of another.
// The address then leads to this computer. Only a name proves a service.
func (h vpnHost) warnAboutSharedAddresses(ctx context.Context, uxBlocks uxBlock.UxBlocks, connecting otherVpn, own netip.Addr, others []otherVpn) {
	inNetworks := func(v otherVpn, addr netip.Addr) bool {
		return slices.ContainsFunc(v.networks, func(n netip.Prefix) bool { return n.Contains(addr) })
	}
	addrs, _ := h.interfaceAddrs()
	for _, addr := range addrs {
		if addr != own && inNetworks(connecting, addr) {
			h.warnAboutSharedAddress(ctx, uxBlocks, addr, connecting)
		}
	}
	for _, other := range others {
		if inNetworks(other, own) {
			h.warnAboutSharedAddress(ctx, uxBlocks, own, other)
		}
	}
}

// warnAboutSharedAddressesOf warns about the addresses that the zerops VPN of the project shares with the tunnels.
func (h vpnHost) warnAboutSharedAddressesOf(ctx context.Context, uxBlocks uxBlock.UxBlocks, project entity.Project, vpnSettings output.ProjectVpnItem, others []otherVpn) {
	network, err := netip.ParsePrefix(string(vpnSettings.Project.Ipv4.Network.Network))
	if err != nil {
		return
	}
	own, _ := netip.ParseAddr(string(vpnSettings.Peer.Ipv4.AssignedIpAddress))
	dnsServer, _ := netip.ParseAddr(string(vpnSettings.Project.Ipv4.Network.Gateway))
	domain, _ := wg.TunnelDomain(project.PublicZone.Native())
	connecting := otherVpn{projectName: project.Name.Native(), domain: domain, dnsServer: dnsServer, networks: []netip.Prefix{network.Masked()}}
	h.warnAboutSharedAddresses(ctx, uxBlocks, connecting, own, others)
}

func (h vpnHost) warnAboutSharedAddress(ctx context.Context, uxBlocks uxBlock.UxBlocks, addr netip.Addr, owner otherVpn) {
	if !owner.dnsServer.IsValid() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	name, err := h.reverseName(ctx, netip.AddrPortFrom(owner.dnsServer, 53), addr)
	if err != nil || name == "" {
		return
	}
	// The DNS server answers a short name, which on this computer may lead to the project on the zerops VPN.
	name = strings.TrimSuffix(name, ".")
	if short, ok := strings.CutSuffix(name, ".zerops"); ok && owner.domain != "" {
		name = short + "." + owner.domain
	}
	uxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnTunnelAddressCollision, addr, name, owner.projectName)))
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

// disconnectTunnel takes the tunnel down and then calls then, if it is not nil.
func disconnectTunnel(ctx context.Context, root *rootCommands, uxBlocks uxBlock.UxBlocks, t wg.Tunnel, checkInstallation bool, then func() error) error {
	if then == nil {
		then = func() error { return nil }
	}
	if !t.Up {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnTunnelNotConnected, tunnelLabel(t))))
		return cleanUpDeadTunnel(ctx, root, t, then)
	}
	if err := wg.CheckWgInstallation(checkInstallation, false); err != nil {
		return err
	}
	return tunnelWgQuickDown(ctx, root, t, func(err error) error {
		if err != nil {
			return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(t), err))
		}
		uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnTunnelDown, tunnelLabel(t))))
		// Without a config file, wg-quick got an empty one, which zcli removes again. The config of another user stays.
		// An empty config runs no PostDown, so the DNS entry of the tunnel goes with CleanupCmd. Its failure leaves only an entry without a server.
		if info, err := os.Stat(t.Path()); t.ProjectId == "" && err == nil && info.Size() == 0 {
			if cleanup := wg.CleanupCmd(ctx, t.Name); wg.EmptyDownLeavesDns && cleanup != nil {
				_, _ = cmdRunner.Run(wg.WithoutPasswordWait(ctx, cleanup))
			}
			if err := t.Forget(); err != nil {
				return err
			}
		}
		return then()
	})
}

// tunnelWgQuickDown takes a tunnel down with its own config file, or with an empty one if the file is in another user's directory.
func tunnelWgQuickDown(ctx context.Context, root *rootCommands, t wg.Tunnel, done func(err error) error) error {
	if err := ensureConfigFile(t.Path()); err != nil {
		return done(err)
	}
	return root.add(wg.WithoutPasswordWait(ctx, wg.DownCmd(ctx, t.Path(), t.Name)), done)
}

// cleanUpDeadTunnel removes what a dead tunnel left and then calls then, if it is not nil. A restart leaves nothing to remove.
func cleanUpDeadTunnel(ctx context.Context, root *rootCommands, t wg.Tunnel, then func() error) error {
	if then == nil {
		then = func() error { return nil }
	}
	cleanup := wg.CleanupCmd(ctx, t.Name)
	if !t.Dead || cleanup == nil {
		return then()
	}
	return root.add(wg.WithoutPasswordWait(ctx, cleanup), func(err error) error {
		if err != nil {
			return errors.New(i18n.T(i18n.VpnTunnelDownFailed, tunnelLabel(t), err))
		}
		return then()
	})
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
	root := h.newRoot()
	active := h.zeropsVpn(cmdData.CliStorage.Data().ProjectVpnKeyRegistry)
	if active.Up && (target == constants.WgInterfaceName || (active.ProjectId != "" && target == active.ProjectId.Native())) {
		found = true
		errs = append(errs, disconnectVpn(ctx, root, cmdData.UxBlocks, dnsSetup, checkInstallation))
	}
	if t, ok := findTunnel(tunnels, target); ok {
		found = true
		errs = append(errs, disconnectTunnel(ctx, root, cmdData.UxBlocks, t, checkInstallation, nil))
	}
	if !found {
		return errors.New(i18n.T(i18n.VpnTunnelNotFound, target))
	}
	return stderrors.Join(append(errs, root.run(ctx))...)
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
	root := h.newRoot()
	tunnelsErr := eachTunnel(tunnels, func(t wg.Tunnel) error { return disconnectTunnel(ctx, root, uxBlocks, t, checkInstallation, nil) })
	if zeropsUp {
		err = disconnectVpn(ctx, root, uxBlocks, dnsSetup, checkInstallation)
	}
	return stderrors.Join(tunnelsErr, err, root.run(ctx))
}

// eachTunnel goes on after an error, so one tunnel that stays up does not keep the others up.
func eachTunnel(tunnels []wg.Tunnel, do func(t wg.Tunnel) error) error {
	var errs []error
	for _, t := range tunnels {
		errs = append(errs, do(t))
	}
	return stderrors.Join(errs...)
}

// forgetTunnel disconnects the tunnel, then deletes its config file and with it the private key.
// The file of a tunnel that stays up is kept, so that the next vpn up can still use its key.
func forgetTunnel(ctx context.Context, root *rootCommands, uxBlocks uxBlock.UxBlocks, t wg.Tunnel, checkInstallation bool) error {
	if t.Up || t.Dead {
		return disconnectTunnel(ctx, root, uxBlocks, t, checkInstallation, t.Forget)
	}
	return t.Forget()
}

// clearTunnel removes the project's tunnel from tunnels and its key, at Zerops and here. It reports whether the project had a tunnel.
// The caller holds the lock of the tunnels until root has run.
func (h vpnHost) clearTunnel(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, root *rootCommands, tunnels []wg.Tunnel, projectId uuid.ProjectId) (bool, error) {
	t, ok := findTunnel(tunnels, projectId.Native())
	if !ok {
		return false, nil
	}
	return true, disconnectTunnel(ctx, root, cmdData.UxBlocks, t, false, func() error {
		// Another user of the computer has the key of a tunnel that is known by its name only.
		if t.ProjectId != "" {
			if err := deleteProjectVpn(ctx, cmdData.RestApiClient, projectId, t.PrivateKey.PublicKey()); err != nil {
				return err
			}
			cmdData.UxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnTunnelKeyRemoved, t.PrivateKey.PublicKey().String())))
		}
		return t.Forget()
	})
}

// deleteTunnelKeys removes the keys of the tunnels at Zerops before a logout forgets them. It waits 3 seconds at most, because a logout must not
// depend on Zerops, and returns the tunnels whose key stays registered.
func deleteTunnelKeys(ctx context.Context, restApiClient *zeropsRestApiClient.Handler, tunnels []wg.Tunnel) []wg.Tunnel {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var lock sync.Mutex
	var left []wg.Tunnel
	var wait sync.WaitGroup
	for _, t := range tunnels {
		wait.Go(func() {
			if err := deleteProjectVpn(ctx, restApiClient, t.ProjectId, t.PrivateKey.PublicKey()); err != nil {
				lock.Lock()
				left = append(left, t)
				lock.Unlock()
			}
		})
	}
	wait.Wait()
	return left
}

func hasAddressIn(addrs []netip.Addr, network string) bool {
	prefix, err := netip.ParsePrefix(network)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(addrs, prefix.Contains)
}
