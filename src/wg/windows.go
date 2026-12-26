//go:build windows

package wg

import (
	"context"
	"io"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pkg/errors"
	"golang.org/x/sys/windows/registry"

	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
)

// EmptyDownLeavesDns is false, because the down of a tunnel removes its name rule by the tunnel's name, not from its config.
const EmptyDownLeavesDns = false

func CheckWgInstallation(checkInstallation, _ bool) error {
	if !checkInstallation {
		return nil
	}
	_, err := exec.LookPath("wireguard")
	if err != nil {
		return errors.New(i18n.T(i18n.VpnWgQuickIsNotInstalledWindows))
	}

	return nil
}

// CheckIpv6 accepts every computer, because WireGuard gives a tunnel its IPv6 address also when IPv6 is off on the other interfaces.
func CheckIpv6() error {
	return nil
}

// UpCmd installs the tunnel service of the config and, for a project tunnel, the NRPT rule that sends the names of its project to its DNS server.
// A tunnel service of zcli with the same name is removed first, so the up of a connected VPN replaces it.
func UpCmd(ctx context.Context, filePath string) *cmdRunner.ExecCmd {
	name := strings.TrimSuffix(filepath.Base(filePath), ".conf")
	var domain, dnsServer string
	if c, err := readTunnel(filePath); err == nil && c.info.DnsSetup {
		domain, dnsServer = c.info.Domain, c.info.DnsServer.String()
	}
	var routes []string
	if text, err := os.ReadFile(filePath); err == nil {
		if c, err := parseConfig(string(text)); err == nil {
			for _, r := range c.routes {
				routes = append(routes, r.Masked().String())
			}
		}
	}
	// A project tunnel ends with a restart, as on macOS and Linux. The zerops VPN starts again, as it always did on Windows.
	replace, restart := "", ""
	switch {
	case name == constants.WgInterfaceName:
		replace, restart = "1", "1"
	case IsTunnelName(name):
		replace = "1"
	}
	args := []string{filePath, name, domain, dnsServer, replace, restart, strings.Join(routes, ",")}
	c := rootStep(ctx, "Add-ZcliTunnel "+strings.Join(gn.TransformSlice(args, psQuote), " "))
	if name == constants.WgInterfaceName {
		c.SetBefore(beforeUp(filePath))
	}
	return c
}

// DownCmd removes the tunnel service and the NRPT rule of a VPN by its name. Without either, there is nothing to do, so no approval is asked for.
func DownCmd(ctx context.Context, _, interfaceName string) *cmdRunner.ExecCmd {
	if installed, err := installedTunnels(); err == nil && !slices.Contains(installed, interfaceName) {
		return rootStep(ctx, "")
	}
	return rootStep(ctx, "Remove-ZcliTunnel "+psQuote(interfaceName))
}

// CleanupCmd removes what a dead tunnel leaves: a stopped tunnel service, which would start again at the next restart, and the NRPT rule.
func CleanupCmd(ctx context.Context, interfaceName string) *cmdRunner.ExecCmd {
	return DownCmd(ctx, interfaceName, interfaceName)
}

// beforeUp this function tries to remove previous zerops.conf from usual wireguard configuration
// dir (at %ProgramFiles%\WireGuard\Data\Configurations) and copy a newly generated one.
// It fails with error = nil because it's only for windows wireguard GUI.
func beforeUp(zeropsConfPath string) cmdRunner.Func {
	return func(_ context.Context) error {
		programFiles, set := os.LookupEnv("ProgramFiles")
		if !set {
			return nil
		}

		wgConfigDir := filepath.Join(programFiles, "WireGuard", "Data", "Configurations")
		stat, err := os.Stat(wgConfigDir)
		if err != nil {
			//nolint:nilerr
			return nil
		}
		if !stat.IsDir() {
			return nil
		}

		wgConfFile := filepath.Join(wgConfigDir, constants.WgConfigFile)
		// remove previous zerops.conf encrypted by wireguard.exe thus ending with .dpapi
		// https://git.zx2c4.com/wireguard-windows/about/docs/enterprise.md
		_ = os.Remove(wgConfFile + ".dpapi")

		wgConf, err := os.OpenFile(filepath.Join(wgConfigDir, constants.WgConfigFile), os.O_WRONLY|os.O_CREATE, 0666)
		if err != nil {
			//nolint:nilerr
			return nil
		}
		defer wgConf.Close()

		zeropsConf, err := os.OpenFile(zeropsConfPath, os.O_RDONLY, 0666)
		if err != nil {
			_ = os.Remove(wgConfFile)
			//nolint:nilerr
			return nil
		}
		defer zeropsConf.Close()

		_, err = io.Copy(wgConf, zeropsConf)
		if err != nil {
			_ = os.Remove(wgConfFile)
			//nolint:nilerr
			return nil
		}

		return nil
	}
}

