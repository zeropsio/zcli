//go:build !windows

package wg

// LeftoverTunnels lists nothing, because a dead tunnel keeps its name among the interfaces.
func LeftoverTunnels() []string {
	return nil
}
