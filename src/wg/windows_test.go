//go:build windows

package wg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"golang.org/x/sys/windows/registry"
)

// withoutApproval makes PowerShell run the command without administrator rights and without a window.
const withoutApproval = `function Start-Process { param($FilePath, $Verb, $WindowStyle, [switch]$Wait, [switch]$PassThru, $ArgumentList)
Microsoft.PowerShell.Management\Start-Process $FilePath -Wait -PassThru -NoNewWindow -ArgumentList $ArgumentList }; `

// runWithWireguard runs the command with a script that stands in for wireguard.exe, and returns the directory of the script.
func runWithWireguard(t *testing.T, cmd *cmdRunner.ExecCmd, script string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "wireguard.cmd"), []byte(script), 0o600))
	t.Setenv("PATH", dir+";"+os.Getenv("PATH"))
	cmd.Args[2] = withoutApproval + cmd.Args[2]
	return dir, cmd.Run()
}

func TestUpCmd_PathWithSpaces(t *testing.T) {
	filePath := `C:\Users\O'Brien  Novak\zerops.conf`

	dir, err := runWithWireguard(t, UpCmd(t.Context(), filePath), `@echo %*>"%~dp0arguments"`)

	require.NoError(t, err)
	arguments, err := os.ReadFile(filepath.Join(dir, "arguments"))
	require.NoError(t, err)
	require.Equal(t, `/installtunnelservice "`+filePath+"\"\r\n", string(arguments))
}

// WireGuard fails if another zcli uninstalled the service first.
func TestDownCmd_AlreadyUninstalled(t *testing.T) {
	_, err := runWithWireguard(t, DownCmd(t.Context(), "", "zerops-testtest"), "@exit 1")

	require.NoError(t, err)
}

func TestTunnels_ServiceWithoutInterface(t *testing.T) {
	root, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\zcli-test`, registry.ALL_ACCESS)
	require.NoError(t, err)
	path := `SYSTEM\CurrentControlSet\Services\WireGuardTunnel$`
	for _, tunnel := range []string{"zerops", "zerops-testtest", "office"} {
		key, _, err := registry.CreateKey(root, path+tunnel, registry.ALL_ACCESS)
		require.NoError(t, err)
		_ = key.Close()
	}
	t.Cleanup(func() {
		servicesRoot = registry.LOCAL_MACHINE
		for _, name := range []string{path + "zerops", path + "zerops-testtest", path + "office", `SYSTEM\CurrentControlSet\Services`, `SYSTEM\CurrentControlSet`, "SYSTEM", ""} {
			_ = registry.DeleteKey(root, name)
		}
		_ = root.Close()
	})
	servicesRoot = root

	tunnels, err := Tunnels()

	require.NoError(t, err)
	require.Contains(t, tunnels, "zerops-testtest")
	require.NotContains(t, tunnels, "zerops")
}
