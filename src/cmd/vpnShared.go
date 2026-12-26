package cmd

import (
	"context"
	stderrors "errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/pkg/errors"
	"golang.zx2c4.com/wireguard/wgctrl/wgtypes"

	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/cmdBuilder"
	"github.com/zeropsio/zcli/src/cmdRunner"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/entity/repository"
	"github.com/zeropsio/zcli/src/errorsx"
	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/nettools"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/uxHelpers"
	"github.com/zeropsio/zcli/src/wg"
	"github.com/zeropsio/zcli/src/zeropsRestApiClient"
	"github.com/zeropsio/zerops-go/dto/input/body"
	"github.com/zeropsio/zerops-go/dto/input/path"
	"github.com/zeropsio/zerops-go/dto/output"
	"github.com/zeropsio/zerops-go/errorCode"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
)

// vpnHost is what the VPN commands ask this computer directly, not through a program in PATH.
// Tests pass their own, so that no test sees a VPN of the computer that runs it.
type vpnHost struct {
	interfaceNames  func() ([]string, error)
	interfaceAddrs  func() ([]netip.Addr, error)
	askDnsServer    func(ctx context.Context, server netip.AddrPort, host string) error
	reverseName     func(ctx context.Context, server netip.AddrPort, addr netip.Addr) (string, error)
	lookupHost      func(ctx context.Context, host string) error
	localAddrFor    func(dst netip.Addr) (netip.Addr, error)
	resolverProblem func(interfaceName string) wg.ResolverProblem
	// interfaceNetworks reads the networks of a VPN whose config zcli cannot read.
	interfaceNetworks func(interfaceName string) []netip.Prefix
	// leftoverTunnels lists tunnels that left something behind without an interface, which makes them dead.
	leftoverTunnels func() []string
	// rootBatch makes the root commands of one zcli command wait and run together in runRoot, as Windows needs for one approval.
	rootBatch bool
	runRoot   func(ctx context.Context, cmds []*cmdRunner.ExecCmd) []error
}

func newVpnHost() vpnHost {
	return vpnHost{
		interfaceNames: wg.InterfaceNames,
		interfaceAddrs: nettools.InterfaceAddrs,
		askDnsServer:   nettools.AskDnsServer,
		reverseName:    nettools.ReverseName,
		lookupHost:     nettools.LookupHost,
		localAddrFor:   nettools.LocalAddrFor,
		resolverProblem: func(interfaceName string) wg.ResolverProblem {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			return wg.FindResolverProblem(ctx, interfaceName)
		},
		interfaceNetworks: wg.InterfaceNetworks,
		leftoverTunnels:   wg.LeftoverTunnels,
		rootBatch:         wg.RootBatch,
		runRoot:           wg.RunRoot,
	}
}

func (h vpnHost) newRoot() *rootCommands {
	return &rootCommands{batch: h.rootBatch, runRoot: h.runRoot}
}

// zeropsUp reports whether the zerops VPN is up. It is the one that zcli vpn up connects without --multi.
func (h vpnHost) zeropsUp() (bool, error) {
	names, err := h.interfaceNames()
	return slices.Contains(names, constants.WgInterfaceName), err
}

// zeropsVpn is what this computer knows about the zerops VPN without asking the API.
type zeropsVpn struct {
	Up bool
	// ProjectId is empty if the project is unknown.
	ProjectId   uuid.ProjectId
	ProjectName string
	// Domain is the domain of the project's long service names. An older zcli did not save it.
	Domain string
}

// zeropsVpn finds the project whose saved key is in the config of the connected zerops VPN, also if an older zcli connected it.
// The config counts only if this computer holds an address from it, because vpn config writes over the file of a connected VPN without connecting.
func (h vpnHost) zeropsVpn(keys map[uuid.ProjectId]entity.VpnKey) zeropsVpn {
	up, err := h.zeropsUp()
	if err != nil || !up {
		return zeropsVpn{}
	}
	z := zeropsVpn{Up: true}
	dir, ok := constants.ExistingWgConfigDir()
	addrs, err := h.interfaceAddrs()
	if !ok || err != nil {
		return z
	}
	key, connected := wg.ConnectedKey(filepath.Join(dir, constants.WgConfigFile), addrs)
	if !connected {
		return z
	}
	for id, vpnKey := range keys {
		if vpnKey.Key == key.String() {
			z.ProjectId, z.ProjectName, z.Domain = id, vpnKey.ProjectName, vpnKey.Domain
		}
	}
	return z
}

