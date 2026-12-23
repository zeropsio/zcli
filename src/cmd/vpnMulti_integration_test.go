package cmd

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/types/uuid"
)

const (
	// The names are hashes of the project IDs.
	vpnTunnel1 = "zerops-d31e0507"
	vpnTunnel2 = "zerops-98035bd6"
)

func (f *fixture) tunnelKey(name string) string {
	f.t.Helper()
	match := regexp.MustCompile(`(?m)^PrivateKey = (.*)$`).FindStringSubmatch(f.readFile(f.Wg.TunnelPath(name)))
	require.NotNil(f.t, match)
	return match[1]
}

// upMulti connects the first test project and returns the server that holds its keys.
func (f *fixture) upMulti(flags ...string) *vpnServer {
	f.t.Helper()
	server := f.handleVpnProject()
	f.SeedLogin("personal")
	res := f.Run(append([]string{"vpn", "up", "--project-id", vpnProjectID, "--multi", "--skip-vpn-test"}, flags...)...)
	require.Equalf(f.t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	return server
}

func TestVpnUpMulti_ConnectsProjectsNextToEachOther(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	first := f.handleVpnProject()
	second := f.handleVpnProjectIn(vpnProjectID2, 2)
	f.seedVpnKey()
	f.Wg.SetUp("zerops")

	resFirst := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")
	resSecond := f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi")

	require.Equalf(t, 0, resFirst.ExitCode, "stderr=%q", resFirst.Stderr)
	require.Equalf(t, 0, resSecond.ExitCode, "stderr=%q", resSecond.Stderr)
	assert.ElementsMatch(t, []string{"zerops", vpnTunnel1, vpnTunnel2}, f.Wg.Up())
	assert.Equal(t, []string{"wg-quick up " + f.Wg.TunnelPath(vpnTunnel1), "wg-quick up " + f.Wg.TunnelPath(vpnTunnel2)}, f.Wg.Calls())
	assert.Contains(t, resFirst.Stderr, "<service>.zone1.zerops-project")
	assert.Contains(t, resSecond.Stderr, "<service>.zone2.zerops-project")

	assert.NotEqual(t, vpnPrivateKey, f.tunnelKey(vpnTunnel1))
	assert.Equal(t, []string{"POST " + publicKeyOf(t, f.tunnelKey(vpnTunnel1))}, first.Requests())
	assert.Equal(t, []string{"POST " + publicKeyOf(t, f.tunnelKey(vpnTunnel2))}, second.Requests())
	keys := f.LoadStorage().ProjectVpnKeyRegistry
	require.Len(t, keys, 1)
	assert.Equal(t, vpnPrivateKey, keys[vpnProjectID].Key)
}

func TestVpnUpMulti_LeavesATunnelThatWorks(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.upMulti()
	// logout of an older zcli empties cli.data and leaves the tunnel up.
	f.SeedLogin("personal")

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "VPN of vpn-project-1 is already connected")
	assert.Equal(t, []string{"wg-quick up " + f.Wg.TunnelPath(vpnTunnel1)}, f.Wg.Calls())
	assert.Len(t, server.Requests(), 1)
}

// A tunnel that sudo or another user started has its config with the key in another directory. zcli makes no key and writes no file for it.
func TestVpnUpMulti_TunnelOfAnotherUser(t *testing.T) {
	requireShell(t)
	t.Run("its names work", func(t *testing.T) {
		f := newFixture(t)
		server := f.upMulti()
		require.NoError(t, os.Remove(f.Wg.TunnelPath(vpnTunnel1)))

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Contains(t, res.Stderr, "VPN of vpn-project-1 is already connected")
		assert.Contains(t, res.Stderr, "VPN of vpn-project-1 was connected by another user of this computer or by sudo.")
		assert.Len(t, server.Requests(), 1)
		assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel1))
		assert.Equal(t, []string{vpnTunnel1}, f.Wg.Up())
	})
	t.Run("its names do not work", func(t *testing.T) {
		f := newFixture(t)
		server := f.upMulti()
		require.NoError(t, os.Remove(f.Wg.TunnelPath(vpnTunnel1)))
		f.Wg.Silence(vpnTunnel1)

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

		assert.Equal(t, 1, res.ExitCode)
		assert.Contains(t, res.Stderr, "VPN "+vpnTunnel1+" is connected, but this user cannot read its config.")
		assert.Len(t, server.Requests(), 1)
		assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	})
}

