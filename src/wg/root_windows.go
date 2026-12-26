//go:build windows

package wg

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/pkg/errors"
	"golang.org/x/sys/windows"

	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/i18n"
)

// RootBatch is true, because each command that runs as administrator asks for an approval of its own.
// The root commands of one zcli command therefore wait and run together in RunRoot after one approval.
const RootBatch = true

// rootStep is a root command of Windows: one line of PowerShell that calls a function of rootScript. RunRoot runs the steps, the command itself never runs.
// An empty step has nothing to do.
func rootStep(ctx context.Context, step string) *cmdRunner.ExecCmd {
	return cmdRunner.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", step)
}

// rootScript removes and installs tunnel services through wireguard.exe and keeps an NRPT rule per project tunnel.
// wireguard.exe shows a message box when it fails, which would wait for ever in a hidden window, so it runs only when it cannot fail that way and is killed after 30 s.
// Each step writes one line to the result file: ok, or the error.
const rootScript = `$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$failed = $false
function Invoke-WireGuard {
	$p = Start-Process -FilePath $wireguard -ArgumentList $args -PassThru -WindowStyle Hidden
	if (-not $p.WaitForExit(30000)) { $p.Kill(); throw "wireguard $args did not end in 30 s" }
	if ($p.ExitCode -ne 0) { throw "wireguard $args ended with exit code $($p.ExitCode)" }
}
function Remove-ZcliTunnel($name) {
	$service = 'WireGuardTunnel$' + $name
	if (Get-Service -Name $service -ErrorAction SilentlyContinue) {
		Invoke-WireGuard '/uninstalltunnelservice' $name
		for ($i = 0; (Get-Service -Name $service -ErrorAction SilentlyContinue) -and $i -lt 100; $i++) { Start-Sleep -Milliseconds 100 }
		if (Get-Service -Name $service -ErrorAction SilentlyContinue) { throw "the service $service is still there" }
	}
	Get-DnsClientNrptRule | Where-Object Comment -eq ('zcli ' + $name) | ForEach-Object { Remove-DnsClientNrptRule -Name $_.Name -Force }
}
# A new service sometimes fails to set up its interface and stops: once after a killed tunnel ("unable to set routes: Element not found"),
# once 26 s after its adapter was removed ("Failed to setup adapter (problem code: 0x1F)", after 15 s, twice). A later start worked each time.
# Without replace, a service of that name is left as it is, because it may be a VPN of somebody else that has the name of a config chosen by ZEROPS_WG_CONFIG_FILE_PATH.
# Without restart, the service does not start with Windows. routes are the routes of the config, separated by commas.
function Add-ZcliTunnel($path, $name, $domain, $dnsServer, $replace, $restart, $routes) {
	# An install after a failed removal would put a VPN next to the one that had to go.
	if ($script:failed) { throw 'zcli did not connect it, because a VPN before it could not be disconnected.' }
	$service = 'WireGuardTunnel$' + $name
	$running = $false
	for ($attempt = 1; $attempt -le 3 -and -not $running; $attempt++) {
		if ($attempt -gt 1) { Start-Sleep -Seconds 1 }
		if ($replace -or $attempt -gt 1) { Remove-ZcliTunnel $name }
		Invoke-WireGuard '/installtunnelservice' ('"' + $path + '"')
		if (-not $restart) { Set-Service -Name $service -StartupType Manual }
		# The service reports Running when the first address family is set up, before the other one, and stops if that fails. The checks after the up need all routes.
		$wanted = @($routes -split ',' | Where-Object { $_ })
		for ($i = 0; $i -lt 200; $i++) {
			$status = (Get-Service -Name $service).Status
			if ($status -eq 'Stopped') { break }
			$present = @(Get-NetRoute -InterfaceAlias $name -ErrorAction SilentlyContinue | ForEach-Object DestinationPrefix)
			if ($status -eq 'Running' -and $present.Count -gt 0 -and -not ($wanted | Where-Object { $present -notcontains $_ })) { $running = $true; break }
			Start-Sleep -Milliseconds 100
		}
	}
	if (-not $running) {
		Remove-ZcliTunnel $name
		throw "WireGuard could not start the tunnel $name, its log says why: wireguard /dumplog"
	}
	if ($domain) {
		try { Add-DnsClientNrptRule -Namespace ('.' + $domain) -NameServers $dnsServer -Comment ('zcli ' + $name) -DisplayName ('zcli ' + $name) | Out-Null }
		catch { Remove-ZcliTunnel $name; throw }
	}
}
function Invoke-Step($step) {
	try { & $step; Add-Content -LiteralPath $result -Value 'ok' -Encoding UTF8 }
	catch {
		$script:failed = $true
		Add-Content -LiteralPath $result -Value ('error ' + ($_.Exception.Message -replace '\s+', ' ')) -Encoding UTF8
	}
}
`