func InterfaceNames() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, errors.Wrap(err, "Can't resolve net interfaces")
	}
	return gn.TransformSlice(interfaces, func(in net.Interface) string {
		return in.Name
	}), nil
}

// LeftoverTunnels lists the project tunnels that have an installed service or an NRPT rule of zcli. Those without an interface are dead.
func LeftoverTunnels() []string {
	installed, _ := installedTunnels()
	return slices.DeleteFunc(installed, func(name string) bool { return !IsTunnelName(name) })
}

const (
	servicesKey   = `SYSTEM\CurrentControlSet\Services`
	servicePrefix = "WireGuardTunnel$"
	nrptKey       = `SYSTEM\CurrentControlSet\Services\Dnscache\Parameters\DnsPolicyConfig`
	// policyNrptKey holds the NRPT rules of a group policy. Windows then ignores the rules in nrptKey.
	policyNrptKey = `SOFTWARE\Policies\Microsoft\Windows NT\DNSClient\DnsPolicyConfig`
	nrptComment   = "zcli "
)

// installedTunnels lists the VPNs that have a tunnel service, and the project tunnels that have an NRPT rule of zcli. Every user can read both.
func installedTunnels() ([]string, error) {
	services, err := subKeys(servicesKey)
	if err != nil {
		return nil, err
	}
	rules, err := subKeys(nrptKey)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return nil, err
	}
	var names []string
	for _, key := range services {
		if name, ok := strings.CutPrefix(key, servicePrefix); ok {
			names = append(names, name)
		}
	}
	for _, key := range rules {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, nrptKey+`\`+key, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		comment, _, _ := k.GetStringValue("Comment")
		_ = k.Close()
		if name, ok := strings.CutPrefix(comment, nrptComment); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

func subKeys(path string) ([]string, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, path, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, err
	}
	defer k.Close()
	return k.ReadSubKeyNames(-1)
}

// FindResolverProblem tells why the system does not find the names of a tunnel. A group policy with NRPT rules makes Windows ignore the rule of zcli.
func FindResolverProblem(context.Context, string) ResolverProblem {
	if rules, _ := subKeys(policyNrptKey); len(rules) > 0 {
		return ResolverPolicyRules
	}
	return ResolverUnknown
}

// InterfaceNetworks reads the IPv4 networks of services that an interface routes, for a VPN whose config zcli cannot read.
func InterfaceNetworks(name string) []netip.Prefix {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	script := "Get-NetRoute -InterfaceAlias " + psQuote(name) + " -AddressFamily IPv4 -ErrorAction SilentlyContinue | ForEach-Object DestinationPrefix"
	out, err := exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", script).Output()
	if err != nil {
		return nil
	}
	var addrs []netip.Addr
	if iface, err := net.InterfaceByName(name); err == nil {
		ifaceAddrs, _ := iface.Addrs()
		for _, a := range ifaceAddrs {
			if prefix, err := netip.ParsePrefix(a.String()); err == nil {
				addrs = append(addrs, prefix.Addr())
			}
		}
	}
	var routes []netip.Prefix
	for line := range strings.Lines(string(out)) {
		if route, err := netip.ParsePrefix(strings.TrimSpace(line)); err == nil && !route.IsSingleIP() {
			routes = append(routes, route)
		}
	}
	return serviceNetworks(routes, addrs)
}

// WithoutPasswordWait returns the command as it is. Windows asks for the approval in a window of its own, and without a desktop it refuses at once.
func WithoutPasswordWait(_ context.Context, c *cmdRunner.ExecCmd) *cmdRunner.ExecCmd {
	return c
}