func TestVpnUpMulti_RestartsATunnelThatDoesNotAnswerWithTheSameKey(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	key := f.tunnelKey(vpnTunnel1)
	f.Wg.Silence(vpnTunnel1)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "does not work, so zcli starts it again")
	path := f.Wg.TunnelPath(vpnTunnel1)
	assert.Equal(t, []string{"wg-quick up " + path, "wg-quick down " + path, "wg-quick up " + path}, f.Wg.Calls())
	assert.Equal(t, key, f.tunnelKey(vpnTunnel1))
}

func TestVpnUpMulti_SetsUpTheNamesThatWereSkipped(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti("--skip-dns-setup")
	path := f.Wg.TunnelPath(vpnTunnel1)
	require.Contains(t, f.readFile(path), `"dnsSetup":false`)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "gets new settings")
	assert.Equal(t, []string{"wg-quick up " + path, "wg-quick down " + path, "wg-quick up " + path}, f.Wg.Calls())
	assert.Contains(t, f.readFile(path), `"dnsSetup":true`)
}

func TestVpnUpMulti_NewMtuGetsNewSettings(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	path := f.Wg.TunnelPath(vpnTunnel1)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--mtu", "1280")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "gets new settings")
	assert.Contains(t, f.readFile(path), "MTU = 1280\n")
}

func TestVpnUpMulti_StartsADeadTunnelAgain(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	key := f.tunnelKey(vpnTunnel1)
	f.Wg.Kill(vpnTunnel1)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, key, f.tunnelKey(vpnTunnel1))
	calls := f.Wg.Calls()
	assert.NotContains(t, calls, "wg-quick down "+f.Wg.TunnelPath(vpnTunnel1))
	assert.Contains(t, strings.Join(calls, "\n"), "sudo -- ")
}

func TestVpnUpMulti_KeepsTheKeyWhenTheVpnDoesNotStart(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.SeedLogin("personal")
	f.Wg.FailUp()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	assert.Equal(t, 1, res.ExitCode)
	assert.Equal(t, []string{"POST " + publicKeyOf(t, f.tunnelKey(vpnTunnel1))}, server.Requests())
}

func TestVpnUpMulti_DisconnectsTheTunnelOfADeletedProjectWithTheSameNetwork(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	require.NoError(t, os.Rename(f.Wg.TunnelPath(vpnTunnel1), f.Wg.TunnelPath(vpnTunnel2)))
	require.NoError(t, os.Rename(filepath.Join(f.Wg.stateDir, vpnTunnel1), filepath.Join(f.Wg.stateDir, vpnTunnel2)))

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "VPN of vpn-project-1 disconnected")
	assert.Equal(t, []string{vpnTunnel1}, f.Wg.Up())
}

// The new key is saved before the tunnel of the deleted project goes down, so a failed take-down costs no key.
func TestVpnUpMulti_KeepsTheKeyWhenTheTunnelOfADeletedProjectStays(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.upMulti()
	require.NoError(t, os.Rename(f.Wg.TunnelPath(vpnTunnel1), f.Wg.TunnelPath(vpnTunnel2)))
	require.NoError(t, os.Rename(filepath.Join(f.Wg.stateDir, vpnTunnel1), filepath.Join(f.Wg.stateDir, vpnTunnel2)))
	f.Wg.FailDown()

	first := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")
	second := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	assert.Equal(t, 1, first.ExitCode)
	assert.Contains(t, first.Stderr, "could not be disconnected")
	assert.FileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	assert.Equal(t, 1, second.ExitCode)
	requests := server.Requests()
	require.Len(t, requests, 3)
	assert.Equal(t, requests[1], requests[2])
	assert.Equal(t, []string{vpnTunnel2}, f.Wg.Up())
}

