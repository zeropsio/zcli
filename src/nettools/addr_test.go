package nettools

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInterfaceAddrs(t *testing.T) {
	addrs, err := InterfaceAddrs()
	require.NoError(t, err)
	assert.Contains(t, addrs, netip.MustParseAddr("127.0.0.1"))
}

func TestLocalAddrFor(t *testing.T) {
	local, err := LocalAddrFor(netip.MustParseAddr("127.0.0.1"))
	require.NoError(t, err)
	assert.Equal(t, netip.MustParseAddr("127.0.0.1"), local)
}
