//go:build !linux && !darwin && !windows

package preset

import (
	"errors"
	"os"
)

func renameStarterNoReplace(_ *os.File, _ string, _ *os.File, _ string) error {
	return errors.ErrUnsupported
}
