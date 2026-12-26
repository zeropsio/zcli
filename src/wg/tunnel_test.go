package wg

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/types"
)

const testTunnelName = "zerops-d31e0507"

func testProject() entity.Project {
	return entity.Project{
		Id:         "Vb8nQ2xRk4sTzL7mPq1wYa",
		Name:       types.NewString("shop"),
		PublicZone: types.NewString("3f9k2m7q1x8c5v0b6n4j1h8g2s0.prg1.zerops.app"),
	}
}

func TestNewTunnel(t *testing.T) {
	settings := testVpnSettings()
	tunnel, err := NewTunnel("/dir", testProject(), testPrivateKey, settings, true, 1420)
	require.NoError(t, err)
	assert.Equal(t, testTunnelName, tunnel.Name)
	assert.Equal(t, "/dir/zerops-d31e0507.conf", tunnel.Path())
	assert.Equal(t, "3f9k2m7q1x8c5v0b6n4j1h8g2s0.zerops-project", tunnel.Domain)
	assert.Equal(t, "fda0:5ef:1:c0de::1", tunnel.DnsServer.String())
}

func TestNewTunnel_RefusesWhatCouldRunAsRoot(t *testing.T) {
	for _, publicZone := range []string{"", "Upper.prg1.zerops.app", strings.Repeat("a", 64) + ".zerops.app", "a\nb.zerops.app", "a;b.zerops.app", ".zerops.app"} {
		project := testProject()
		project.PublicZone = types.NewString(publicZone)
		_, err := NewTunnel("/dir", project, testPrivateKey, testVpnSettings(), true, 1420)
		require.Errorf(t, err, "%q", publicZone)
	}

	settings := testVpnSettings()
	settings.Project.Ipv6.Network.Gateway = "fda0::1; touch /tmp/x"
	_, err := NewTunnel("/dir", testProject(), testPrivateKey, settings, true, 1420)
	require.Error(t, err)

	lineBreak := testVpnSettings()
	lineBreak.Peer.Ipv6.AssignedIpAddress = "fda0:5ef:1:beef::3/128\nPostUp = touch /tmp/x\n#"
	tunnel, err := NewTunnel(t.TempDir(), testProject(), testPrivateKey, lineBreak, true, 1420)
	require.NoError(t, err)
	require.Error(t, tunnel.Save(lineBreak))
	assert.NoFileExists(t, tunnel.Path())

	project := testProject()
	project.Name = types.NewString("shop\nPostUp = touch /tmp/x")
	assert.NotContains(t, tunnelConfig(t, "linux", project, testVpnSettings(), true), "\nPostUp = touch")
}

func tunnelConfig(t *testing.T, goos string, project entity.Project, settings output.ProjectVpnItem, dnsSetup bool) string {
	t.Helper()
	tunnel, err := NewTunnel("/dir", project, testPrivateKey, settings, dnsSetup, 1420)
	require.NoError(t, err)
	var out bytes.Buffer
	require.NoError(t, tunnel.generateConfig(&out, goos, settings))
	return out.String()
}

func TestTunnel_GenerateConfig(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, tt := range configCases {
			t.Run(goos+"-"+tt.name, func(t *testing.T) {
				path := filepath.Join("testdata", goos+"-tunnel-"+tt.name+".conf")
				actual := tunnelConfig(t, goos, testProject(), configCaseSettings(tt.noIpv4), tt.dnsSetup)
				if os.Getenv("UPDATE") != "" {
					require.NoError(t, os.WriteFile(path, []byte(actual), 0o644))
				}
				expected, err := os.ReadFile(path)
				require.NoError(t, err)
				assert.Equal(t, string(expected), actual)
			})
		}
	}
}

func TestTunnel_SaveAndRead(t *testing.T) {
	dir := t.TempDir()
	tunnel, err := NewTunnel(dir, testProject(), testPrivateKey, testVpnSettings(), true, 1420)
	require.NoError(t, err)
	require.NoError(t, tunnel.Save(testVpnSettings()))

	info, err := os.Stat(tunnel.Path())
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	tunnels, err := Tunnels(dir, nil, nil)
	require.NoError(t, err)
	tunnel.addresses = []netip.Addr{netip.MustParseAddr("10.4.8.3"), netip.MustParseAddr("fda0:5ef:1:beef::3")}
	tunnel.routes = testTunnelRoutes()
	assert.Equal(t, []Tunnel{tunnel}, tunnels)

	require.NoError(t, tunnel.Forget())
	require.NoError(t, tunnel.Forget())
	assert.NoFileExists(t, tunnel.Path())
}

