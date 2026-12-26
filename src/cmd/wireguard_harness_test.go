package cmd

import (
	"context"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/wg"
)

// fakeWireGuard puts fake wg-quick, resolvectl, ping and sudo first in PATH. Its host lists the interfaces that the fake wg-quick started and answers for their DNS servers.
// No test may reach the real wg-quick, because it would take down the VPN of the developer running the tests.
type fakeWireGuard struct {
	t *testing.T
	// ReverseNames are the names that the DNS servers of the projects give addresses.
	ReverseNames map[netip.Addr]string
	// ConfigPath is the config file of the zerops VPN.
	ConfigPath string
	stateDir   string
	logPath    string
	// batch runs the root commands of each zcli command together, as on Windows. Batches counts how often they ran.
	batch   bool
	Batches int
}

const fakeWgQuick = `#!/bin/sh
echo "wg-quick $*" >> "$FAKE_WG_LOG"
name=$(basename "$2" .conf)
case "$1" in
up)
	if [ -e "$FAKE_WG_STATE/../up-fails" ]; then
		echo "wg-quick: the up failed" >&2
		exit 1
	fi
	if [ -e "$FAKE_WG_STATE/$name" ]; then
		echo "wg-quick: '$name' already exists" >&2
		exit 1
	fi
	cp "$2" "$FAKE_WG_STATE/$name"
	;;
down)
	if [ -e "$FAKE_WG_STATE/../down-fails" ]; then
		echo "sudo: a password is required" >&2
		exit 1
	fi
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
[ ! -e "$FAKE_WG_STATE/../$(basename "$0")-fails" ]
`

