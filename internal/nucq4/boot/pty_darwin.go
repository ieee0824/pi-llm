package boot

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

const getTerm, setTerm = unix.TIOCGETA, unix.TIOCSETA

func slaveName(master int) (string, error) {
	for _, req := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if err := unix.IoctlSetInt(master, req, 0); err != nil {
			return "", err
		}
	}
	var name [128]byte
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(master), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); e != 0 {
		return "", e
	}
	return unix.ByteSliceToString(name[:]), nil
}
