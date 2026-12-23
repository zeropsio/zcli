package constants

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// An old sudo run leaves root's config in the first place. vpn up writes in the next one, so commands read there too.
func TestWgConfigDir_SkipsAConfigThisUserCannotWrite(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write every file")
	}
	rootsDir, usersDir := t.TempDir(), filepath.Join(t.TempDir(), "zerops")
	require.NoError(t, os.WriteFile(filepath.Join(rootsDir, WgConfigFile), nil, 0o400))

	dir, err := wgConfigDirOf([]pathReceiver{
		receiverFromPath(filepath.Join(rootsDir, WgConfigFile)),
		receiverFromPath(filepath.Join(usersDir, WgConfigFile)),
	})

	require.NoError(t, err)
	assert.Equal(t, usersDir, dir)
	assert.NoDirExists(t, usersDir)
}

func TestWgConfigDir_LeavesOutTheTempDirectory(t *testing.T) {
	t.Setenv(CliWgConfigPathEnvVar, "")

	_, err := wgConfigDirOf([]pathReceiver{receiverFromOsTemp("zerops." + WgConfigFile)})

	assert.Error(t, err)
}

func TestWgConfigDir_TempDirectoryThatThePersonChose(t *testing.T) {
	t.Setenv(CliWgConfigPathEnvVar, filepath.Join(os.TempDir(), "zcli-test-"+filepath.Base(t.TempDir())+".conf"))

	dir, err := WgConfigDir()

	require.NoError(t, err)
	assert.Equal(t, filepath.Clean(os.TempDir()), dir)
}
