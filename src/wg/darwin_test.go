//go:build darwin

package wg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTunnels_NamesWithoutTunnel(t *testing.T) {
	dir := t.TempDir()
	script := "#!/bin/sh\n[ \"$(cat)\" = 'list State:/Network/Service/zerops-.*/DNS' ] && echo '  subKey [0] = State:/Network/Service/zerops-testtest/DNS'\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "scutil"), []byte(script), 0o700))
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))

	tunnels, err := Tunnels()

	require.NoError(t, err)
	require.Contains(t, tunnels, "zerops-testtest")
}
