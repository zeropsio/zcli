package nettools

import (
	"context"
	"net"
	"os/exec"
	"runtime"
)

// LookupHost asks the system for an address as other programs do. On Linux, Go itself reads only /etc/resolv.conf.
func LookupHost(ctx context.Context, host string) error {
	if runtime.GOOS == "linux" {
		return exec.CommandContext(ctx, "getent", "ahosts", host).Run()
	}
	_, err := net.DefaultResolver.LookupHost(ctx, host)
	return err
}
