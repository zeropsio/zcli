package wg

import (
	"context"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/constants"
)

// LockTunnels keeps other zcli processes from changing the tunnels in dir until unlock.
// If two wg-quick start the same tunnel at once, the one that fails deletes the interface of the other.
// If another process holds the lock, waiting is called once.
func LockTunnels(ctx context.Context, dir string, waiting func()) (unlock func(), err error) {
	lock := flock.New(filepath.Join(dir, constants.WgTunnelsLockFile), flock.SetPermissions(0644))
	locked, err := lock.TryLock()
	if err == nil && !locked {
		waiting()
		_, err = lock.TryLockContext(ctx, 200*time.Millisecond)
	}
	if err != nil {
		return nil, errors.WithStack(err)
	}
	return func() { _ = lock.Unlock() }, nil
}
