//go:build !linux && !darwin && !windows

package preset

import (
	"errors"
	"os"
)

func renameStarterNoReplace(_ *os.File, _ string, _ *os.File, _ string) error {
	return errors.ErrUnsupported
}

func removeStarterDirectory(_ *os.File, _ string, _ os.FileInfo) error {
	return errors.ErrUnsupported
}
