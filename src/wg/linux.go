//go:build linux

package wg

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
)

// EmptyDownLeavesDns is false, because systemd-resolved drops the settings of a link with its interface.
const EmptyDownLeavesDns = false

const TunnelsSupported = true

// CleanupCmd removes the interface of a dead tunnel, which has lost its addresses. wg-quick up refuses to start a tunnel whose interface is still there.
func CleanupCmd(ctx context.Context, interfaceName string) *cmdRunner.ExecCmd {
	return asRoot(ctx, "ip", "link", "delete", "dev", interfaceName)
}

// CheckIpv6 refuses a computer that has IPv6 switched off, because wg-quick cannot give the tunnel its IPv6 address there.
func CheckIpv6() error {
	disabled, err := os.ReadFile(ipv6DisabledFile)
	if err == nil && strings.TrimSpace(string(disabled)) == "1" {
		return errors.New(i18n.T(i18n.VpnIpv6Disabled, ipv6DisabledFile))
	}
	return nil
}

const ipv6DisabledFile = "/proc/sys/net/ipv6/conf/all/disable_ipv6"

// FindResolverProblem tells why the system does not find the names of a tunnel.
func FindResolverProblem(ctx context.Context, interfaceName string) ResolverProblem {
	if err := exec.CommandContext(ctx, "resolvectl", "status").Run(); err != nil {
		return ResolverNotRunning
	}
	resolvConf, err := os.ReadFile("/etc/resolv.conf")
	if err == nil && !strings.Contains(string(resolvConf), "127.0.0.53") {
		return ResolverNotAsked
	}
	link, err := exec.CommandContext(ctx, "resolvectl", "status", interfaceName).Output()
	switch {
	case err != nil:
	case dnssecOn.Match(link):
		return ResolverDnssec
	case dnsOverTlsOn.Match(link):
		return ResolverDnsOverTls
	}
	return ResolverUnknown
}

// InterfaceNetworks reads the IPv4 networks of services that an interface routes, for a VPN whose config zcli cannot read.
func InterfaceNetworks(name string) []netip.Prefix {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ip", "-o", "-4", "route", "show", "dev", name).Output()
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
		if fields := strings.Fields(line); len(fields) > 0 {
			if route, err := netip.ParsePrefix(fields[0]); err == nil {
				routes = append(routes, route)
			}
		}
	}
	return serviceNetworks(routes, addrs)
}

// Newer resolvectl writes DNSSEC=yes/supported and +DNSOverTLS, older writes "DNSSEC setting: yes" and "DNSOverTLS setting: yes".
var (
	dnssecOn     = regexp.MustCompile(`DNSSEC(=| setting: )(yes|allow-downgrade)`)
	dnsOverTlsOn = regexp.MustCompile(`\+DNSOverTLS|DNSOverTLS setting: (yes|opportunistic)`)
)

func CheckWgInstallation(checkInstallation, dnsSetup bool) error {
	if !checkInstallation {
		return nil
	}
	if _, err := exec.LookPath("wg-quick"); err != nil {
		return errors.New(i18n.T(i18n.VpnWgQuickIsNotInstalled))
	}
	// Debian does not have it by default anymore
	if dnsSetup {
		if _, err := exec.LookPath("resolvectl"); err != nil {
			return errors.New(i18n.T(i18n.VpnResolveCtlIsNotInstalled))
		}
	}
	return nil
}

func UpCmd(ctx context.Context, filePath string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "up", filePath)
}

func DownCmd(ctx context.Context, filePath, _ string) (err *cmdRunner.ExecCmd) {
	return cmdRunner.CommandContext(ctx, "wg-quick", "down", filePath)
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