// zeropsVpnNamed is zeropsVpn with the name of the project from the API, if an older zcli saved the key without it.
func (h vpnHost) zeropsVpnNamed(ctx context.Context, cmdData *cmdBuilder.LoggedUserCmdData) zeropsVpn {
	z := h.zeropsVpn(cmdData.CliStorage.Data().ProjectVpnKeyRegistry)
	if z.ProjectId != "" && z.ProjectName == "" {
		if project, err := repository.GetProjectById(ctx, cmdData.RestApiClient, z.ProjectId); err == nil {
			z.ProjectName = project.Name.Native()
		}
	}
	return z
}

// projectName names the project of the zerops VPN for a person.
func (z zeropsVpn) projectName() string {
	switch {
	case z.ProjectName != "":
		return z.ProjectName
	case z.ProjectId != "":
		return i18n.T(i18n.VpnProjectById, z.ProjectId.Native())
	default:
		return i18n.T(i18n.VpnUnknownProject)
	}
}

// postProjectVpn registers the key and returns the VPN setup. The API asks for sudo mode only for a new key.
func postProjectVpn(
	ctx context.Context,
	cmdData *cmdBuilder.LoggedUserCmdData,
	projectId uuid.ProjectId,
	publicKey wgtypes.Key,
) (output.ProjectVpnItem, error) {
	var vpnSettings output.ProjectVpnItem
	err := cmdData.WithSudo(ctx, func() error {
		response, err := cmdData.RestApiClient.PostProjectVpn(
			ctx,
			path.ProjectId{Id: projectId},
			body.PostProjectVpn{PublicKey: types.String(publicKey.String())},
		)
		if err != nil {
			return err
		}
		vpnSettings, err = response.Output()
		return err
	})
	return vpnSettings, err
}

// deleteProjectVpn removes the key at Zerops. A key that Zerops does not have counts as removed.
func deleteProjectVpn(ctx context.Context, restApiClient *zeropsRestApiClient.Handler, projectId uuid.ProjectId, publicKey wgtypes.Key) error {
	response, err := restApiClient.DeleteProjectVpn(
		ctx,
		path.ProjectId{Id: projectId},
		body.PostProjectVpn{PublicKey: types.String(publicKey.String())},
	)
	if err != nil {
		return err
	}
	if err := response.Err(); err != nil && !errorsx.Is(err, errorsx.ErrorCode(errorCode.VpnPublicKeyNotFound)) {
		return err
	}
	return nil
}

func getOrCreatePrivateVpnKey(projectId uuid.ProjectId, cmdData *cmdBuilder.LoggedUserCmdData) (wgtypes.Key, error) {
	if vpnKey, exists := cmdData.VpnKeys[projectId]; exists {
		wgKey, err := wgtypes.ParseKey(vpnKey.Key)
		if err == nil {
			return wgKey, nil
		}

		cmdData.UxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.VpnPrivateKeyCorrupted)))
	}
	return createPrivateVpnKey(cmdData.UxBlocks)
}

func createPrivateVpnKey(uxBlocks uxBlock.UxBlocks) (wgtypes.Key, error) {
	vpnKey, err := wgtypes.GeneratePrivateKey()
	if err != nil {
		return wgtypes.Key{}, err
	}

	uxBlocks.PrintInfo(styles.InfoLine(i18n.T(i18n.VpnPrivateKeyCreated)))

	return vpnKey, nil
}

func saveVpnKey(cmdData *cmdBuilder.LoggedUserCmdData, project entity.Project, privateKey wgtypes.Key) error {
	_, err := cmdData.CliStorage.Update(func(data cliStorage.Data) cliStorage.Data {
		if data.ProjectVpnKeyRegistry == nil {
			data.ProjectVpnKeyRegistry = make(map[uuid.ProjectId]entity.VpnKey)
		}
		// An older API answer without the public zone leaves the domain empty.
		domain, _ := wg.TunnelDomain(project.PublicZone.Native())
		data.ProjectVpnKeyRegistry[project.Id] = entity.VpnKey{
			ProjectId:   project.Id,
			ProjectName: project.Name.Native(),
			Domain:      domain,
			Key:         privateKey.String(),
			CreatedAt:   time.Now(),
		}

		return data
	})
	return err
}

