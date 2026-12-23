package nettools

import (
	"net"
	"net/netip"
)

// InterfaceAddrs lists the addresses of this computer.
func InterfaceAddrs() ([]netip.Addr, error) {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil, err
	}
	var out []netip.Addr
	for _, addr := range addrs {
		if ipNet, ok := addr.(*net.IPNet); ok {
			if a, ok := netip.AddrFromSlice(ipNet.IP); ok {
				out = append(out, a.Unmap())
			}
		}
	}
	return out, nil
}
