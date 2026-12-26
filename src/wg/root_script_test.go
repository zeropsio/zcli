package wg

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReadResults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "result.txt")
	require.NoError(t, os.WriteFile(path, []byte("\ufeffok\r\nerror the service zerops-1 is still there\r\n"), 0o600))

	errs := readResults(path, 3)

	require.Len(t, errs, 3)
	require.NoError(t, errs[0])
	require.EqualError(t, errs[1], "the service zerops-1 is still there")
	assert.EqualError(t, errs[2], "zcli stopped before this change ran as administrator.")
}

func TestElevationError(t *testing.T) {
	tests := map[string]string{
		"code 1223 The operation was canceled by the user.":                "Windows did not get the administrator's approval",
		"code 1459 This operation requires an interactive window station.": "this session has none",
		"code 5 Access is denied.":                                         "Windows did not run WireGuard as administrator: Access is denied.",
		"powershell: not found":                                            "powershell: not found",
	}
	for out, expected := range tests {
		assert.Contains(t, elevationError(os.ErrInvalid, out+"\r\n").Error(), expected, out)
	}
}

func TestEncodeCommand(t *testing.T) {
	script := "Add-ZcliTunnel " + psQuote(`C:\Users\Jiří O'Brien\zerops-1.conf`) + " " + psQuote("O’Brien")

	b, err := base64.StdEncoding.DecodeString(encodeCommand(script))

	require.NoError(t, err)
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	assert.Equal(t, "Add-ZcliTunnel 'C:\\Users\\Jiří O''Brien\\zerops-1.conf' 'O’’Brien'", string(utf16.Decode(units)))
}
