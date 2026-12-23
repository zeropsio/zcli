package wg

import (
	"bytes"
	"net/netip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectedKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "zerops.conf")
	var config bytes.Buffer
	require.NoError(t, GenerateConfig(&config, testPrivateKey, testVpnSettings(), 1420, true))
	require.NoError(t, os.WriteFile(path, config.Bytes(), 0o600))

	key, connected := ConnectedKey(path, []netip.Addr{netip.MustParseAddr("10.4.8.3")})
	assert.True(t, connected)
	assert.Equal(t, testPrivateKey, key)

	_, connected = ConnectedKey(path, []netip.Addr{netip.MustParseAddr("10.4.8.4")})
	assert.False(t, connected)
}
