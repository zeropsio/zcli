//go:build windows

package wg

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// withoutApproval makes PowerShell start the program without administrator rights and wait for it.
const withoutApproval = `function Start-Process { param($FilePath, $Verb, $ArgumentList)
Microsoft.PowerShell.Management\Start-Process $FilePath -Wait -NoNewWindow -ArgumentList $ArgumentList }; `

func TestUpCmd_PathOfConfig(t *testing.T) {
	for _, filePath := range []string{
		`C:\Users\novak\zerops.conf`,
		`C:\Users\Jan Novak\zerops.conf`,
		`C:\Users\O'Brien  Novak\zerops.conf`,
	} {
		t.Run(filePath, func(t *testing.T) {
			// The stand-in for wireguard.exe writes its arguments to a file, as cmd.exe splits them.
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "wireguard.cmd"), []byte(`@echo %1^|%~2^|%3>"%~dp0arguments"`), 0o600))
			t.Setenv("PATH", dir+";"+os.Getenv("PATH"))

			cmd := UpCmd(t.Context(), filePath)
			cmd.Args[2] = withoutApproval + cmd.Args[2]
			require.NoError(t, cmd.Run())

			arguments, err := os.ReadFile(filepath.Join(dir, "arguments"))
			require.NoError(t, err)
			require.Equal(t, "/installtunnelservice|"+filePath+"|\r\n", string(arguments))
		})
	}
}