func TestVpnUpMulti_RegistersNoKeyWithoutWireGuard(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.SeedLogin("personal")
	t.Setenv("PATH", t.TempDir())

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	assert.Equal(t, 1, res.ExitCode)
	assert.Empty(t, server.Requests())
}

func TestVpnUpMulti_WaitsForAnotherZcli(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.SeedLogin("personal")
	unlock, err := wg.LockTunnels(t.Context(), filepath.Dir(f.Wg.ConfigPath), func() {})
	require.NoError(t, err)
	time.AfterFunc(300*time.Millisecond, unlock)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "Another zcli command is changing the VPNs of this computer")
}

func TestVpnUpMulti_FromEnvironmentAndConfigFile(t *testing.T) {
	requireShell(t)
	// Only a typed --multi counts, so a script keeps the short names of the project it connects.
	t.Run("ZEROPS_MULTI does not count", func(t *testing.T) {
		f := newFixture(t)
		f.handleVpnProject()
		f.SeedLogin("personal")
		t.Setenv("ZEROPS_MULTI", "true")

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	})
	t.Run("multi in the config file does not count", func(t *testing.T) {
		f := newFixture(t)
		f.handleVpnProject()
		f.SeedLogin("personal")
		require.NoError(t, os.WriteFile(os.Getenv(constants.CliZcliYamlFilePathEnvVar), []byte("multi: true\n"), 0o600))

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	})
	t.Run("--multi=false over the config file", func(t *testing.T) {
		f := newFixture(t)
		f.handleVpnProject()
		f.SeedLogin("personal")
		require.NoError(t, os.WriteFile(os.Getenv(constants.CliZcliYamlFilePathEnvVar), []byte("multi: true\n"), 0o600))

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test", "--multi=false")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	})
}

func TestVpnUp_NamesTheTunnelThatTakesTheTraffic(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.FailPing()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "zcli vpn down "+vpnTunnel1)
	assert.Equal(t, []string{"zerops", vpnTunnel1}, f.Wg.Up())
}

func TestVpnDown_TunnelByNameOrProjectSignedOut(t *testing.T) {
	requireShell(t)
	for _, target := range []string{vpnTunnel1, vpnProjectID} {
		t.Run(target, func(t *testing.T) {
			f := newFixture(t)
			f.upMulti()
			f.Wg.SetUp("zerops")
			f.seedData(cliStorage.Data{})

			res := f.Run("vpn", "down", "--", target)

			require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			assert.Contains(t, res.Stderr, "VPN of vpn-project-1 disconnected")
			assert.Equal(t, []string{"zerops"}, f.Wg.Up())
			assert.NotEmpty(t, f.tunnelKey(vpnTunnel1))
		})
	}
}

func TestVpnDown_TunnelThatIsNotConnectedNeedsNoWgQuick(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	// After a restart only the file is left.
	require.NoError(t, os.Remove(filepath.Join(f.Wg.stateDir, vpnTunnel1)))

	res := f.Run("vpn", "down", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "is not connected")
	assert.Len(t, f.Wg.Calls(), 1)
}

func TestVpnDown_UnknownTunnel(t *testing.T) {
	f := newFixture(t)

	res := f.Run("vpn", "down", "zerops-00000000")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "No VPN with the name or project ID zerops-00000000 is connected")
}

func TestVpnDown_WithoutArgumentNamesTheTunnels(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()

	res := f.Run("vpn", "down")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, vpnTunnel1)
	assert.Equal(t, []string{vpnTunnel1}, f.Wg.Up())
}

func TestVpnDown_NameOfTheZeropsVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.Wg.SetUp("zerops", vpnTunnel2)

	both := f.Run("vpn", "down", "zerops", "--all")
	res := f.Run("vpn", "down", "zerops")

	assert.Equal(t, 1, both.ExitCode)
	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{vpnTunnel2}, f.Wg.Up())
}

