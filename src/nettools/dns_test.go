package nettools

import (
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"
)

func listen(t *testing.T) net.Listener {
	t.Helper()
	listener, err := new(net.ListenConfig).Listen(t.Context(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	return listener
}

// serveDns answers every question over TCP with one address, or refuses it.
func serveDns(t *testing.T, refuse bool) netip.AddrPort {
	t.Helper()
	listener := listen(t)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				for {
					var size uint16
					if binary.Read(conn, binary.BigEndian, &size) != nil {
						return
					}
					question := make([]byte, size)
					if _, err := io.ReadFull(conn, question); err != nil {
						return
					}
					// The answer repeats the question and points its name at offset 12.
					end := 12
					for question[end] != 0 {
						end += int(question[end]) + 1
					}
					end += 5
					answer := append([]byte{question[0], question[1], 0x81, 0x80, 0, 1, 0, 0, 0, 0, 0, 0}, question[12:end]...)
					isTypeA := question[end-3] == 1
					switch {
					case refuse:
						answer[3] |= 2
					case isTypeA:
						answer[7] = 1
						answer = append(answer, 0xc0, 12, 0, 1, 0, 1, 0, 0, 0, 60, 0, 4, 10, 4, 4, 10)
					}
					_ = binary.Write(conn, binary.BigEndian, uint16(len(answer)))
					_, _ = conn.Write(answer)
				}
			}()
		}
	}()
	return netip.MustParseAddrPort(listener.Addr().String())
}

func TestAskDnsServer(t *testing.T) {
	require.NoError(t, AskDnsServer(t.Context(), serveDns(t, false), "core.zone1.zerops-project"))
	require.Error(t, AskDnsServer(t.Context(), serveDns(t, true), "core.zone1.zerops-project"))

	closed := listen(t)
	require.NoError(t, closed.Close())
	require.Error(t, AskDnsServer(t.Context(), netip.MustParseAddrPort(closed.Addr().String()), "core.zone1.zerops-project"))
}

func TestLookupHost(t *testing.T) {
	require.NoError(t, LookupHost(t.Context(), "localhost"))
	require.Error(t, LookupHost(t.Context(), "core.zone1.invalid"))
}
