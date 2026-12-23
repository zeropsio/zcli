package wg

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zerops-go/dto/output"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"
)

func TestExplainWgQuickError(t *testing.T) {
	profile := appArmorProfile
	t.Cleanup(func() { appArmorProfile = profile })
	appArmorProfile = filepath.Join(t.TempDir(), "wg-quick")
	denied := errors.New("/usr/bin/wg-quick: line 85: /usr/bin/sudo: Permission denied")
	other := errors.New("wg-quick: `zerops' already exists")

	require.Equal(t, denied, ExplainWgQuickError(denied), "no profile")

	require.NoError(t, os.WriteFile(appArmorProfile, nil, 0o600))
	require.Equal(t, other, ExplainWgQuickError(other), "another error")
	require.NoError(t, ExplainWgQuickError(nil))
	require.ErrorContains(t, ExplainWgQuickError(denied), denied.Error())
	require.ErrorContains(t, ExplainWgQuickError(denied), "sudo aa-complain wg-quick")
}

var testPrivateKey = wgtypes.Key{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32}

func testVpnSettings() output.ProjectVpnItem {
	var s output.ProjectVpnItem
	s.Project.PublicKey = "c2VydmVyLXB1YmxpYy1rZXktZm9yLXRlc3RzLW9ubHk="
	s.Project.Ipv4.Network.Network = "10.4.4.0/22"
	s.Project.Ipv4.Network.Gateway = "10.4.4.1"
	s.Project.Ipv4.SharedEndpoint = "198.51.100.7:51820"
	s.Project.Ipv6.Network.Network = "fda0:5ef:1:c0de::/64"
	s.Project.Ipv6.Network.Gateway = "fda0:5ef:1:c0de::1"
	s.Peer.Ipv4.Network.Network = "10.4.8.0/22"
	s.Peer.Ipv4.AssignedIpAddress = "10.4.8.3"
	s.Peer.Ipv6.Network.Network = "fda0:5ef:1:beef::/64"
	s.Peer.Ipv6.AssignedIpAddress = "fda0:5ef:1:beef::3"
	return s
}

var configCases = []struct {
	name     string
	dnsSetup bool
	noIpv4   bool
}{
	{name: "dns", dnsSetup: true},
	{name: "no-dns"},
	{name: "no-ipv4", dnsSetup: true, noIpv4: true},
}

func configCaseSettings(noIpv4 bool) output.ProjectVpnItem {
	s := testVpnSettings()
	if noIpv4 {
		s.Project.Ipv4.Network.Network = ""
		s.Peer.Ipv4.Network.Network = ""
		s.Peer.Ipv4.AssignedIpAddress = ""
	}
	return s
}

// The files in testdata hold what zcli v1.1.5 wrote and the lines of the long service names. The test fails if the config of the zerops VPN changes by one byte.
func TestGenerateConfig(t *testing.T) {
	for _, goos := range []string{"darwin", "linux", "windows"} {
		for _, tt := range configCases {
			t.Run(goos+"-"+tt.name, func(t *testing.T) {
				expected, err := os.ReadFile(filepath.Join("testdata", goos+"-"+tt.name+".conf"))
				require.NoError(t, err)

				var out bytes.Buffer
				require.NoError(t, generateConfig(&out, goos, testPrivateKey, configCaseSettings(tt.noIpv4), 1420, tt.dnsSetup))
				assert.Equal(t, string(expected), out.String())
			})
		}
	}
}

func TestGenerateConfig_RefusesWhatIsNotAValue(t *testing.T) {
	lineBreak := testVpnSettings()
	lineBreak.Peer.Ipv6.AssignedIpAddress = "fda0:5ef:1:beef::3/128\nPostUp = touch /tmp/x\n#"
	command := testVpnSettings()
	command.Project.Ipv4.Network.Gateway = "10.4.4.1$(touch /tmp/x)"
	controlCharacter := testVpnSettings()
	controlCharacter.Project.Ipv4.SharedEndpoint = "198.51.100.7:51820\n"
	zone := testVpnSettings()
	zone.Project.Ipv6.Network.Gateway = "fda0:5ef:1:c0de::1%\nPostUp = touch /tmp/x\n#"
	for _, settings := range []output.ProjectVpnItem{lineBreak, command, controlCharacter, zone} {
		for _, goos := range []string{"darwin", "linux", "windows"} {
			var out bytes.Buffer
			require.Errorf(t, generateConfig(&out, goos, testPrivateKey, settings, 1420, true), goos)
			assert.Empty(t, out.String(), goos)
		}
	}
}
