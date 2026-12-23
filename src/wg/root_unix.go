//go:build !windows

package wg

import (
	"context"
	"os"

	"github.com/zeropsio/zcli/src/cmdRunner"
)

// asRoot runs a command as root, through sudo unless zcli runs as root already.
func asRoot(ctx context.Context, name string, args ...string) *cmdRunner.ExecCmd {
	if os.Geteuid() == 0 {
		return cmdRunner.CommandContext(ctx, name, args...)
	}
	return cmdRunner.CommandContext(ctx, "sudo", append([]string{"--", name}, args...)...)
}
