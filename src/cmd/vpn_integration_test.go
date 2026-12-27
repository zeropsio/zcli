//go:build !windows

package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gofrs/flock"
	"github.com/pkg/errors"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zerops-go/types/uuid"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

const (
	shopID = "IYUfF1PBWgeiuh-ICH0lyQ"
	blogID = "Y2xpLXRlc3QtcHJvamVjdA"
	twinID = "BUBslDB4Qs22uBme88B4Lw"

	shopName = "shop [" + shopID + "]"
	blogName = "blog [" + blogID + "]"
	twinName = "twin [" + twinID + "]"

	blogTunnel = "zerops-blogzone"
	twinTunnel = "zerops-twinzone"

	upShop    = "register shop key1\nwg-quick up zerops\nping logger.core.zerops\n"
	checkBlog = "check blogzone1.zerops-project\n"
)

// vpnFixture writes what zcli does to the calls file: the keys that it registers, the commands and the checks.
// Its wg-quick is a script that keeps a marker file for each connected tunnel. A file <tunnel>.stuck makes the down fail,
// and <tunnel>.dead stands for a tunnel on macOS whose process died. The config of the last down is in <tunnel>.down.
type vpnFixture struct {
	*fixture
	dir  string
	keys []string
	// failures is the number of the next checks of a --multi VPN that fail.
	failures int
}

func newVpnFixture(t *testing.T) *vpnFixture {
	t.Helper()
	f := &vpnFixture{fixture: newFixture(t), dir: t.TempDir()}
	t.Chdir(t.TempDir())
	t.Setenv(constants.CliWgConfigPathEnvVar, f.path("zerops.conf"))
	t.Setenv("PATH", f.path("bin")+":/usr/bin:/bin")
	require.NoError(t, os.Mkdir(f.path("bin"), 0o700))
	f.script("wg-quick", `name=$(basename "$2" .conf)
echo "wg-quick $1 $name" >> "$dir/calls"
case $1 in
up) touch "$dir/$name.up"; rm -f "$dir/$name.dead" ;;
down)
	cp "$2" "$dir/$name.down"
	[ ! -e "$dir/$name.stuck" ] || { echo "wg-quick: '$name' is stuck" >&2; exit 1; }
	{ [ ! -e "$dir/$name.dead" ] && rm "$dir/$name.up" 2>/dev/null; } || { echo "wg-quick: '$name' is not a WireGuard interface" >&2; exit 1; } ;;
esac`)
	f.script("resolvectl", "")
	f.script("ping", `for host; do :; done
echo "ping $host" >> "$dir/calls"`)

	names, check := vpnTunnelNames, checkVpn
	t.Cleanup(func() { vpnTunnelNames, checkVpn = names, check })
	vpnTunnelNames = func() ([]string, error) {
		markers, err := filepath.Glob(f.path("*.up"))
		for i, marker := range markers {
			markers[i] = strings.TrimSuffix(filepath.Base(marker), ".up")
		}
		slices.Sort(markers)
		return markers, err
	}
	checkVpn = func(_ context.Context, project wg.Project) error {
		f.log("check " + project.Domain)
		if f.failures > 0 {
			f.failures--
			return errors.New("no answer")
		}
		return nil
	}

	// The network of the VPN clients of shop is the network of the services of blog, which also happens in Zerops.
	f.handleProject(shopID, "shop", "10.1.0.0/22", "127.0.0.0/22")
	f.handleProject(blogID, "blog", "127.0.0.0/22", "10.2.0.0/22")
	f.handleProject(twinID, "twin", "10.1.0.0/22", "10.3.0.0/22")
	f.SeedLogin("test-token")
	return f
}

func (f *vpnFixture) path(name string) string {
	return filepath.Join(f.dir, name)
}

func (f *vpnFixture) read(name string) string {
	f.t.Helper()
	content, err := os.ReadFile(f.path(name))
	require.NoError(f.t, err)
	return string(content)
}

