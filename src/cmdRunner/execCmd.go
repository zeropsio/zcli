package cmdRunner

import (
	"context"
	"os/exec"
)

type Func func(ctx context.Context) error

func CommandContext(ctx context.Context, cmd string, args ...string) *ExecCmd {
	return &ExecCmd{
		Cmd: exec.CommandContext(ctx, cmd, args...),
		ctx: ctx,
	}
}

type ExecCmd struct {
	*exec.Cmd
	//nolint:containedctx
	ctx     context.Context
	before  Func
	after   Func
	display string
}

// SetDisplay sets the command line that String and errors show instead of the one that runs, for a command wrapped in a script.
func (e *ExecCmd) SetDisplay(display string) *ExecCmd {
	e.display = display
	return e
}

func (e *ExecCmd) String() string {
	if e.display != "" {
		return e.display
	}
	return e.Cmd.String()
}

func (e *ExecCmd) SetBefore(f Func) *ExecCmd {
	e.before = f
	return e
}

func (e *ExecCmd) execBefore() error {
	if e.before == nil {
		return nil
	}
	return e.before(e.ctx)
}

func (e *ExecCmd) SetAfter(f Func) *ExecCmd {
	e.after = f
	return e
}

func (e *ExecCmd) execAfter() error {
	if e.after == nil {
		return nil
	}
	return e.after(e.ctx)
}
