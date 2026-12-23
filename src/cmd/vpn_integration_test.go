package cmd

import (
	"encoding/json"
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
	vpnClientID   = "Hc3kW9pLm2QxT7vZr5nB1g"
	vpnPrivateKey = "AQIDBAUGBwgJCgsMDQ4PEBESExQVFhcYGRobHB0eHyA="
)

// vpnServer answers the project and its VPN endpoints, and keeps the public keys registered at the project.
type vpnServer struct {
	lock     sync.Mutex
	requests []string
	keys     map[string]bool
}

func (f *fixture) handleVpnProject() *vpnServer {
	s := &vpnServer{keys: map[string]bool{}}
	f.HandleJSON(
		"/api/rest/public/project/"+vpnProjectID,
		http.StatusOK,
		map[string]any{
			"id":         vpnProjectID,
			"clientId":   vpnClientID,
			"name":       "vpn-project",
			"mode":       "LIGHT",
			"status":     "ACTIVE",
			"created":    "2024-01-01T00:00:00.000Z",
			"lastUpdate": "2024-01-01T00:00:00.000Z",
			"tagList":    []string{},
		},
	)
	f.Mux.HandleFunc("/api/rest/public/project/"+vpnProjectID+"/vpn", func(w http.ResponseWriter, r *http.Request) {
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
			s.keys[in.PublicKey] = true
			writeJSON(w, http.StatusOK, vpnSettingsBody())
		case http.MethodDelete:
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

func vpnSettingsBody() map[string]any {
	return map[string]any{
		"project": map[string]any{
			"publicKey": "c2VydmVyLXB1YmxpYy1rZXktZm9yLXRlc3RzLW9ubHk=",
			"ipv4": map[string]any{
				"network":        map[string]any{"network": "10.4.4.0/22", "gateway": "10.4.4.1"},
				"sharedEndpoint": "198.51.100.7:51820",
				"endpoint":       "198.51.100.7:51820",
			},
			"ipv6": map[string]any{
				"network":        map[string]any{"network": "fda0:5ef:1:c0de::/64", "gateway": "fda0:5ef:1:c0de::1"},
				"sharedEndpoint": "",
				"endpoint":       "",
			},
		},
		"peer": map[string]any{
			"publicKey": "",
			"ipv4": map[string]any{
				"network":           map[string]any{"network": "10.4.8.0/22", "gateway": "10.4.8.1"},
				"assignedIpAddress": "10.4.8.3",
			},
			"ipv6": map[string]any{
				"network":           map[string]any{"network": "fda0:5ef:1:beef::/64", "gateway": "fda0:5ef:1:beef::1"},
				"assignedIpAddress": "fda0:5ef:1:beef::3",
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
	assert.Equal(t, []string{"wg-quick up " + f.Wg.ConfigPath, "ping -c 1 logger.core.zerops"}, f.Wg.Calls())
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
	assert.Contains(t, res.Stderr, "allowed only in interactive terminal")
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
	assert.Contains(t, res.Stderr, "vpn down:")
	assert.Equal(t, []string{"DELETE " + publicKeyOf(t, vpnPrivateKey)}, server.Requests())
	assert.Empty(t, f.LoadStorage().ProjectVpnKeyRegistry)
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
