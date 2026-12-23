package serviceLogs

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFixTimestamp(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"six fractional digits", "2024-01-02T03:04:05.123456Z", "2024-01-02T03:04:05.123456Z"},
		{"short fractional digits", "2024-01-02T03:04:05.5Z", "2024-01-02T03:04:05.500000Z"},
		{"whole second", "2024-01-02T03:04:05Z", "2024-01-02T03:04:05.000000Z"},
		{"nanosecond precision", "2024-01-02T03:04:05.123456789Z", "2024-01-02T03:04:05.123456Z"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, fixTimestamp(tt.in))
		})
	}
}

func TestRfc3164TimeFormatAfterFixTimestamp(t *testing.T) {
	for _, in := range []string{
		"2024-01-02T03:04:05Z",
		"2024-01-02T03:04:05.5Z",
		"2024-01-02T03:04:05.123456789Z",
	} {
		t.Run(in, func(t *testing.T) {
			require.Equal(t, "Jan 02 03:04:05", rfc3164TimeFormat(fixTimestamp(in)))
		})
	}
}