func (f *vpnFixture) script(name, body string) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(f.path("bin/"+name), []byte("#!/bin/sh\ndir="+f.dir+"\n"+body+"\n"), 0o700))
}

func (f *vpnFixture) log(call string) {
	file, err := os.OpenFile(f.path("calls"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err == nil {
		fmt.Fprintln(file, call)
		file.Close()
	}
}

// calls returns what zcli did since the last call.
func (f *vpnFixture) calls() string {
	content, _ := os.ReadFile(f.path("calls"))
	_ = os.Remove(f.path("calls"))
	return string(content)
}

// handleProject gives this computer the addresses of its loopback in every VPN, because zcli looks for the addresses of a connected VPN on the computer.
func (f *vpnFixture) handleProject(id, name, services, clients string) {
	f.HandleJSON("/api/rest/public/project/"+id, 200, map[string]any{
		"id": id, "clientId": pushClientID, "name": name, "publicZone": name + "zone1.prg1-zerops.zone", "mode": "LIGHT", "status": "ACTIVE",
		"created": "2024-01-01T00:00:00.000Z", "lastUpdate": "2024-01-01T00:00:00.000Z", "tagList": []string{},
	})
	f.Mux.HandleFunc("/api/rest/public/project/"+id+"/vpn", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			PublicKey string `json:"publicKey"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if !slices.Contains(f.keys, body.PublicKey) {
			f.keys = append(f.keys, body.PublicKey)
		}
		key := fmt.Sprintf("%s key%d", name, slices.Index(f.keys, body.PublicKey)+1)
		if r.Method == http.MethodDelete {
			f.log("remove " + key)
			writeJSON(w, http.StatusOK, map[string]any{"success": true})
			return
		}
		f.log("register " + key)
		network := func(network, gateway string) map[string]any {
			return map[string]any{"network": network, "gateway": gateway}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"project": map[string]any{
				"publicKey": "c2VydmVyLXB1YmxpYy1rZXktb2YtdGhlLXByb2plY3Q=",
				"ipv4":      map[string]any{"network": network(services, "10.1.0.1"), "sharedEndpoint": "192.0.2.1:51820"},
				"ipv6":      map[string]any{"network": network("fd00:1::/64", "fd00:1::1")},
			},
			"peer": map[string]any{
				"ipv4": map[string]any{"network": network(clients, ""), "assignedIpAddress": "127.0.0.1"},
				"ipv6": map[string]any{"network": network("::/64", ""), "assignedIpAddress": "::1"},
			},
		})
	})
}

func (f *vpnFixture) mustRun(args ...string) string {
	f.t.Helper()
	res := f.Run(args...)
	require.Equalf(f.t, 0, res.ExitCode, "zcli %v\n%s", args, res.Stderr)
	return res.Stdout + res.Stderr
}

func (f *vpnFixture) mustFail(args ...string) string {
	f.t.Helper()
	res := f.Run(args...)
	require.Equalf(f.t, 1, res.ExitCode, "zcli %v\n%s", args, res.Stderr)
	return res.Stdout + res.Stderr
}

func TestVpnUp_One(t *testing.T) {
	f := newVpnFixture(t)

	require.NotContains(t, f.mustRun("vpn", "up", shopID), "zerops-project")
	require.Equal(t, upShop, f.calls())

	require.Contains(t, f.mustFail("vpn", "up", shopID), "VPN of "+shopName+" is already connected. Add --auto-disconnect")
	require.Contains(t, f.mustFail("vpn", "up", blogID), "VPN of "+shopName+" is connected. Add --multi to connect "+blogName+" beside it")
	require.Empty(t, f.calls())

	f.mustRun("vpn", "up", blogID, "--auto-disconnect")
	require.Equal(t, "wg-quick down zerops\nregister blog key2\nwg-quick up zerops\nping logger.core.zerops\n", f.calls())

	require.NotContains(t, f.mustRun("vpn", "down"), "Still connected")
	require.Equal(t, "wg-quick down zerops\n", f.calls())
	require.Contains(t, f.mustFail("vpn", "down"), "'zerops' is not a WireGuard interface")
	configs, err := filepath.Glob(f.path("*.conf*"))
	require.NoError(t, err)
	require.Equal(t, []string{f.path("zerops.conf")}, configs)
}

func TestVpnUp_Multi(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	shopConfig := f.read("zerops.conf")
	f.calls()

	out := f.mustRun("vpn", "up", blogID, "--multi")
	require.Contains(t, out, "Services of "+blogName+" are called <service>.blogzone1.zerops-project")
	require.Equal(t, "register blog key2\nwg-quick up "+blogTunnel+"\n"+checkBlog, f.calls())
	require.Contains(t, f.read(blogTunnel+".conf"), "MTU = 1280\n")
	require.Equal(t, shopConfig, f.read("zerops.conf"))
	require.Len(t, f.LoadStorage().ProjectVpnKeyRegistry, 1)

	// A VPN that answers stays as it is, also with other flags.
	require.Contains(t, f.mustRun("vpn", "up", blogID, "--multi", "--mtu", "1400", "--skip-dns-setup"), "VPN of "+blogName+" is already connected")
	require.Equal(t, checkBlog, f.calls())
	require.Contains(t, f.mustRun("vpn", "up", shopID, "--multi"), "VPN of "+shopName+" is already connected without --multi")
	require.Equal(t, "ping logger.core.zerops\n", f.calls())

	f.failures = 1
	t.Setenv("ZEROPS_MTU", "1400")
	f.mustRun("vpn", "up", blogID, "--multi")
	reconnect := "register blog key2\nwg-quick down " + blogTunnel + "\nwg-quick up " + blogTunnel + "\n"
	require.Equal(t, checkBlog+reconnect+checkBlog, f.calls())
	require.Contains(t, f.read(blogTunnel+".conf"), "MTU = 1400\n")

	f.failures = 7
	require.Contains(t, f.mustFail("vpn", "up", blogID, "--multi"), "no answer")
	require.Equal(t, checkBlog+reconnect+strings.Repeat(checkBlog, 6), f.calls())

	// The config has the commands that remove the names, so it has to stay with the VPN.
	f.failures = 1
	config := f.read(blogTunnel + ".conf")
	require.NoError(t, os.WriteFile(f.path(blogTunnel+".stuck"), nil, 0o600))
	require.Contains(t, f.mustFail("vpn", "up", blogID, "--multi", "--skip-dns-setup"), "is stuck")
	require.Equal(t, config, f.read(blogTunnel+".conf"))
	require.NoError(t, os.Remove(f.path(blogTunnel+".stuck")))
	f.calls()

	require.NoError(t, os.WriteFile(f.path(blogTunnel+".dead"), nil, 0o600))
	f.mustRun("vpn", "down", blogID)
	require.Equal(t, "wg-quick down "+blogTunnel+"\nwg-quick up "+blogTunnel+"\nwg-quick down "+blogTunnel+"\n", f.calls())
}

func TestVpnUp_KeepsOtherFile(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "config", blogID, "--output", f.path(blogTunnel+".conf"))
	config := f.read(blogTunnel + ".conf")
	f.calls()

	require.Contains(t, f.mustFail("vpn", "up", blogID, "--multi"), "zCLI would overwrite "+f.path(blogTunnel+".conf"))
	require.Empty(t, f.calls())
	require.Equal(t, config, f.read(blogTunnel+".conf"))
}

// The two VPNs of one project have different keys, and neither command touches the other VPN.
func TestVpnUp_ProjectInBothVpns(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", blogID, "--multi")
	config := f.read(blogTunnel + ".conf")
	f.calls()

	f.mustRun("vpn", "up", blogID)
	require.Equal(t, "register blog key2\nwg-quick up zerops\nping logger.core.zerops\n", f.calls())
	f.mustRun("vpn", "up", shopID, "--auto-disconnect")
	require.Equal(t, "wg-quick down zerops\nregister shop key3\nwg-quick up zerops\nping logger.core.zerops\n", f.calls())
	require.Equal(t, config, f.read(blogTunnel+".conf"))

	f.script("ping", "exit 1")
	f.mustRun("vpn", "up", shopID, "--multi")
	require.Equal(t, "register shop key4\nwg-quick up zerops-shopzone\ncheck shopzone1.zerops-project\n", f.calls())
}

func TestVpn_OnlyTypedFlagsCount(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	f.calls()

	t.Setenv("ZEROPS_MULTI", "true")
	f.mustFail("vpn", "up", blogID)
	require.Contains(t, f.mustFail("vpn", "up", blogID, "--multi", "--auto-disconnect"), "Use either --multi or --auto-disconnect")
	require.Empty(t, f.calls())

	t.Setenv("ZEROPS_AUTODISCONNECT", "true")
	f.mustRun("vpn", "up", blogID, "--multi")
	require.NotContains(t, f.calls(), "wg-quick down")

	t.Setenv("ZEROPS_ALL", "true")
	f.mustRun("vpn", "down", blogID)
	require.Equal(t, "wg-quick down "+blogTunnel+"\n", f.calls())
}

func TestVpnUp_RefusesWrongRoutes(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	f.calls()

	for range 2 {
		require.Contains(t, f.mustFail("vpn", "up", twinID, "--multi"), "so has "+shopName+", which is connected. Disconnect that one using `zcli vpn down "+shopID+"`")
		require.Equal(t, "register twin key2\n", f.calls(), "the key is kept for the next try")
	}
	f.mustRun("vpn", "down")
	f.mustRun("vpn", "up", twinID, "--multi")
	f.calls()
	require.Contains(t, f.mustFail("vpn", "up", shopID), "`zcli vpn down "+twinID+"`")
	require.Equal(t, "register shop key1\n", f.calls())
}

// Another user or sudo connected the VPN, or another program has a tunnel with a similar name.
func TestVpn_OfSomebodyElse(t *testing.T) {
	f := newVpnFixture(t)
	require.NoError(t, os.WriteFile(f.path(blogTunnel+".up"), nil, 0o600))
	require.Regexp(t, `unknown +│ +│ +│ +│ unknown`, f.mustRun("vpn", "status"))
	require.Contains(t, f.mustFail("vpn", "up", blogID, "--multi"), "does not know the project")
	require.Contains(t, f.mustFail("vpn", "clear", blogID), "does not know the project")
	require.Contains(t, f.mustFail("vpn", "down", ""), "Connected: an unknown project")
	require.Empty(t, f.calls())

	f.mustRun("vpn", "up", shopID)
	f.mustRun("vpn", "up", twinID, "--auto-disconnect")
	f.calls()
	f.mustRun("logout")
	require.Equal(t, "wg-quick down zerops\n", f.calls())

	// Without the config of the other user, zcli still removes the names.
	f.SeedLogin("test-token")
	f.mustRun("vpn", "down", "--all")
	require.Equal(t, wg.DownConfig, f.read(blogTunnel+".down"))
	f.mustRun("vpn", "up", blogID, "--multi")
}

// The zone is a part of the commands that wg-quick runs as root.
func TestVpnUp_RefusesInvalidZone(t *testing.T) {
	f := newVpnFixture(t)
	f.handleProject("AAAAAAAAAAAAAAAAAAAAAA", "evilname'; id; '", "10.4.0.0/22", "10.5.0.0/22")

	require.Contains(t, f.mustFail("vpn", "up", "AAAAAAAAAAAAAAAAAAAAAA", "--multi"), "Invalid public zone")
	require.Empty(t, f.calls())
}

func TestVpn_WaitsForAnotherZcli(t *testing.T) {
	f := newVpnFixture(t)
	for _, args := range [][]string{{"vpn", "up", blogID, "--multi"}, {"vpn", "clear", blogID}} {
		lock := flock.New(f.path("zerops-multi.lock"))
		require.NoError(t, lock.Lock())
		time.AfterFunc(500*time.Millisecond, func() {
			f.log("unlock")
			_ = lock.Unlock()
		})

		require.Contains(t, f.mustRun(args...), "Waiting for another zcli")
		require.True(t, strings.HasPrefix(f.calls(), "unlock\n"))
	}
}

func TestVpnStatus(t *testing.T) {
	f := newVpnFixture(t)
	require.Contains(t, f.mustRun("vpn", "status"), "No VPN is connected")
	f.mustRun("vpn", "up", shopID)
	f.mustRun("vpn", "up", blogID, "--multi")

	// Without an answer from the API, the config still has the name of a --multi project.
	require.Regexp(t, blogID+` +│ blog +│ +│ <service>\.blogzone1\.zerops-project +│ connected`, f.mustRun("vpn", "status"))

	f.HandleJSON("/api/rest/public/user/client-list", 200, map[string]any{"total": 1, "list": []map[string]any{{
		"id": "00000000-0000-0000-0000-000000000001", "clientId": pushClientID, "userId": "00000000-0000-0000-0000-000000000002",
		"status": "ACTIVE", "roleCode": "ADMIN", "client": map[string]any{"id": pushClientID, "accountName": "Acme Org"},
	}}})
	f.HandleJSON("/api/rest/public/client/"+pushClientID+"/project", 200, map[string]any{"total": 1, "list": []map[string]any{{
		"id": shopID, "clientId": pushClientID, "name": "shop", "publicZone": "shopzone1.prg1-zerops.zone", "mode": "LIGHT", "status": "ACTIVE",
		"created": "2024-01-01T00:00:00.000Z", "lastUpdate": "2024-01-01T00:00:00.000Z", "tagList": []string{},
	}}})
	f.failures = 1
	f.script("ping", "for host; do :; done; [ $host = core.zerops ]")
	res := f.Run("vpn", "status")
	require.Regexp(t, shopID+` +│ shop +│ Acme Org +│ <service>\.zerops +│ connected`, res.Stdout)
	require.Regexp(t, blogID+` +│ blog +│ +│ <service>\.blogzone1\.zerops-project +│ does not answer`, res.Stdout)

	// Without names, there is nothing to ping.
	f.mustRun("vpn", "down", "--all")
	f.mustRun("vpn", "up", shopID, "--skip-dns-setup")
	require.Regexp(t, shopID+` +│ shop +│ Acme Org +│ +│ unknown`, f.mustRun("vpn", "status"))
}

func TestVpnDown_Several(t *testing.T) {
	f := newVpnFixture(t)
	require.Contains(t, f.mustFail("vpn", "down", shopID), "No VPN is connected")
	f.mustRun("vpn", "up", blogID, "--multi")
	f.mustRun("vpn", "up", twinID, "--multi")
	f.calls()

	for _, args := range [][]string{{"vpn", "down"}, {"vpn", "down", shopID}, {"vpn", "down", "blog"}, {"vpn", "down", blogTunnel}, {"vpn", "down", blogID, "--all"}} {
		require.Contains(t, f.mustFail(args...), "Pass the ID of a connected project, or --all. Connected: "+blogName+", "+twinName)
	}
	require.Empty(t, f.calls())

	require.Contains(t, f.mustRun("vpn", "down", blogID), "Still connected: "+twinName)
	require.Equal(t, "wg-quick down "+blogTunnel+"\n", f.calls())

	// Existing scripts disconnect only the VPN without --multi.
	f.mustRun("vpn", "up", blogID)
	f.calls()
	require.Contains(t, f.mustRun("vpn", "down"), "Still connected: "+twinName)
	require.Equal(t, "wg-quick down zerops\n", f.calls())

	f.mustRun("vpn", "up", blogID)
	f.calls()
	require.NoError(t, os.WriteFile(f.path("zerops.stuck"), nil, 0o600))
	out := f.mustFail("vpn", "down", "--all")
	require.Contains(t, out, "Still connected: "+blogName)
	require.NotContains(t, out, twinName)
	require.Equal(t, "wg-quick down zerops\nwg-quick down "+twinTunnel+"\n", f.calls())
}

// A person chooses the VPN of shop, but before the answer, another zcli connects twin.
func TestVpnDown_OnlyTheChosenProject(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	vpns, err := connectedVpns(nil)
	require.NoError(t, err)
	f.mustRun("vpn", "up", twinID, "--auto-disconnect")
	f.calls()

	require.ErrorContains(t, disconnectVpn(t.Context(), nil, vpns[0], false, false), "a different project")
	require.Empty(t, f.calls())
}

func TestVpnClear_OnlyItsProject(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	f.mustRun("vpn", "up", blogID, "--multi")
	f.calls()

	// While the VPN is connected, only its config tells zcli which project it is.
	require.NoError(t, os.WriteFile(f.path(blogTunnel+".stuck"), nil, 0o600))
	f.mustFail("vpn", "clear", blogID)
	require.Equal(t, "wg-quick down "+blogTunnel+"\n", f.calls())
	require.FileExists(t, f.path(blogTunnel+".conf"))

	require.NoError(t, os.Remove(f.path(blogTunnel+".stuck")))
	f.mustRun("vpn", "clear", blogID)
	require.Equal(t, "wg-quick down "+blogTunnel+"\nremove blog key2\n", f.calls())
	require.NoFileExists(t, f.path(blogTunnel+".conf"))

	f.mustRun("vpn", "clear", shopID)
	require.Equal(t, "wg-quick down zerops\nremove shop key1\n", f.calls())
	require.Empty(t, f.LoadStorage().ProjectVpnKeyRegistry)
}

func TestLogout_DisconnectsAll(t *testing.T) {
	f := newVpnFixture(t)
	f.mustRun("vpn", "up", shopID)
	f.mustRun("vpn", "up", blogID, "--multi")
	f.calls()

	f.mustRun("logout")

	require.Equal(t, "wg-quick down zerops\nwg-quick down "+blogTunnel+"\n", f.calls())
}

// An older zcli leaves only the key in cli.data and the config file.
func TestVpn_ConnectedByOlderZcli(t *testing.T) {
	f := newVpnFixture(t)
	key, err := wgtypes.GeneratePrivateKey()
	require.NoError(t, err)
	data, err := json.Marshal(cliStorage.Data{
		Token:                 "test-token",
		RegionData:            f.Region,
		ProjectVpnKeyRegistry: map[uuid.ProjectId]entity.VpnKey{shopID: {Key: key.String(), ProjectId: shopID}},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(f.DataPath, data, 0o600))
	config := "\n[Interface]\nPrivateKey = " + key.String() + "\nAddress = 127.0.0.1/32, ::1/128\n[Peer]\nAllowedIPs = 10.1.0.0/22, fd00:1::/64, 127.0.0.0/22, ::/64\n"
	require.NoError(t, os.WriteFile(f.path("zerops.conf"), []byte(config), 0o600))
	require.NoError(t, os.WriteFile(f.path("zerops.up"), nil, 0o600))

	f.mustRun("vpn", "up", blogID, "--multi")
	require.Contains(t, f.mustFail("vpn", "up", twinID, "--multi"), shopName)
	f.calls()
	f.mustRun("vpn", "down", shopID)
	require.Equal(t, "wg-quick down zerops\n", f.calls())
}
