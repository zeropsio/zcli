package cmd

import (
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/constants"
)

// fakeWireGuard puts fake wg-quick, resolvectl and ping first in PATH, and its host lists what the fake wg-quick started.
// No test may reach the real wg-quick, because it would take down the VPN of the developer running the tests.
type fakeWireGuard struct {
	t *testing.T
	// ConfigPath is the config file of the zerops VPN.
	ConfigPath string
	stateDir   string
	logPath    string
}

const fakeWgQuick = `#!/bin/sh
echo "wg-quick $*" >> "$FAKE_WG_LOG"
name=$(basename "$2" .conf)
case "$1" in
up)
	if [ -e "$FAKE_WG_STATE/$name" ]; then
		echo "wg-quick: '$name' already exists" >&2
		exit 1
	fi
	: > "$FAKE_WG_STATE/$name"
	;;
down)
	if [ ! -e "$FAKE_WG_STATE/$name" ]; then
		echo "wg-quick: '$name' is not a WireGuard interface" >&2
		exit 1
	fi
	rm "$FAKE_WG_STATE/$name"
	;;
esac
`

const fakeLoggedCommand = `#!/bin/sh
echo "$(basename "$0") $*" >> "$FAKE_WG_LOG"
`

func newFakeWireGuard(t *testing.T, dir string) *fakeWireGuard {
	t.Helper()
	w := &fakeWireGuard{
		t:          t,
		ConfigPath: filepath.Join(dir, "wireguard", constants.WgConfigFile),
		stateDir:   filepath.Join(dir, "wireguard-up"),
		logPath:    filepath.Join(dir, "wireguard.log"),
	}
	binDir := filepath.Join(dir, "bin")
	for _, d := range []string{binDir, w.stateDir, filepath.Dir(w.ConfigPath)} {
		require.NoError(t, os.MkdirAll(d, 0o755))
	}
	scripts := map[string]string{
		"wg-quick":   fakeWgQuick,
		"resolvectl": fakeLoggedCommand,
		"ping":       fakeLoggedCommand,
	}
	for name, script := range scripts {
		require.NoError(t, os.WriteFile(filepath.Join(binDir, name), []byte(script), 0o755))
	}
	t.Setenv("FAKE_WG_LOG", w.logPath)
	t.Setenv("FAKE_WG_STATE", w.stateDir)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv(constants.CliWgConfigPathEnvVar, w.ConfigPath)

	return w
}

// host lists the interfaces that the fake wg-quick started, and their addresses.
func (w *fakeWireGuard) host() vpnHost {
	return vpnHost{
		interfaceNames: w.up,
		interfaceAddrs: w.addrs,
	}
}

// addrs lists the addresses of the interfaces that are up, from their config files.
func (w *fakeWireGuard) addrs() ([]netip.Addr, error) {
	var addrs []netip.Addr
	for _, name := range w.Up() {
		path := filepath.Join(filepath.Dir(w.ConfigPath), name+".conf")
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(b)) {
			value, ok := strings.CutPrefix(line, "Address = ")
			if !ok {
				continue
			}
			for item := range strings.SplitSeq(value, ",") {
				if prefix, err := netip.ParsePrefix(strings.TrimSpace(item)); err == nil {
					addrs = append(addrs, prefix.Addr())
				}
			}
		}
	}
	return addrs, nil
}

// requireShell skips a test that runs the fake wg-quick, which is a shell script.
func requireShell(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake wg-quick is a shell script")
	}
}

func (w *fakeWireGuard) up() ([]string, error) {
	entries, err := os.ReadDir(w.stateDir)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names, nil
}

// Up lists the interfaces that are up.
func (w *fakeWireGuard) Up() []string {
	w.t.Helper()
	names, err := w.up()
	require.NoError(w.t, err)
	return names
}

// SetUp marks interfaces as up, as if wg-quick had started them before the test.
func (w *fakeWireGuard) SetUp(names ...string) {
	w.t.Helper()
	for _, name := range names {
		require.NoError(w.t, os.WriteFile(filepath.Join(w.stateDir, name), nil, 0o600))
	}
}

// Calls lists the commands the fakes ran, in order.
func (w *fakeWireGuard) Calls() []string {
	w.t.Helper()
	b, err := os.ReadFile(w.logPath)
	if os.IsNotExist(err) {
		return nil
	}
	require.NoError(w.t, err)
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}