func TestVpnDown_All(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	f.Wg.SetUp("zerops", vpnTunnel2)

	res := f.Run("vpn", "down", "--all")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Empty(t, f.Wg.Up())
	assert.FileExists(t, f.Wg.TunnelPath(vpnTunnel1))
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel2))
}

func TestVpnUpMulti_SaysWhichHalfOfTheCheckFails(t *testing.T) {
	requireShell(t)
	t.Run("the project does not answer", func(t *testing.T) {
		f := newFixture(t)
		f.upMulti()
		f.Wg.Silence(vpnTunnel1)
		require.Equal(t, 0, f.Run("vpn", "down", vpnTunnel1).ExitCode)

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Contains(t, res.Stderr, "does not answer. This network may block WireGuard (UDP to 198.51.100.7:51820)")
		assert.NotContains(t, res.Stderr, "Services of")
	})
	t.Run("the system finds no names", func(t *testing.T) {
		f := newFixture(t)
		f.handleVpnProject()
		f.SeedLogin("personal")
		f.Wg.NoNames()

		res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi")

		require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
		assert.Contains(t, res.Stderr, "core.zone1.zerops-project does not resolve on this computer. The project's DNS server is fda0:5ef:1:c0de::1")
	})
}

func TestVpnUpMulti_WarnsWhenItsAddressIsAServiceOfTheNeighbour(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	// Project 1 gave this computer 10.4.8.3 from its client network, which is the service network of project 2.
	f.Wg.ReverseNames = map[netip.Addr]string{netip.MustParseAddr("10.4.8.3"): "db.zerops."}

	res := f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "10.4.8.3 is an address of this computer and also of db.zone2.zerops-project in project vpn-project-2. Connect to that service over IPv6")
}

func TestVpnUpMulti_RefusesANetworkThatAnotherTunnelRoutes(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	second := f.handleVpnProjectIn(vpnProjectID2, 2)
	second.ipv4Network = 1

	res := f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "Network 10.4.4.0/22 already leads to VPN of vpn-project-1. Disconnect it first: zcli vpn down "+vpnTunnel1)
	assert.Equal(t, []string{vpnTunnel1}, f.Wg.Up())
	assertKeyRemovedAgain(t, second)
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel2))
}

// Two projects can have the same IPv4 network. Next to each other, the traffic of one would reach the other.
func TestVpnUpMulti_RefusesTheNetworkOfTheZeropsVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	second := f.handleVpnProjectIn(vpnProjectID2, 2)
	second.ipv4Network = 1
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "Network 10.4.4.0/22 already leads to VPN of vpn-project-1. Disconnect it first: zcli vpn down zerops")
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	assertKeyRemovedAgain(t, second)
	assert.NoFileExists(t, f.Wg.TunnelPath(vpnTunnel2))
}

func TestVpnUp_RefusesTheNetworkOfATunnel(t *testing.T) {
	requireShell(t)
	for _, foreign := range []bool{false, true} {
		t.Run(fmt.Sprintf("config of another user %v", foreign), func(t *testing.T) {
			f := newFixture(t)
			first := f.handleVpnProject()
			second := f.handleVpnProjectIn(vpnProjectID2, 2)
			second.ipv4Network = 1
			f.SeedLogin("personal")
			require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)
			label := "VPN of vpn-project-2"
			if foreign {
				require.NoError(t, os.Remove(f.Wg.TunnelPath(vpnTunnel2)))
				label = "VPN " + vpnTunnel2
			}

			res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test")

			assert.Equal(t, 1, res.ExitCode)
			assert.Contains(t, res.Stderr, "Network 10.4.4.0/22 already leads to "+label+". Disconnect it first: zcli vpn down "+vpnTunnel2)
			assert.Equal(t, []string{vpnTunnel2}, f.Wg.Up())
			assertKeyRemovedAgain(t, first)
			assert.NotContains(t, f.LoadStorage().ProjectVpnKeyRegistry, uuid.ProjectId(vpnProjectID))
		})
	}
}

