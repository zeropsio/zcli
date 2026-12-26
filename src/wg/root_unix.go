//go:build !windows

package wg

import (
	"context"
	"os"
	"os/exec"
	"syscall"

	"github.com/zeropsio/zcli/src/cmdRunner"
)

// RootBatch is false, because sudo asks for the password once for a while, so each root command runs at once.
const RootBatch = false

// RunRoot runs the root commands one by one and returns the error of each.
func RunRoot(_ context.Context, cmds []*cmdRunner.ExecCmd) []error {
	errs := make([]error, len(cmds))
	for i, c := range cmds {
		_, errs[i] = cmdRunner.Run(c)
	}
	return errs
}

// asRoot runs a command as root, through sudo unless zcli runs as root already.
func asRoot(ctx context.Context, name string, args ...string) *cmdRunner.ExecCmd {
	if os.Geteuid() == 0 {
		return cmdRunner.CommandContext(ctx, name, args...)
	}
	return cmdRunner.CommandContext(ctx, "sudo", append([]string{"--", name}, args...)...)
}

// WithoutPasswordWait starts the command in a session of its own if sudo would ask for a password and this process has no terminal to ask on.
// sudo then ends at once with its own words instead of waiting for ever. With a terminal behind a redirected stdin, sudo asks there.
func WithoutPasswordWait(ctx context.Context, c *cmdRunner.ExecCmd) *cmdRunner.ExecCmd {
	if tty, err := os.Open("/dev/tty"); err == nil {
		_ = tty.Close()
		return c
	}
	if exec.CommandContext(ctx, "sudo", "-n", "true").Run() == nil {
		return c
	}
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c
}