func TestTunnels(t *testing.T) {
	dir := t.TempDir()
	tunnel, err := NewTunnel(dir, testProject(), testPrivateKey, testVpnSettings(), true, 1420)
	require.NoError(t, err)
	require.NoError(t, tunnel.Save(testVpnSettings()))
	for name, config := range map[string]string{
		"zerops-00000001.conf": "[Interface]\nPrivateKey = x\n",
		"zerops-00000003.conf": "",
		"zerops.conf":          "",
		"zerops-office.conf":   "",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(config), 0o600))
	}

	tunnels, err := Tunnels(dir, []string{"lo0", "zerops", testTunnelName, "zerops-00000002", "zp3wp7viyoi4ren"}, []netip.Addr{netip.MustParseAddr("fda0:5ef:1:beef::3")})

	require.NoError(t, err)
	tunnel.Up = true
	tunnel.addresses = []netip.Addr{netip.MustParseAddr("10.4.8.3"), netip.MustParseAddr("fda0:5ef:1:beef::3")}
	tunnel.routes = testTunnelRoutes()
	expected := []Tunnel{
		{Name: "zerops-00000001", path: filepath.Join(dir, "zerops-00000001.conf")},
		{Name: "zerops-00000002", Up: true, path: filepath.Join(dir, "zerops-00000002.conf")},
		{Name: "zerops-00000003", path: filepath.Join(dir, "zerops-00000003.conf")},
		tunnel,
	}
	assert.Equal(t, expected, tunnels)
}

func TestLockTunnels(t *testing.T) {
	dir := t.TempDir()
	unlock, err := LockTunnels(t.Context(), dir, func() { t.Error("nobody else holds the lock") })
	require.NoError(t, err)

	waited := make(chan struct{})
	locked := make(chan struct{})
	go func() {
		unlockSecond, err := LockTunnels(t.Context(), dir, func() { close(waited) })
		assert.NoError(t, err)
		unlockSecond()
		close(locked)
	}()
	<-waited
	select {
	case <-locked:
		t.Fatal("the second lock did not wait")
	case <-time.After(300 * time.Millisecond):
	}
	unlock()
	<-locked
}

func TestHalves(t *testing.T) {
	for network, expected := range map[string]string{
		"10.4.4.0/22":          "10.4.4.0/23, 10.4.6.0/23",
		"fda0:5ef:1:c0de::/64": "fda0:5ef:1:c0de::/65, fda0:5ef:1:c0de:8000::/65",
		"10.4.4.7/24":          "10.4.4.0/25, 10.4.4.128/25",
		"10.4.4.1/32":          "10.4.4.1/32",
		"":                     "",
	} {
		actual, err := halves(network)
		require.NoError(t, err)
		assert.Equal(t, expected, actual)
	}
	_, err := halves("10.4.4.0")
	require.Error(t, err)
}

func testTunnelRoutes() []netip.Prefix {
	var routes []netip.Prefix
	for _, route := range []string{"10.4.4.0/23", "10.4.6.0/23", "fda0:5ef:1:c0de::/65", "fda0:5ef:1:c0de:8000::/65"} {
		routes = append(routes, netip.MustParsePrefix(route))
	}
	return routes
}

func TestTunnel_Networks(t *testing.T) {
	tunnel, err := NewTunnel(t.TempDir(), testProject(), testPrivateKey, testVpnSettings(), true, 1420)
	require.NoError(t, err)
	require.NoError(t, tunnel.Save(testVpnSettings()))
	tunnels, err := Tunnels(filepath.Dir(tunnel.Path()), nil, nil)
	require.NoError(t, err)
	require.Len(t, tunnels, 1)

	assert.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.4.4.0/23"), netip.MustParsePrefix("10.4.6.0/23")}, tunnels[0].Networks())
}

func TestTunnels_DeadTunnel(t *testing.T) {
	dir := t.TempDir()
	tunnel, err := NewTunnel(dir, testProject(), testPrivateKey, testVpnSettings(), true, 1420)
	require.NoError(t, err)
	require.NoError(t, tunnel.Save(testVpnSettings()))

	alive, err := Tunnels(dir, []string{testTunnelName}, []netip.Addr{netip.MustParseAddr("fda0:5ef:1:beef::3")})
	require.NoError(t, err)
	dead, err := Tunnels(dir, []string{testTunnelName}, nil)
	require.NoError(t, err)

	assert.True(t, alive[0].Up)
	assert.False(t, alive[0].Dead)
	assert.False(t, dead[0].Up)
	assert.True(t, dead[0].Dead)
}
