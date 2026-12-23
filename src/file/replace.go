package file

import (
	"io"
	"os"
	"path/filepath"

	"github.com/pkg/errors"
)

// Replace writes the whole file again. The rename at the end is atomic, so a reader never finds the file missing or half written.
func Replace(filePath string, fileMode os.FileMode, write func(f io.Writer) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(filePath), filepath.Base(filePath)+".*.tmp")
	if err != nil {
		return errors.WithStack(err)
	}
	defer func() {
		if err != nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}()

	if err := os.Chmod(f.Name(), fileMode); err != nil {
		return errors.WithStack(err)
	}
	if err := write(f); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return errors.WithStack(err)
	}
	if err := f.Close(); err != nil {
		return errors.WithStack(err)
	}
	return errors.WithStack(rename(f.Name(), filePath))
}