// rootCommands runs the root commands of one zcli command. In a batch, they wait until run, so that Windows asks for one approval for all of them.
// Otherwise each runs at once. done gets the error of its command, and the caller gets what done returns, from add or from run.
type rootCommands struct {
	batch   bool
	runRoot func(ctx context.Context, cmds []*cmdRunner.ExecCmd) []error
	cmds    []*cmdRunner.ExecCmd
	done    []func(err error) error
}

func (r *rootCommands) add(c *cmdRunner.ExecCmd, done func(err error) error) error {
	if !r.batch {
		_, err := cmdRunner.Run(c)
		// The cleanup of a dead tunnel runs ip or scutil, which AppArmor's profile of wg-quick does not confine.
		if c.Args[0] == "wg-quick" {
			err = wg.ExplainWgQuickError(err)
		}
		return done(err)
	}
	r.cmds = append(r.cmds, c)
	r.done = append(r.done, done)
	return nil
}

// run runs the commands that wait. If all of them failed the same way, as when the approval was refused, that error is returned once and alone.
func (r *rootCommands) run(ctx context.Context) error {
	cmds, done := r.cmds, r.done
	r.cmds, r.done = nil, nil
	if len(cmds) == 0 {
		return nil
	}
	results := r.runRoot(ctx, cmds)
	shared := results[0]
	var errs []error
	for i, err := range results {
		if err == nil || shared == nil || err.Error() != shared.Error() {
			shared = nil
		}
		if err = done[i](err); err != nil && !slices.ContainsFunc(errs, func(e error) bool { return e.Error() == err.Error() }) {
			errs = append(errs, err)
		}
	}
	if shared != nil && len(results) > 1 {
		return shared
	}
	return stderrors.Join(errs...)
}

// undoOnFailure keeps the text of a config that is replaced before its VPN is taken down. If the batch fails, undo writes it back,
// because the VPN still runs with it, and the next vpn up would take the new file for the settings that are connected.
func undoOnFailure(path string) (undo func()) {
	text, err := os.ReadFile(path)
	if err != nil {
		return func() {}
	}
	// The file is written in place, because the command may still hold it open, and Windows refuses to rename over an open file.
	return func() { _ = os.WriteFile(path, text, 0600) }
}

func wgQuickUp(ctx context.Context, root *rootCommands, filePath string, checkInstallation, dnsSetup bool) error {
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}
	return root.add(wg.UpCmd(ctx, filePath), func(err error) error { return err })
}

func wgQuickDown(ctx context.Context, root *rootCommands, filePath string, interfaceName string, checkInstallation, dnsSetup bool, done func(err error) error) error {
	if err := wg.CheckWgInstallation(checkInstallation, dnsSetup); err != nil {
		return err
	}
	if err := ensureConfigFile(filePath); err != nil {
		return err
	}
	return root.add(wg.DownCmd(ctx, filePath, interfaceName), done)
}

// ensureConfigFile creates an empty file if there is none, because wg-quick down needs only the name of a file.
func ensureConfigFile(filePath string) error {
	// A file that this user cannot read stays, because wg-quick reads it as root.
	if _, err := os.Lstat(filePath); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(filePath), 0755); err != nil {
		return err
	}
	f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return err
	}
	return f.Close()
}

// isVpnUp repeats the check until it passes, six times at most.
func isVpnUp(ctx context.Context, uxBlocks *uxBlock.Blocks, check func(ctx context.Context) error) bool {
	p := []uxHelpers.Process{
		{
			F: func(ctx context.Context, _ *uxHelpers.Process) error {
				for range 6 {
					if check(ctx) == nil {
						return nil
					}

					time.Sleep(time.Millisecond * 500)
				}
				return errors.New(i18n.T(i18n.VpnPingFailed))
			},
			RunningMessage: i18n.T(i18n.VpnCheckingConnection),
		},
	}

	err := uxHelpers.ProcessCheckWithSpinner(ctx, uxBlocks, p)

	return err == nil
}
