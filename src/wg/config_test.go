package wg

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

var testProject = Project{Id: "Y2xpLXRlc3QtcHJvamVjdA", Name: "blog\nPostUp = id", Domain: "blogzone1.zerops-project", DnsServer: netip.MustParseAddr("fd00:1::1")}

func testSettings() output.ProjectVpnItem {
	settings := output.ProjectVpnItem{}
	settings.Project.PublicKey = "server"
	settings.Project.Ipv4.SharedEndpoint = "192.0.2.1:51820"
	settings.Project.Ipv4.Network = output.VpnNetworkConfig{Network: "10.1.0.0/22", Gateway: "10.1.0.1"}
	settings.Project.Ipv6.Network = output.VpnNetworkConfig{Network: "fd00:1::/64", Gateway: "fd00:1::1"}
	settings.Peer.Ipv4 = output.VpnIpConfig{Network: output.VpnNetworkConfig{Network: "10.1.4.0/22"}, AssignedIpAddress: "10.1.4.3"}
	settings.Peer.Ipv6 = output.VpnIpConfig{Network: output.VpnNetworkConfig{Network: "fd00:1:0:1::/64"}, AssignedIpAddress: "fd00:1:0:1::3"}
	return settings
}

// configText puts the DNS lines of the system that runs the test into the rest, which is the same on all systems.
func configText(header, mtu, dns, routes string) string {
	return header + `
[Interface]
PrivateKey = AQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
MTU = ` + mtu + `

Address = 10.1.4.3/32, fd00:1:0:1::3/128
` + dns + `
[Peer]
PublicKey = server

AllowedIPs = ` + routes + `

Endpoint = 192.0.2.1:51820

PersistentKeepalive = 5
`
}

func TestGenerateConfig(t *testing.T) {
	dns := map[string]string{
		"darwin": `PostUp = mkdir -p /etc/resolver 
PostUp = echo "nameserver 10.1.0.1" > /etc/resolver/zerops 
PostUp = echo "domain zerops" >> /etc/resolver/zerops
PostUp = echo "search zerops" >> /etc/resolver/zerops
PostDown = rm /etc/resolver/zerops 
PostUp = printf 'd.init\nd.add ServerAddresses * 10.1.0.1\nd.add SupplementalMatchDomains * zerops-project\nd.add SupplementalMatchDomainsNoSearch \043 1\nset State:/Network/Service/%I/DNS\n' | scutil
PreDown = printf 'remove State:/Network/Service/%I/DNS\n' | scutil

`,
		"linux": "PostUp = resolvectl dns %i 10.1.0.1\nPostUp = resolvectl domain %i zerops\n",
		"windows": `DNS = 10.1.0.1, zerops
### Alternative DNS
# PostUp = powershell -command "Add-DnsClientNrptRule -Namespace 'zerops' -NameServers '10.1.0.1'"
# PostDown = powershell -command "Get-DnsClientNrptRule | Where { $_.Namespace -match '.*zerops' } | Remove-DnsClientNrptRule -force"

`,
	}[runtime.GOOS]
	var config bytes.Buffer

	require.NoError(t, GenerateConfig(&config, wgtypes.Key{1}, testSettings(), 1420, true))

	require.Equal(t, configText("", "1420", dns, "10.1.0.0/22, fd00:1::/64, 10.1.4.0/22, fd00:1:0:1::/64"), config.String())
}

func TestGenerateProjectConfig(t *testing.T) {
	header := `# zcli {"id":"Y2xpLXRlc3QtcHJvamVjdA","name":"blog\nPostUp = id","domain":"blogzone1.zerops-project","dnsServer":"fd00:1::1"}`
	dns := map[string]string{
		"darwin": `PostUp = route -q -n delete -host 10.1.4.3 || true
PostUp = printf 'd.init\nd.add ServerAddresses * fd00:1::1\nd.add SupplementalMatchDomains * blogzone1.zerops-project\nd.add SupplementalMatchDomainsNoSearch \043 1\nset State:/Network/Service/%I/DNS\n' | scutil
PreDown = printf 'remove State:/Network/Service/%I/DNS\n' | scutil

`,
		"linux":   "PostUp = resolvectl dns %i fd00:1::1\nPostUp = resolvectl domain %i '~blogzone1.zerops-project'\n",
		"windows": "\n",
	}[runtime.GOOS]
	var config bytes.Buffer

	require.NoError(t, GenerateProjectConfig(&config, testProject, wgtypes.Key{1}, testSettings(), 1280))

	require.Equal(t, configText(header, "1280", dns, "10.1.0.0/23, fd00:1::/65, 10.1.2.0/23, fd00:1:0:0:8000::/65"), config.String())

	settings := testSettings()
	settings.Peer.Ipv4.AssignedIpAddress = "10.1.4.3; id"
	require.Error(t, GenerateProjectConfig(&config, testProject, wgtypes.Key{1}, settings, 1280))
}

func TestReadConfig(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "zerops.conf")
	var plain, withoutDns, project bytes.Buffer
	require.NoError(t, GenerateConfig(&plain, wgtypes.Key{1}, testSettings(), 1420, true))
	require.NoError(t, GenerateConfig(&withoutDns, wgtypes.Key{1}, testSettings(), 1420, false))
	require.NoError(t, GenerateProjectConfig(&project, testProject, wgtypes.Key{1}, testSettings(), 1280))

	require.NoError(t, os.WriteFile(filePath, plain.Bytes(), 0o600))
	config, err := ReadConfig(filePath)
	require.NoError(t, err)
	require.Equal(t, wgtypes.Key{1}.String(), config.PrivateKey)
	require.Equal(t, Project{Domain: "zerops"}, config.Project)
	require.Equal(t, parsePrefixes("10.1.0.0/22, fd00:1::/64"), config.ServiceNetworks())
	require.False(t, config.InUse())

	require.NoError(t, os.WriteFile(filePath, withoutDns.Bytes(), 0o600))
	config, err = ReadConfig(filePath)
	require.NoError(t, err)
	require.Empty(t, config.Project)

	// The IPv4 address alone can belong to the VPN of another project.
	loopback := strings.ReplaceAll(project.String(), "10.1.4.3/32", "127.0.0.1/32")
	require.NoError(t, os.WriteFile(filePath, []byte(loopback), 0o600))
	config, err = ReadConfig(filePath)
	require.NoError(t, err)
	require.Equal(t, testProject, config.Project)
	require.False(t, config.InUse())

	require.NoError(t, os.WriteFile(filePath, []byte(strings.ReplaceAll(loopback, "fd00:1:0:1::3/128", "::1/128")), 0o600))
	config, err = ReadConfig(filePath)
	require.NoError(t, err)
	require.True(t, config.InUse())

	require.NoError(t, os.WriteFile(filePath, nil, 0o600))
	_, err = ReadConfig(filePath)
	require.Error(t, err)
}
