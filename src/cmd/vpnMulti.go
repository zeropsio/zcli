package cmd

import (
	"context"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/gofrs/flock"
	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/nettools"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// vpnMultiMtu is the smallest MTU that IPv6 allows. Some networks drop larger packets, and then the VPN connects but large answers never arrive.
const vpnMultiMtu = 1280

// connectedVpn is a connected tunnel of zcli. If another user or sudo connected it, its config is not known, and only the tunnel is set.
type connectedVpn struct {
	tunnel     string
	project    wg.Project
	privateKey string
	networks   []netip.Prefix
}

// ours reports whether zcli of this user connected the VPN. A tunnel of another program can have a similar name.
func (vpn connectedVpn) ours() bool {
	return vpn.tunnel == constants.WgInterfaceName || vpn.project.Id != ""
}

// vpnTunnelNames and checkVpn are variables for tests, which cannot connect a VPN.
var (
	vpnTunnelNames = wg.Tunnels
	checkVpn       = checkProjectVpn
)

// connectedVpns finds the project of constants.WgInterfaceName by the private key, because the config does not name it.
func connectedVpns(keys map[uuid.ProjectId]entity.VpnKey) ([]connectedVpn, error) {
	tunnels, err := vpnTunnelNames()
	if err != nil {
		return nil, err
	}
	vpns := make([]connectedVpn, 0, len(tunnels))
	for _, tunnel := range tunnels {
		filePath, _, err := vpnConfigFilePath(tunnel)
		if err != nil {
			return nil, err
		}
		// ZEROPS_WG_CONFIG_FILE_PATH can give the VPN without --multi a name such as zerops-personal.
		if plainPath, _, _ := constants.WgConfigFilePath(); filePath == plainPath {
			tunnel = constants.WgInterfaceName
		}
		vpn := connectedVpn{tunnel: tunnel}
		if config, err := wg.ReadConfig(filePath); err == nil {
			vpn.project, vpn.privateKey = config.Project, config.PrivateKey
			if config.InUse() {
				vpn.networks = config.ServiceNetworks()
				for projectId, key := range keys {
					if tunnel == constants.WgInterfaceName && key.Key == config.PrivateKey {
						vpn.project.Id = projectId
					}
				}
			}
		}
		vpns = append(vpns, vpn)
	}
	return vpns, nil
}

func findVpn(vpns []connectedVpn, tunnel string) (connectedVpn, bool) {
	vpn, connected := gn.FindFirst(vpns, func(vpn connectedVpn) bool { return vpn.tunnel == tunnel })
	vpn.tunnel = tunnel
	return vpn, connected
}

// vpnConfigFilePath places the config files of all tunnels in the directory of zerops.conf.
func vpnConfigFilePath(tunnel string) (string, os.FileMode, error) {
	filePath, fileMode, err := constants.WgConfigFilePath()
	if tunnel != constants.WgInterfaceName {
		filePath = filepath.Join(filepath.Dir(filePath), tunnel+".conf")
	}
	return filePath, fileMode, err
}

var publicZonePattern = regexp.MustCompile(`^([a-z0-9]{8})[a-z0-9]*\.`)

// vpnMultiTunnel returns the tunnel that belongs to the project alone and the domain of its services.
// The name of a tunnel has at most 15 characters. wg-quick runs commands with the domain as root, so the zone is checked.
func vpnMultiTunnel(project entity.Project) (tunnel string, domain string, err error) {
	zone := publicZonePattern.FindStringSubmatch(project.PublicZone.Native())
	if zone == nil {
		return "", "", errors.New(i18n.T(i18n.VpnInvalidZone, project.PublicZone, project.Id))
	}
	return constants.WgInterfaceName + "-" + zone[1], zone[0] + "zerops-project", nil
}

// checkVpnNetwork refuses a project that has the IPv4 network of another connected project, because the addresses would lead to only one of them.
// Zerops gives the network of a deleted project to a new one, and the deleted project can still be connected.
func checkVpnNetwork(
	ctx context.Context,
	cmdData *cmdBuilder.LoggedUserCmdData,
	vpns []connectedVpn,
	tunnel string,
	project entity.Project,
	vpnSettings output.ProjectVpnItem,
) error {
	// Without an IPv4 network, the prefix is invalid and overlaps nothing.
	network, _ := netip.ParsePrefix(string(vpnSettings.Project.Ipv4.Network.Network))
	for _, vpn := range vpns {
		switch {
		case vpn.tunnel == tunnel || vpn.project.Id == project.Id || !slices.ContainsFunc(vpn.networks, network.Overlaps):
		case vpn.project.Id == "":
			return errors.New(i18n.T(i18n.VpnUnknownProject))
		default:
			return errors.New(i18n.T(i18n.VpnSameNetwork, project.Name, project.Id, network, vpnProjectName(ctx, cmdData, vpn), vpn.project.Id))
		}
	}
	return nil
}

// lockMultiVpns waits for another zcli. Two at once would disconnect the tunnel of each other, or miss that their projects have the same network.
func lockMultiVpns(ctx context.Context, uxBlocks *uxBlock.Blocks, filePath string) (unlock func(), err error) {
	lock := flock.New(filepath.Join(filepath.Dir(filePath), constants.WgInterfaceName+"-multi.lock"))
	if locked, _ := lock.TryLock(); !locked {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnWaiting)))
	}
	_, err = lock.TryLockContext(ctx, 200*time.Millisecond)
	return func() { _ = lock.Unlock() }, errors.WithStack(err)
}

