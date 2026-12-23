//go:build linux

package wg

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWgQuickCmd_WithoutAppArmorProfile_RunsWgQuickAsBefore(t *testing.T) {
	profile := appArmorProfile
	t.Cleanup(func() { appArmorProfile = profile })
	appArmorProfile = filepath.Join(t.TempDir(), "wg-quick")
	filePath := "/home/a b/.config/zerops/zerops.conf"

	up := UpCmd(context.Background(), filePath)
	require.Equal(t, []string{"wg-quick", "up", filePath}, up.Args)

	down := DownCmd(context.Background(), filePath, "zerops")
	require.Equal(t, []string{"wg-quick", "down", filePath}, down.Args)
}
