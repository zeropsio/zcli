package cmd

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const vpnProjectID3 = "Zr4tY6uI8oP0aS2dF4gH6j"

// On Windows each root command asks for an approval, so the root commands of one zcli command run together.
// These tests run the commands of macOS and Linux that way, with the fake wg-quick, and count the batches.

func TestBatch_DownAllRunsOneBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.SetUp("zerops", vpnTunnel2)
	f.Wg.Batch()

	res := f.Run("vpn", "down", "--all")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.Empty(t, f.Wg.Up())
	assert.FileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel2))
	assert.Less(t, strings.Index(res.Stderr, "VPN of vpn-project-1 disconnected"), strings.Index(res.Stderr, "VPN disconnected"))
}

func TestBatch_LogoutRunsOneBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleLogout()
	server := f.upMulti()
	key := f.tunnelKey(vpnTunnel1)
	f.Wg.SetUp("zerops")
	f.Wg.Batch()

	res := f.Run("logout")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.Empty(t, f.Wg.Up())
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	assert.Equal(t, []string{"POST " + publicKeyOf(t, key), "DELETE " + publicKeyOf(t, key)}, server.Requests())
	assert.Contains(t, res.Stderr, "Successfully logged out")
}

func TestBatch_ClearOfAProjectOnBothVpnsRunsOneBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--skip-vpn-test").ExitCode)
	f.Wg.Batch()

	res := f.Run("vpn", "clear", "--project-id", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.Empty(t, f.Wg.Up())
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	assert.Empty(t, f.LoadStorage().ProjectVpnKeyRegistry)
}

func TestBatch_NewSettingsTakeDownAndUpInOneBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.Batch()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--mtu", "1400", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	path := f.Wg.TunnelPath(vpnTunnel1)
	assert.Equal(t, []string{"wg-quick up " + path, "wg-quick down " + path, "wg-quick up " + path}, f.Wg.Calls())
	assert.Contains(t, f.readFile(path), "MTU = 1400\n")
}

func TestBatch_AutoDisconnectRunsOneBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.seedVpnKey()
	f.Wg.SetUp("zerops")
	f.Wg.Batch()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--auto-disconnect", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.Equal(t, []string{"wg-quick down " + f.Wg.ConfigPath, "wg-quick up " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
}

func TestBatch_FailedUpKeepsTheKeyAndSaysItOnce(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.SeedLogin("personal")
	f.Wg.FailUp()
	f.Wg.Batch()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	assert.Equal(t, 1, res.ExitCode)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.Equal(t, 1, strings.Count(res.Stderr, "the up failed"))
	assert.Equal(t, []string{"POST " + publicKeyOf(t, f.tunnelKey(vpnTunnel1))}, server.Requests())
}

func TestBatch_NothingToChangeRunsNoBatch(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.Batch()

	again := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--skip-vpn-test")
	status := f.Run("vpn", "status")

	require.Equalf(t, 0, again.ExitCode, "stderr=%q", again.Stderr)
	require.Equalf(t, 0, status.ExitCode, "stderr=%q", status.Stderr)
	assert.Zero(t, f.Wg.Batches)
}

func TestBatch_FailedNewSettingsKeepTheConfigOfTheRunningTunnel(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.Batch()
	f.Wg.FailUp()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--mtu", "1400", "--skip-vpn-test")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, f.readFile(f.Wg.TunnelPath(vpnTunnel1)), "MTU = 1280\n")
}

// The zerops VPN that the command disconnects is still up when the batch is planned, and its network must not count against the new project.
func TestBatch_SwitchingToTheNetworkOfTheVpnThatGoesDown(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 4)
	third := f.handleVpnProjectIn(vpnProjectID3, 3)
	third.ipv4Network = 1
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)
	f.Wg.Batch()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID3, "--auto-disconnect", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, 1, f.Wg.Batches)
	assert.ElementsMatch(t, []string{"zerops", vpnTunnel2}, f.Wg.Up())
}
