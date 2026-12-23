package cmd

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

const (
	vpnProjectID  = "Vb8nQ2xRk4sTzL7mPq1wYa"
	vpnProjectID2 = "Kq7wN3zXp5RtY2mLb8vCdE"
	vpnClientID   = "Hc3kW9pLm2QxT7vZr5nB1g"
	vpnPrivateKey = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="
)

// vpnServer answers a project and its VPN endpoints, and keeps the public keys registered at the project.
// Like Zerops, it gives each key an address of its own.
type vpnServer struct {
	lock    sync.Mutex
	network int
	// ipv4Network is the number of the IPv4 networks, if they are not those of network.
	ipv4Network int
	requests    []string
	keys        map[string]int
	refusal     func(w http.ResponseWriter)
}

// Refuse makes every later DELETE of a key fail with the given error code.
func (s *vpnServer) Refuse(status int, code string) {
	s.refusal = func(w http.ResponseWriter) {
		writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": code}})
	}
}

func (f *fixture) handleVpnProject() *vpnServer {
	return f.handleVpnProjectIn(vpnProjectID, 1)
}

// handleVpnProjectIn answers the project with the given ID in its own networks, numbered by network.
func (f *fixture) handleVpnProjectIn(projectID string, network int) *vpnServer {
	s := &vpnServer{keys: map[string]int{}, network: network, ipv4Network: network}
	f.HandleJSON(
		"/api/rest/public/project/"+projectID,
		http.StatusOK,
		map[string]any{
			"id":         projectID,
			"clientId":   vpnClientID,
			"name":       fmt.Sprintf("vpn-project-%d", network),
			"mode":       "LIGHT",
			"status":     "ACTIVE",
			"created":    "2024-01-01T00:00:00.000Z",
			"lastUpdate": "2024-01-01T00:00:00.000Z",
			"tagList":    []string{},
			"publicZone": fmt.Sprintf("zone%d.prg1.zerops.app", network),
		},
	)
	f.Mux.HandleFunc("/api/rest/public/project/"+projectID+"/vpn", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			PublicKey string `json:"publicKey"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.lock.Lock()
		defer s.lock.Unlock()
		s.requests = append(s.requests, r.Method+" "+in.PublicKey)
		switch r.Method {
		case http.MethodPost:
			if _, ok := s.keys[in.PublicKey]; !ok {
				s.keys[in.PublicKey] = len(s.keys) + 3
			}
			writeJSON(w, http.StatusOK, vpnSettingsBody(s.network, s.ipv4Network, s.keys[in.PublicKey]))
		case http.MethodDelete:
			if s.refusal != nil {
				s.refusal(w)
				return
			}
			delete(s.keys, in.PublicKey)
			writeJSON(w, http.StatusOK, map[string]any{"success": true})
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	return s
}

func (s *vpnServer) Requests() []string {
	s.lock.Lock()
	defer s.lock.Unlock()
	return append([]string(nil), s.requests...)
}

// vpnSettingsBody is what Zerops answers for a key. Project n has its services in 10.4.4n.0/22 and its VPN clients in the next block.
func vpnSettingsBody(n, ipv4n, address int) map[string]any {
	return map[string]any{
		"project": map[string]any{
			"publicKey": "c2VydmVyLXB1YmxpYy1rZXktZm9yLXRlc3RzLW9ubHk=",
			"ipv4": map[string]any{
				"network":        map[string]any{"network": fmt.Sprintf("10.4.%d.0/22", 4*ipv4n), "gateway": fmt.Sprintf("10.4.%d.1", 4*ipv4n)},
				"sharedEndpoint": "198.51.100.7:51820",
				"endpoint":       "198.51.100.7:51820",
			},
			"ipv6": map[string]any{
				"network":        map[string]any{"network": fmt.Sprintf("fda0:5ef:%d:c0de::/64", n), "gateway": fmt.Sprintf("fda0:5ef:%d:c0de::1", n)},
				"sharedEndpoint": "",
				"endpoint":       "",
			},
		},
		"peer": map[string]any{
			"publicKey": "",
			"ipv4": map[string]any{
				"network":           map[string]any{"network": fmt.Sprintf("10.4.%d.0/22", 4*ipv4n+4), "gateway": fmt.Sprintf("10.4.%d.1", 4*ipv4n+4)},
				"assignedIpAddress": fmt.Sprintf("10.4.%d.%d", 4*ipv4n+4, address),
			},
			"ipv6": map[string]any{
				"network":           map[string]any{"network": fmt.Sprintf("fda0:5ef:%d:beef::/64", n), "gateway": fmt.Sprintf("fda0:5ef:%d:beef::1", n)},
				"assignedIpAddress": fmt.Sprintf("fda0:5ef:%d:beef::%d", n, address),
			},
			"setup":        "",
			"setupLinux":   "",
			"setupMacOS":   "",
			"setupWindows": "",
		},
	}
}

func publicKeyOf(t *testing.T, privateKey string) string {
	t.Helper()
	key, err := wgtypes.ParseKey(privateKey)
	require.NoError(t, err)
	return key.PublicKey().String()
}

// seedVpnKey is a login with the VPN key a previous vpn up saved for the project.
func (f *fixture) seedVpnKey() {
	f.seedData(cliStorage.Data{
		Token: "personal",
		ProjectVpnKeyRegistry: map[uuid.ProjectId]entity.VpnKey{
			vpnProjectID: {Key: vpnPrivateKey, ProjectId: vpnProjectID, CreatedAt: time.Now()},
		},
	})
}

func (f *fixture) readFile(path string) string {
	f.t.Helper()
	b, err := os.ReadFile(path)
	require.NoError(f.t, err)
	return string(b)
}

func TestVpnUp_ConnectsWithSavedKey(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.seedVpnKey()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"POST " + publicKeyOf(t, vpnPrivateKey)}, server.Requests())
	assert.Equal(t, []string{"wg-quick up " + f.Wg.ConfigPath, "ping -n -c 1 logger.core.zerops"}, f.Wg.Calls())
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	config := f.readFile(f.Wg.ConfigPath)
	assert.Contains(t, config, "PrivateKey = "+vpnPrivateKey+"\n")
	assert.Contains(t, config, "Endpoint = 198.51.100.7:51820\n")
	assert.Contains(t, res.Stderr, "VPN config saved")
	assert.Contains(t, res.Stderr, "VPN connected")
	assert.NotContains(t, res.Stderr, "VPN private key created")
	assert.Empty(t, res.Stdout)
}

func TestVpnUp_CreatesAndSavesKey(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.SeedLogin("personal")

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "VPN private key created")
	saved := f.LoadStorage().ProjectVpnKeyRegistry
	require.Len(t, saved, 1)
	key := saved[vpnProjectID].Key
	assert.Equal(t, []string{"POST " + publicKeyOf(t, key)}, server.Requests())
	assert.Contains(t, f.readFile(f.Wg.ConfigPath), "PrivateKey = "+key+"\n")
	assert.Equal(t, []string{"wg-quick up " + f.Wg.ConfigPath}, f.Wg.Calls())
}

func TestVpnUp_AsksBeforeDisconnectingTheActiveVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.seedVpnKey()
	f.Wg.SetUp("zerops")

	res := f.Run("vpn", "up", "--project-id", vpnProjectID)

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "there is no terminal to ask about it")
	assert.Empty(t, server.Requests())
	assert.Empty(t, f.Wg.Calls())
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
}

func TestVpnUp_AutoDisconnect(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.seedVpnKey()
	f.Wg.SetUp("zerops")

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--auto-disconnect", "--skip-vpn-test")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"wg-quick down " + f.Wg.ConfigPath, "wg-quick up " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.Contains(t, res.Stderr, "VPN disconnected")
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
}

func TestVpnUp_SkipDnsSetup(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.seedVpnKey()

	res := f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-dns-setup")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"wg-quick up " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.NotContains(t, f.readFile(f.Wg.ConfigPath), "PostUp")
}

func TestVpnDown_DisconnectsTheVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.SeedLogin("personal")
	f.Wg.SetUp("zerops")

	res := f.Run("vpn", "down")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"wg-quick down " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.Contains(t, res.Stderr, "VPN disconnected")
	assert.Empty(t, f.Wg.Up())
}

func TestVpnDown_WithoutVpnFailsWithTheWordsOfWgQuick(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.SeedLogin("personal")

	res := f.Run("vpn", "down")

	assert.Equal(t, 1, res.ExitCode)
	assert.Contains(t, res.Stderr, "is not a WireGuard interface")
	assert.NotContains(t, res.Stderr, "VPN disconnected")
}

func TestVpnClear_DisconnectsAndRemovesTheKey(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.seedVpnKey()
	f.Wg.SetUp("zerops")

	res := f.Run("vpn", "clear", "--project-id", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"wg-quick down " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.Equal(t, []string{"DELETE " + publicKeyOf(t, vpnPrivateKey)}, server.Requests())
	assert.Empty(t, f.LoadStorage().ProjectVpnKeyRegistry)
	assert.Empty(t, f.Wg.Up())
}

func TestVpnClear_RemovesTheKeyAlsoWithoutVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.seedVpnKey()

	res := f.Run("vpn", "clear", "--project-id", vpnProjectID)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Empty(t, f.Wg.Calls())
	assert.Equal(t, []string{"DELETE " + publicKeyOf(t, vpnPrivateKey)}, server.Requests())
	assert.Empty(t, f.LoadStorage().ProjectVpnKeyRegistry)
}

func TestVpnClear_LeavesTheVpnOfAnotherProject(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	other := f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "config", "--project-id", vpnProjectID2, "--output", t.TempDir()+"/other.conf").ExitCode)
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)

	res := f.Run("vpn", "clear", "--project-id", vpnProjectID2)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"zerops"}, f.Wg.Up())
	assert.Len(t, other.Requests(), 2)
	assert.NotContains(t, f.LoadStorage().ProjectVpnKeyRegistry, uuid.ProjectId(vpnProjectID2))
	assert.Contains(t, f.LoadStorage().ProjectVpnKeyRegistry, uuid.ProjectId(vpnProjectID))
}

func TestVpnUp_NamesTheConnectedProject(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.handleVpnProjectIn(vpnProjectID2, 2)
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)

	other := f.Run("vpn", "up", "--project-id", vpnProjectID2)
	same := f.Run("vpn", "up", "--project-id", vpnProjectID)

	assert.Equal(t, 1, other.ExitCode)
	assert.Contains(t, other.Stderr, "VPN of vpn-project-1 is active, and there is no terminal to ask about it. Add --multi to connect vpn-project-2 next to it")
	assert.Equal(t, 1, same.ExitCode)
	assert.Contains(t, same.Stderr, "VPN of vpn-project-1 is already active. To connect it again, add --auto-disconnect.")
}

func TestVpnConfig_WritesTheFileWithoutConnecting(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	server := f.handleVpnProject()
	f.seedVpnKey()
	output := t.TempDir() + "/out.conf"

	res := f.Run("vpn", "config", "--project-id", vpnProjectID, "--output", output)

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"POST " + publicKeyOf(t, vpnPrivateKey)}, server.Requests())
	assert.Contains(t, f.readFile(output), "PrivateKey = "+vpnPrivateKey+"\n")
	assert.Empty(t, f.Wg.Calls())
}

func TestLogout_DisconnectsTheVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleLogout()
	f.SeedLogin("personal")
	f.Wg.SetUp("zerops")

	res := f.Run("logout")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Equal(t, []string{"wg-quick down " + f.Wg.ConfigPath}, f.Wg.Calls())
	assert.Empty(t, f.Wg.Up())
}

func TestRootCommand_SaysWhetherTheVpnIsActive(t *testing.T) {
	f := newFixture(t)
	f.handleUserInfo("personal")
	f.SeedLogin("personal")

	off := f.Run()
	f.Wg.SetUp("zerops")
	on := f.Run()

	require.Equalf(t, 0, off.ExitCode, "stderr=%q", off.Stderr)
	assert.Contains(t, off.Stdout, "VPN connection is not active")
	assert.Contains(t, on.Stdout, "VPN connection is active")
}

func TestVpnStatus_LongNamesOfTheZeropsVpn(t *testing.T) {
	requireShell(t)
	f := newFixture(t)
	f.handleVpnProject()
	f.SeedLogin("personal")
	require.Equal(t, 0, f.Run("vpn", "up", "--project-id", vpnProjectID, "--skip-vpn-test").ExitCode)

	res := f.Run("vpn", "status")

	require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
	assert.Contains(t, res.Stderr, "Short names, such as db.zerops, reach services of vpn-project-1.")
	assert.Contains(t, res.Stderr, "Services of vpn-project-1 also have long names, which always lead to vpn-project-1: <service>.zone1.zerops-project")
}
