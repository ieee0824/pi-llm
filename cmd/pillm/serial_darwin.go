package main

import (
	"io"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

type serial int

// An interrupted poll or a false readiness notification is not I/O progress.
// Keep the original monotonic deadline through both kinds of retry.
func (fd serial) waitUntil(event int16, deadline time.Time) error {
	p := []unix.PollFd{{Fd: int32(fd), Events: event}}
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return os.ErrDeadlineExceeded
		}
		n, e := unix.Poll(p, int((left+time.Millisecond-1)/time.Millisecond))
		if e == unix.EINTR {
			continue
		}
		if e != nil {
			return e
		}
		if n == 0 {
			return os.ErrDeadlineExceeded
		}
		if p[0].Revents&event == 0 {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
}
func (fd serial) Read(b []byte) (int, error) {
	if len(b) == 0 {
		return 0, nil
	}
	deadline := time.Now().Add(time.Minute)
	for {
		if e := fd.waitUntil(unix.POLLIN, deadline); e != nil {
			return 0, e
		}
		n, e := unix.Read(int(fd), b)
		if e == unix.EAGAIN || e == unix.EINTR {
			continue
		}
		if n == 0 && e == nil {
			e = io.EOF
		}
		return max(n, 0), e
	}
}
func (fd serial) Write(b []byte) (int, error) {
	done := 0
	deadline := time.Now().Add(5 * time.Second)
	for done < len(b) {
		if e := fd.waitUntil(unix.POLLOUT, deadline); e != nil {
			return done, e
		}
		n, e := unix.Write(int(fd), b[done:])
		if e == unix.EAGAIN || e == unix.EINTR {
			continue
		}
		if e != nil {
			return done, e
		}
		if n == 0 {
			return done, io.ErrShortWrite
		}
		done += n
		deadline = time.Now().Add(5 * time.Second)
	}
	return done, nil
}
func withPort(path string, fn func(io.ReadWriter) error) error {
	fd, e := unix.Open(path, unix.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if e != nil {
		return e
	}
	defer unix.Close(fd)
	old, e := unix.IoctlGetTermios(fd, unix.TIOCGETA)
	if e != nil {
		return e
	}
	t := *old
	t.Iflag = 0
	t.Oflag = 0
	t.Lflag = 0
	t.Cflag = unix.CS8 | unix.CREAD | unix.CLOCAL
	t.Ispeed = unix.B115200
	t.Ospeed = unix.B115200
	t.Cc[unix.VMIN] = 1
	t.Cc[unix.VTIME] = 0
	if e = unix.IoctlSetTermios(fd, unix.TIOCSETAF, &t); e != nil {
		return e
	}
	defer unix.IoctlSetTermios(fd, unix.TIOCSETA, old)
	return fn(serial(fd))
}