// fakeSudo answers sudo -n true without a note, because zcli asks it before every wg-quick.
// zcli runs only the cleanup of a dead tunnel through sudo, so the fake removes the interface named by the last argument.
const fakeSudo = `#!/bin/sh
[ "$*" = "-n true" ] && exit 0
echo "sudo $*" >> "$FAKE_WG_LOG"
[ -e "$FAKE_WG_STATE/../sudo-fails" ] && exit 1
for last; do :; done
rm -f "$FAKE_WG_STATE/$last" "$FAKE_WG_STATE/../dead-$last"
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
		"sudo":       fakeSudo,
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

// host lists the interfaces that the fake wg-quick started and their addresses, and answers for the DNS servers of their projects.
func (w *fakeWireGuard) host() vpnHost {
	return vpnHost{
		interfaceNames:    w.up,
		interfaceAddrs:    w.addrs,
		askDnsServer:      w.askDnsServer,
		reverseName:       w.reverseName,
		lookupHost:        w.lookupHost,
		localAddrFor:      func(netip.Addr) (netip.Addr, error) { return netip.Addr{}, errors.New("no route") },
		resolverProblem:   func(string) wg.ResolverProblem { return wg.ResolverUnknown },
		interfaceNetworks: w.interfaceNetworks,
		rootBatch:         w.batch,
		runRoot: func(ctx context.Context, cmds []*cmdRunner.ExecCmd) []error {
			w.Batches++
			return wg.RunRoot(ctx, cmds)
		},
	}
}

// Batch makes each zcli command run its root commands together, as Windows does after one approval.
func (w *fakeWireGuard) Batch() {
	w.batch = true
}

// addrs lists the addresses of the interfaces that are up and alive. Like a real interface, each keeps the addresses of the config it was started with.
func (w *fakeWireGuard) addrs() ([]netip.Addr, error) {
	var addrs []netip.Addr
	for _, config := range w.upConfigs(w.deadMarker) {
		for line := range strings.Lines(config) {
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

// Kill makes a tunnel dead: its name stays, its addresses go, as when its process dies on macOS.
func (w *fakeWireGuard) Kill(name string) {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(w.deadMarker(name), nil, 0o600))
}

func (w *fakeWireGuard) deadMarker(name string) string {
	return filepath.Join(w.stateDir, "..", "dead-"+name)
}

func (w *fakeWireGuard) askDnsServer(_ context.Context, server netip.AddrPort, host string) error {
	for _, config := range w.upTunnelConfigs() {
		if strings.Contains(config, `"domain":"`+strings.TrimPrefix(host, "core.")+`","dnsServer":"`+server.Addr().String()+`"`) {
			return nil
		}
	}
	return errors.New("no answer")
}

func (w *fakeWireGuard) reverseName(_ context.Context, _ netip.AddrPort, addr netip.Addr) (string, error) {
	return w.ReverseNames[addr], nil
}

// NoNames makes the system find no names, although the DNS servers of the projects answer.
func (w *fakeWireGuard) NoNames() {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(filepath.Join(w.stateDir, "..", "no-names"), nil, 0o600))
}

func (w *fakeWireGuard) lookupHost(_ context.Context, host string) error {
	if _, err := os.Stat(filepath.Join(w.stateDir, "..", "no-names")); err == nil {
		return errors.New("no such host")
	}
	for _, config := range w.upTunnelConfigs() {
		if strings.Contains(config, `"domain":"`+strings.TrimPrefix(host, "core.")+`"`) {
			return nil
		}
	}
	return errors.New("no such host")
}

// interfaceNetworks reads the networks from the config that the interface was started with, as Linux tells them from its routes.
func (w *fakeWireGuard) interfaceNetworks(name string) []netip.Prefix {
	config, err := os.ReadFile(filepath.Join(w.stateDir, name))
	if err != nil {
		return nil
	}
	var routes []netip.Prefix
	var addrs []netip.Addr
	for line := range strings.Lines(string(config)) {
		key, value, _ := strings.Cut(line, " = ")
		for item := range strings.SplitSeq(value, ",") {
			prefix, err := netip.ParsePrefix(strings.TrimSpace(item))
			switch {
			case err != nil:
			case key == "AllowedIPs" && prefix.Addr().Is4():
				routes = append(routes, prefix)
			case key == "Address":
				addrs = append(addrs, prefix.Addr())
			}
		}
	}
	return slices.DeleteFunc(routes, func(r netip.Prefix) bool { return slices.ContainsFunc(addrs, r.Contains) })
}

// upTunnelConfigs are the configs that the tunnels that answer were started with.
func (w *fakeWireGuard) upTunnelConfigs() []string {
	return w.upConfigs(w.silenceMarker)
}

// upConfigs are the configs of the interfaces that are up, as wg-quick read them at up, without those that skip marks.
func (w *fakeWireGuard) upConfigs(skip func(name string) string) []string {
	var configs []string
	for _, name := range w.Up() {
		if _, err := os.Stat(skip(name)); err == nil {
			continue
		}
		if b, err := os.ReadFile(filepath.Join(w.stateDir, name)); err == nil {
			configs = append(configs, string(b))
		}
	}
	return configs
}

// TunnelPath is the config file of an interface, of the zerops VPN too.
func (w *fakeWireGuard) TunnelPath(name string) string {
	return filepath.Join(filepath.Dir(w.ConfigPath), name+".conf")
}

// Silence makes a tunnel stop answering, as if its key had been removed at Zerops.
func (w *fakeWireGuard) Silence(name string) {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(w.silenceMarker(name), nil, 0o600))
}

func (w *fakeWireGuard) silenceMarker(name string) string {
	return filepath.Join(w.stateDir, "..", "silent-"+name)
}

// FailDown makes every wg-quick down fail, as when sudo gets no password.
func (w *fakeWireGuard) FailDown() {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(filepath.Join(w.stateDir, "..", "down-fails"), nil, 0o600))
}

func (w *fakeWireGuard) FailUp() {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(filepath.Join(w.stateDir, "..", "up-fails"), nil, 0o600))
}

func (w *fakeWireGuard) FailPing() {
	w.t.Helper()
	require.NoError(w.t, os.WriteFile(filepath.Join(w.stateDir, "..", "ping-fails"), nil, 0o600))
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
