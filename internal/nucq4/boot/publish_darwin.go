package boot

import "golang.org/x/sys/unix"

func publish(tmp, path string) error { return unix.RenamexNp(tmp, path, unix.RENAME_EXCL) }
