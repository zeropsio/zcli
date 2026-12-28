//go:build !windows

package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

const (
	clearProjectOne = "IYUfF1PBWgeiuh-ICH0lyQ"
	clearProjectTwo = "Y2xpLXRlc3QtcHJvamVjdA"
)

// TestVpnClear_OtherProjectStaysConnected connects project-1 by writing its config with the addresses of the loopback, which this computer has.
// The calls file holds the commands of the stand-in wg-quick and the keys removed at Zerops.
func TestVpnClear_OtherProjectStaysConnected(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	configPath := filepath.Join(dir, "zerops.conf")
	calls := filepath.Join(dir, "calls")
	t.Setenv(constants.CliWgConfigPathEnvVar, configPath)
	require.NoError(t, os.Mkdir(filepath.Join(dir, "bin"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bin", "wg-quick"), []byte("#!/bin/sh\necho \"wg-quick $1\" >> "+calls+"\n"), 0o700))
	t.Setenv("PATH", filepath.Join(dir, "bin")+":/usr/bin:/bin")
	readCalls := func() string {
		content, _ := os.ReadFile(calls)
		_ = os.Remove(calls)
		return string(content)
	}

	keys := map[uuid.ProjectId]entity.VpnKey{}
	for _, id := range []string{clearProjectOne, clearProjectTwo} {
		key, err := wgtypes.GeneratePrivateKey()
		require.NoError(t, err)
		keys[uuid.ProjectId(id)] = entity.VpnKey{ProjectId: uuid.ProjectId(id), Key: key.String()}
		project := map[string]any{
			"id": id, "clientId": pushClientID, "name": "project-" + id, "mode": "LIGHT", "status": "ACTIVE",
			"created": "2024-01-01T00:00:00.000Z", "lastUpdate": "2024-01-01T00:00:00.000Z", "tagList": []string{},
		}
		f.HandleJSON("/api/rest/public/project/"+id, 200, project)
		f.Mux.HandleFunc("/api/rest/public/project/"+id+"/vpn", func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodDelete {
				file, _ := os.OpenFile(calls, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
				_, _ = file.WriteString("remove key of project-" + id + "\n")
				_ = file.Close()
			}
			writeJSON(w, http.StatusOK, map[string]any{"success": true})
		})
	}
	seed := func(addresses string) {
		data, err := json.Marshal(cliStorage.Data{Token: "test-token", RegionData: f.Region, ProjectVpnKeyRegistry: keys})
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(f.DataPath, data, 0o600))
		config := "[Interface]\nPrivateKey = " + keys[clearProjectOne].Key + "\nAddress = " + addresses + "\n"
		require.NoError(t, os.WriteFile(configPath, []byte(config), 0o600))
	}

	seed("127.0.0.1/32")
	res := f.Run("vpn", "clear", "--project-id", clearProjectTwo)
	require.Equal(t, 0, res.ExitCode, res.Stderr)
	require.Contains(t, res.Stderr, "VPN of project "+clearProjectOne+" stays connected")
	require.Equal(t, "remove key of project-"+clearProjectTwo+"\n", readCalls())
	require.NotContains(t, f.LoadStorage().ProjectVpnKeyRegistry, uuid.ProjectId(clearProjectTwo))

	res = f.Run("vpn", "clear", "--project-id", clearProjectOne)
	require.Equal(t, 0, res.ExitCode, res.Stderr)
	require.Equal(t, "wg-quick down\nremove key of project-"+clearProjectOne+"\n", readCalls())

	// vpn config writes the file without connecting, so this computer does not have its addresses, and clear disconnects as before.
	seed("192.0.2.1/32, 2001:db8::1/128")
	res = f.Run("vpn", "clear", "--project-id", clearProjectTwo)
	require.Equal(t, 0, res.ExitCode, res.Stderr)
	require.Equal(t, "wg-quick down\nremove key of project-"+clearProjectTwo+"\n", readCalls())
}
