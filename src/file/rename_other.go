//go:build !windows

package file

import "os"

func rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}