// connectMultiVpn connects the project beside all other VPNs of the computer. The key of the tunnel is only in its config file.
// If the project is also connected without --multi, for example by an older zcli, two tunnels with one key would interrupt each other.
func connectMultiVpn(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project) error {
	uxBlocks, params := cmdData.UxBlocks, cmdData.Params
	dnsSetup := !params.GetBool(vpnFlagSkipDnsSetup)
	checkInstallation := !params.GetBool(vpnFlagSkipCheckInstallation)
	mtu := params.GetInt(vpnFlagMtu)
	if !params.IsSet(vpnFlagMtu) {
		mtu = vpnMultiMtu
	}
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}

	tunnel, domain, err := vpnMultiTunnel(project)
	if err != nil {
		return err
	}
	if !dnsSetup {
		domain = ""
	}
	filePath, fileMode, err := vpnConfigFilePath(tunnel)
	if err != nil {
		return err
	}

	unlock, err := lockMultiVpns(ctx, uxBlocks, filePath)
	if err != nil {
		return err
	}
	defer unlock()
	vpns, err := connectedVpns(cmdData.VpnKeys)
	if err != nil {
		return err
	}
	vpn, connected := findVpn(vpns, tunnel)
	plain, _ := findVpn(vpns, constants.WgInterfaceName)
	switch {
	case connected && vpn.project.Id != project.Id:
		return errors.New(i18n.T(i18n.VpnUnknownProject))
	case connected && vpnAnswers(ctx, vpn):
		printMultiVpn(uxBlocks, i18n.T(i18n.VpnAlreadyConnected, project.Name, project.Id), vpn.project)
		return nil
	case !connected && plain.project.Id == project.Id && vpnAnswers(ctx, plain):
		uxBlocks.PrintInfo(styles.SuccessLine(i18n.T(i18n.VpnConnectedWithoutMulti, project.Name, project.Id)))
		return nil
	}

	// If the file cannot be written, no key is registered.
	f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return err
	}
	defer f.Close()
	config, _ := wg.ReadConfig(filePath)
	if info, err := f.Stat(); err != nil || info.Size() > 0 && config.Project.Id != project.Id {
		return errors.New(i18n.T(i18n.VpnForeignConfig, project.Name, project.Id, filePath))
	}
	privateKey, err := wgtypes.ParseKey(config.PrivateKey)
	if err != nil {
		privateKey, err = wgtypes.GeneratePrivateKey()
		if err != nil {
			return errors.WithStack(err)
		}
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnPrivateKeyCreated)))
	}
	vpnSettings, err := postProjectVpn(ctx, cmdData, project.Id, privateKey.PublicKey())
	if err != nil {
		return err
	}
	// An office network can contain the IPv4 gateway of the project, but not the IPv6 one.
	dnsServer, err := netip.ParseAddr(string(vpnSettings.Project.Ipv6.Network.Gateway))
	if err != nil {
		return errors.WithStack(err)
	}
	vpnProject := wg.Project{Id: project.Id, Name: project.Name.Native(), Domain: domain, DnsServer: dnsServer.WithZone("")}

	if connected {
		if err := disconnectVpn(ctx, uxBlocks, vpn, dnsSetup, checkInstallation); err != nil {
			return err
		}
	}
	if err := f.Truncate(0); err != nil {
		return errors.WithStack(err)
	}
	if err := wg.GenerateProjectConfig(f, vpnProject, privateKey, vpnSettings, mtu); err != nil {
		return err
	}

	if err := checkVpnNetwork(ctx, cmdData, vpns, tunnel, project, vpnSettings); err != nil {
		return err
	}
	if _, err := cmdRunner.Run(wg.UpCmd(ctx, filePath)); err != nil {
		return wg.ExplainWgQuickError(err)
	}
	if !params.GetBool(vpnFlagSkipVpnTest) {
		// A script reads only the exit code, so a VPN that does not work is an error.
		if err := waitForVpn(ctx, uxBlocks, 6, func(ctx context.Context) error { return checkVpn(ctx, vpnProject) }); err != nil {
			return err
		}
	}
	printMultiVpn(uxBlocks, i18n.T(i18n.VpnUp), vpnProject)
	return nil
}

func printMultiVpn(uxBlocks *uxBlock.Blocks, status string, project wg.Project) {
	uxBlocks.PrintInfo(styles.SuccessLine(status))
	if project.Domain != "" {
		uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnMultiNames, project.Name, project.Id, project.Domain)))
	}
}

func vpnAnswers(ctx context.Context, vpn connectedVpn) bool {
	if vpn.tunnel != constants.WgInterfaceName {
		return checkVpn(ctx, vpn.project) == nil
	}
	return anyNameAnswers(ctx, "zerops", nettools.Ping)
}

// anyNameAnswers asks for two names that every project has, three times in 3 seconds, so one lost packet does not decide.
// Linux repeats a lost question about a name only after 5 seconds, so the second try needs the other name.
func anyNameAnswers(ctx context.Context, domain string, ask func(ctx context.Context, host string) error) bool {
	return slices.ContainsFunc([]string{"logger.core.", "core.", "logger.core."}, func(name string) bool {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return ask(ctx, name+domain) == nil
	})
}

// checkProjectVpn connects to the DNS server of the project, which only the tunnel leads to, and looks up its names.
// A ping proves less: in the VPN of one project, this computer can have the address of a service in another project, and then it answers itself.
func checkProjectVpn(ctx context.Context, project wg.Project) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", netip.AddrPortFrom(project.DnsServer, 53).String())
	if err != nil {
		return errors.New(i18n.T(i18n.VpnPingFailed))
	}
	_ = conn.Close()
	if project.Domain == "" {
		return nil
	}
	if !anyNameAnswers(ctx, project.Domain, nettools.LookupHost) {
		return errors.New(i18n.T(i18n.VpnNoNames, project.Domain, project.DnsServer))
	}
	return nil
}
