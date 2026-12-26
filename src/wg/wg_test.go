package wg

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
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
