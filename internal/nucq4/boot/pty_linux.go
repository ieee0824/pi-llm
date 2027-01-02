package boot

import (
	"fmt"

	"golang.org/x/sys/unix"
)

const getTerm, setTerm = unix.TCGETS, unix.TCSETS

func slaveName(master int) (string, error) {
	if err := unix.IoctlSetPointerInt(master, unix.TIOCSPTLCK, 0); err != nil {
		return "", err
	}
	n, err := unix.IoctlGetInt(master, unix.TIOCGPTN)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("/dev/pts/%d", n), nil
}
