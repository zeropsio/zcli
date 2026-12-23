package nettools

import (
	"context"
	"net"
	"net/netip"
	"os/exec"
	"runtime"
)

// AskDnsServer asks one DNS server for a host. It uses TCP, so an answer also proves that connections to the server work.
func AskDnsServer(ctx context.Context, server netip.AddrPort, host string) error {
	_, err := serverResolver(server).LookupHost(ctx, host+".")
	return err
}

// ReverseName asks one DNS server for the name of an address. The name ends with a dot.
func ReverseName(ctx context.Context, server netip.AddrPort, addr netip.Addr) (string, error) {
	names, err := serverResolver(server).LookupAddr(ctx, addr.String())
	if err != nil || len(names) == 0 {
		return "", err
	}
	return names[0], nil
}

// serverResolver asks only the given DNS server, over TCP.
func serverResolver(server netip.AddrPort) *net.Resolver {
	return &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return new(net.Dialer).DialContext(ctx, "tcp", server.String())
		},
	}
}

// LookupHost looks a host up as other programs do. On Linux the lookup of Go reads only /etc/resolv.conf, so getent answers there.
func LookupHost(ctx context.Context, host string) error {
	if getent, err := exec.LookPath("getent"); err == nil && runtime.GOOS == "linux" {
		return exec.CommandContext(ctx, getent, "ahosts", host).Run()
	}
	_, err := net.DefaultResolver.LookupHost(ctx, host)
	return err
}
