//go:build !darwin && !linux && !freebsd && !openbsd && !netbsd && !dragonfly

package piqueue

import (
	"errors"
	"os"
)

func lock(string, bool) (*os.File, error) {
	return nil, errors.New("measurement queue requires flock")
}