func TestVpnUp_WarnsWhenItsAddressIsAServiceOfATunnel(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)
	// Project 1 gives this computer 10.4.8.3 from its client network, which is the service network of project 2.
	f.Wg.ReverseNames = map[netip.Addr]string{netip.MustParseAddr("10.4.8.3"): "db.zerops."}

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "10.4.8.3 is an address of this computer and also of db.zone2.zerops-project in project vpn-project-2. Connect to that service over IPv6")
}

// assertKeyRemovedAgain checks that the key registered by the refused vpn up was removed at Zerops.
func assertKeyRemovedAgain(t *testing.T, server *vpnServer) {
	t.Helper()
	requests := server.Requests()
	require.Len(t, requests, 2)
	assert.Equal(t, "DELETE "+strings.TrimPrefix(requests[0], "POST "), requests[1])
}

func TestVpnDown_ProjectIdTakesDownTheZeropsVpnOfThatProject(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)

	other := f.Run("vpn", "down", vpnProjectID2)
	own := f.Run("vpn", "down", vpnProjectID)

	require.Equalf(t, 0, other.ExitCode, "stderr=%q", other.Stderr)
	require.Equalf(t, 0, own.ExitCode, "stderr=%q", own.Stderr)
	assert.Empty(t, f.Wg.Up())
}

func TestVpnDown_NamesWhoStaysConnected(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)

	res := f.Run("vpn", "down")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "Still connected: "+vpnTunnel2+" (vpn-project-2). To disconnect all, run zcli vpn down --all.")
	assert.Equal(t, []string{vpnTunnel2}, f.Wg.Up())
}

// A tunnel that sudo started has its config beside the others, but only root can read it.
func TestVpnDown_TunnelWhoseConfigThisUserCannotRead(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	require.NoError(t, os.Chmod(f.Wg.TunnelPath(vpnTunnel1), 0))

	res := f.Run("vpn", "down", vpnTunnel1)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Empty(t, f.Wg.Up())
	assert.FileExists(t, f.Wg.TunnelPath(vpnTunnel1))
}

// wg-quick down reads the config of the running tunnel to know what to remove, so the new config is written only after the take-down.
func TestVpnUpMulti_KeepsTheConfigWhenTheTakeDownFails(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.upMulti()
	path := f.Wg.TunnelPath(vpnTunnel1)
	f.Wg.FailDown()

	refused := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--mtu", "1280")
	again := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--mtu", "1280")

	assert.Equal(t, 1, refused.ExitCode)
	assert.Contains(t, refused.Stderr, "VPN of vpn-project-1 could not be disconnected")
	assert.Contains(t, f.readFile(path), "MTU = 1420\n")
	assert.Contains(t, again.Stderr, "gets new settings")
	assert.NotContains(t, again.Stderr, "already connected")
}

func TestVpnUp_AsksAboutAProjectThatIsAlreadyNextToIt(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID2, "--multi", "--skip-vpn-test").ExitCode)

	res := f.Run("vpn", "up", "--project-id", vpnProjectID2)

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "vpn-project-2 is already connected next to vpn-project-1. To make names such as db.zerops lead to vpn-project-2, add --auto-disconnect.")
}

func TestVpnUp_RefusesMultiWithAutoDisconnect(t *testing.T) {
	f := newFixture(t)
	f.handleVpnProject()
	f.SeedLogin("personal")

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--multi", "--auto-disconnect")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "Use either --multi or --auto-disconnect, not both.")
}

func TestVpnDown_RefusesAnEmptyTarget(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.SeedLogin("personal")
	f.Wg.SetUp("zerops")

	res := f.Run("vpn", "down", "")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "Name a VPN or a project ID, or use --all.")
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
}

func TestVpnDown_AllWithNothingConnected(t *testing.T) {
	f := newFixture(t)

	res := f.Run("vpn", "down", "--all")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "No VPN is connected.")
}
