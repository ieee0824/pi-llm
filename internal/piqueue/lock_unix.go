//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package piqueue

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// The inode of either lock is permanent. Close releases the lock, including
// after SIGKILL. Never infer ownership from a heartbeat or a PID.
func lock(path string, try bool) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	op := unix.LOCK_EX
	if try {
		op |= unix.LOCK_NB
	}
	for {
		err = unix.Flock(int(f.Fd()), op)
		if err != unix.EINTR {
			break
		}
	}
	if err != nil {
		f.Close()
		if try && errors.Is(err, unix.EWOULDBLOCK) {
			return nil, ErrBusy
		}
		return nil, err
	}
	return f, nil
}