// elevateScript starts the steps as administrator and waits for them. If Windows does not start them, it prints the Windows error code and ends with 3.
const elevateScript = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
try {
	$start = New-Object Diagnostics.ProcessStartInfo 'powershell'
	$start.Verb = 'runas'
	$start.UseShellExecute = $true
	$start.WindowStyle = 'Hidden'
	$start.Arguments = '-NoProfile -NonInteractive -ExecutionPolicy Bypass -EncodedCommand ENCODED'
	$p = [Diagnostics.Process]::Start($start)
	$p.WaitForExit()
	exit $p.ExitCode
} catch {
	$e = $_.Exception
	while ($e.InnerException) { $e = $e.InnerException }
	[Console]::Out.WriteLine('code ' + $e.NativeErrorCode + ' ' + $e.Message)
	exit 3
}`

// RunRoot runs the root commands of one zcli command as administrator after one approval, and returns the error of each.
// A process that runs as administrator already, in an elevated terminal or a CI runner, runs them without asking.
func RunRoot(ctx context.Context, cmds []*cmdRunner.ExecCmd) []error {
	errs := make([]error, len(cmds))
	var steps []string
	var stepOf []int
	for i, c := range cmds {
		if err := c.RunBefore(); err != nil {
			errs[i] = err
			continue
		}
		if step := c.Args[len(c.Args)-1]; step != "" {
			steps = append(steps, step)
			stepOf = append(stepOf, i)
		}
	}
	if len(steps) == 0 {
		return errs
	}
	for i, err := range runSteps(ctx, steps) {
		errs[stepOf[i]] = err
	}
	return errs
}

func runSteps(ctx context.Context, steps []string) []error {
	fail := func(err error) []error {
		errs := make([]error, len(steps))
		for i := range errs {
			errs[i] = err
		}
		return errs
	}
	wireguard, err := exec.LookPath("wireguard")
	if err != nil {
		return fail(errors.New(i18n.T(i18n.VpnWgQuickIsNotInstalledWindows)))
	}
	result, err := os.CreateTemp("", "zcli-vpn-*.txt")
	if err != nil {
		return fail(errors.WithStack(err))
	}
	_ = result.Close()
	defer os.Remove(result.Name())

	script := "$wireguard = " + psQuote(wireguard) + "\n$result = " + psQuote(result.Name()) + "\n" + rootScript
	for _, step := range steps {
		script += "Invoke-Step { " + step + " }\n"
	}
	encoded := encodeCommand(script)

	// A cancelled zcli would end only the PowerShell that waits, while the elevated one goes on changing the VPNs after the lock is released.
	// So zcli waits for the steps, which end on their own within their time limits.
	ctx = context.WithoutCancel(ctx)
	var c *exec.Cmd
	if windows.GetCurrentProcessToken().IsElevated() {
		c = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-EncodedCommand", encoded)
	} else {
		c = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", strings.Replace(elevateScript, "ENCODED", encoded, 1))
	}
	out, runErr := c.CombinedOutput()
	if runErr != nil {
		return fail(elevationError(runErr, string(out)))
	}
	return readResults(result.Name(), len(steps))
}
