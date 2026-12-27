//go:build windows

package wg

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"text/template"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.org/x/sys/windows/registry"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

// To install wireguard tunnel in windows wireguard.exe has to be run with elevated permissions.
// Only (simple) way I found to achieve this is to run Start-Process cmdlet with param '-Verb RunAS'
// https://learn.microsoft.com/en-us/powershell/module/microsoft.powershell.management/start-process?view=powershell-7.4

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

func GenerateConfig(f io.Writer, privateKey wgtypes.Key, vpnSettings output.ProjectVpnItem, mtu int, dnsSetup bool) error {
	data, err := defaultTemplateData(privateKey, vpnSettings, mtu, dnsSetup)
	if err != nil {
		return err
	}

	return template.Must(template.New("wg template").Parse(vpnTmpl)).Execute(f, data)
}

func UpCmd(ctx context.Context, filePath string) (err *cmdRunner.ExecCmd) {
	if config, err := ReadConfig(filePath); err == nil && config.Project.Id != "" {
		tunnel := strings.TrimSuffix(filepath.Base(filePath), ".conf")
		commands := []string{
			// If a later command fails, the tunnel does not stay installed.
			"trap { " + uninstallTunnel(tunnel) + "; exit 1 }",
			removeDnsRule(tunnel),
			"wireguard /installtunnelservice " + psQuote(filePath) + " | Out-Null",
			// WireGuard only asks Windows to start the tunnel. Start-Service waits until the tunnel runs, or fails.
			"Start-Service " + psQuote(servicePrefix+tunnel),
		}
		if config.Project.Domain != "" {
			// Windows asks the DNS servers of all interfaces, and each project answers to the short names.
			// So the config has no DNS server, and a rule sends only the names of the project to its server.
			commands = append(
				commands,
				"Add-DnsClientNrptRule -Namespace "+psQuote("."+config.Project.Domain)+" -NameServers "+psQuote(config.Project.DnsServer.String())+" -Comment "+psQuote(tunnel),
			)
		}
		return elevated(ctx, commands...)
	}
	return cmdRunner.CommandContext(ctx,
		"powershell",
		"-Command",
		"Start-Process", "wireguard",
		"-Verb", "RunAs",
		// Start-Process does not quote the arguments of a list, and the path can have a space.
		"-ArgumentList "+psQuote("/installtunnelservice "+quote(filePath)),
	).
		SetBefore(beforeUp(filePath))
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

func DownCmd(ctx context.Context, _, interfaceName string) (err *cmdRunner.ExecCmd) {
	if interfaceName != constants.WgInterfaceName {
		return elevated(
			ctx,
			removeDnsRule(interfaceName),
			uninstallTunnel(interfaceName),
			// WireGuard fails if there is no service, and the PowerShell of an interrupted zcli can still run and remove it first.
			"exit [int]($LASTEXITCODE -and (Get-Service "+psQuote(servicePrefix+interfaceName)+" -ErrorAction Ignore))",
		)
	}
	return cmdRunner.CommandContext(ctx,
		"powershell",
		"-Command",
		"Start-Process", "wireguard",
		"-Verb", "RunAs",
		"-ArgumentList "+formatArgumentList("/uninstalltunnelservice", interfaceName),
	)
}

// elevated runs PowerShell commands as administrator after one approval. The first one that fails ends them, and the exit code tells it.
func elevated(ctx context.Context, commands ...string) *cmdRunner.ExecCmd {
	arguments := "-NoProfile -Command " + quote("$ErrorActionPreference = 'Stop'; "+strings.Join(commands, "; "))
	script := "exit (Start-Process powershell -Verb RunAs -WindowStyle Hidden -Wait -PassThru -ArgumentList " + psQuote(arguments) + ").ExitCode"
	return cmdRunner.CommandContext(ctx, "powershell", "-Command", script)
}

func uninstallTunnel(tunnel string) string {
	return "wireguard /uninstalltunnelservice " + psQuote(tunnel) + " | Out-Null"
}

// removeDnsRule fails only if the rule stays, because the PowerShell of an interrupted zcli can remove it first.
func removeDnsRule(tunnel string) string {
	rule := "Get-DnsClientNrptRule | Where-Object Comment -eq " + psQuote(tunnel)
	return "try { " + rule + " | Remove-DnsClientNrptRule -Force } catch { if (" + rule + ") { throw } }"
}

// psQuote also doubles the typographic quotes, because PowerShell takes them for the plain one.
func psQuote(in string) string {
	return "'" + strings.NewReplacer("'", "''", "‘", "‘‘", "’", "’’", "‚", "‚‚", "‛", "‛‛").Replace(in) + "'"
}

// DownConfig is empty, because DownCmd does not read the config.
const DownConfig = ""

const servicePrefix = "WireGuardTunnel$"

// servicesRoot is a variable for tests.
var servicesRoot = registry.LOCAL_MACHINE

// interfaceNames adds the --multi tunnels whose process died. They have no interface, but Windows starts their services again after a restart.
// The VPN without --multi is not added, because its down uninstalls the service also if nothing is connected.
func interfaceNames() ([]string, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil, errors.Wrap(err, "Can't resolve net interfaces")
	}
	names := gn.TransformSlice(interfaces, func(in net.Interface) string { return in.Name })

	// Windows does not let a standard user list the services in every session, but their registry key is readable.
	key, err := registry.OpenKey(servicesRoot, `SYSTEM\CurrentControlSet\Services`, registry.ENUMERATE_SUB_KEYS)
	if err != nil {
		return nil, errors.Wrap(err, "Can't read the services")
	}
	defer key.Close()
	services, err := key.ReadSubKeyNames(-1)
	if err != nil {
		return nil, errors.Wrap(err, "Can't read the services")
	}
	for _, service := range services {
		name, found := strings.CutPrefix(service, servicePrefix)
		if found && name != constants.WgInterfaceName && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names, nil
}

var vpnTmpl = `{{.Header}}
[Interface]
PrivateKey = {{.PrivateKey}}
MTU = {{.Mtu}}

Address = {{if .AssignedIpv4Address}}{{.AssignedIpv4Address}}/32{{end}}, {{.AssignedIpv6Address}}/128
{{if and .DnsSetup (not .Header) -}}
DNS = {{.Ipv4NetworkGateway}}, zerops
### Alternative DNS
# PostUp = powershell -command "Add-DnsClientNrptRule -Namespace 'zerops' -NameServers '{{.Ipv4NetworkGateway}}'"
# PostDown = powershell -command "Get-DnsClientNrptRule | Where { $_.Namespace -match '.*zerops' } | Remove-DnsClientNrptRule -force"
{{end}}

[Peer]
PublicKey = {{.PublicKey}}

AllowedIPs = {{if .ProjectIpv4Network}}{{.ProjectIpv4Network}},{{end}} {{.ProjectIpv6Network}}, {{if .Ipv4Network}}{{.Ipv4Network}}, {{end}}{{.Ipv6Network}}

Endpoint = {{.ProjectIpv4SharedEndpoint}}

PersistentKeepalive = 5
`

func formatArgumentList(args ...string) string {
	for i, a := range args {
		args[i] = quote(a)
	}
	return strings.Join(args, ", ")
}

func quote(in string) string {
	return `"` + in + `"`
}
