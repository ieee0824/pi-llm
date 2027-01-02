package boot

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"golang.org/x/sys/unix"
)

const (
	loader = 0
	app    = 1
)

type links struct {
	sockets [2]*net.TCPListener
	peer    string
	vm      bool
}

func listen(vm bool) (*links, error) {
	l := &links{vm: vm, peer: q4.Peer}
	ip := q4.Host
	if vm {
		ip = "127.0.0.1"
		l.peer = ip
	}
	for i, port := range []int{q4.Port + 1, q4.Port} {
		if vm {
			port = 0
		}
		srv, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(ip), Port: port})
		if err != nil {
			l.close()
			return nil, err
		}
		l.sockets[i] = srv
	}
	return l, nil
}
func (l *links) close() {
	for _, s := range l.sockets {
		if s != nil {
			s.Close()
		}
	}
}
func (l *links) port(i int) int { return l.sockets[i].Addr().(*net.TCPAddr).Port }

// Wait on both TCP listeners without consuming a connection. An unexpected
// combination is ambiguous and must not trigger QUIT or an EFI transfer.
func (l *links) wait(ctx context.Context) (int, error) {
	a, err := l.sockets[loader].SyscallConn()
	if err != nil {
		return 0, err
	}
	b, err := l.sockets[app].SyscallConn()
	if err != nil {
		return 0, err
	}
	until := time.Now().Add(180 * time.Second)
	for time.Now().Before(until) {
		if err = ctx.Err(); err != nil {
			return 0, err
		}
		var n int
		var fds []unix.PollFd
		var inner, pollErr error
		err = a.Control(func(x uintptr) {
			inner = b.Control(func(y uintptr) {
				fds = []unix.PollFd{{Fd: int32(x), Events: unix.POLLIN}, {Fd: int32(y), Events: unix.POLLIN}}
				n, pollErr = unix.Poll(fds, 250)
			})
		})
		if err != nil || inner != nil {
			return 0, errors.Join(err, inner)
		}
		if pollErr == unix.EINTR {
			continue
		}
		if pollErr != nil {
			return 0, pollErr
		}
		if n == 0 {
			continue
		}
		if n == 1 {
			for i, fd := range fds {
				if fd.Revents == unix.POLLIN {
					return i, nil
				}
			}
		}
		return 0, errors.New("ambiguous launcher/application event")
	}
	return 0, errors.New("timed out waiting for launcher/application")
}
func (l *links) accept(i int) (*q4.Channel, error) {
	srv := l.sockets[i]
	if err := srv.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		return nil, err
	}
	c, err := srv.AcceptTCP()
	if err != nil {
		return nil, err
	}
	if c.RemoteAddr().(*net.TCPAddr).IP.String() != l.peer || c.LocalAddr().String() != srv.Addr().String() {
		c.Close()
		return nil, errors.New("unexpected NUC endpoint")
	}
	q := q4.NewChannel(c)
	q.Timeout = 150 * time.Second
	return q, nil
}
func (l *links) connect(ctx context.Context, i int) (*q4.Channel, error) {
	got, err := l.wait(ctx)
	if err != nil {
		return nil, err
	}
	if got != i {
		return nil, errors.New("unexpected launcher/application order")
	}
	return l.accept(i)
}
func (l *links) load(ctx context.Context, key ed25519.PrivateKey, blob []byte) error {
	q, err := l.connect(ctx, loader)
	if err != nil {
		return err
	}
	defer q.Close()
	return sendEFI(q, key, blob)
}
func (l *links) returned(ctx context.Context, key ed25519.PrivateKey) error {
	q, err := l.connect(ctx, loader)
	if err != nil {
		return err
	}
	defer q.Close()
	_, err = challenge(q, key)
	return err
}
func (l *links) offer(ctx context.Context, key ed25519.PrivateKey, blob []byte, log io.Writer) (*q4.Channel, error) {
	for attempt := 1; attempt <= 2; attempt++ {
		launch, err := l.connect(ctx, loader)
		if err != nil {
			return nil, err
		}
		fmt.Fprintln(log, "EFI offer", attempt)
		err = sendEFI(launch, key, blob)
		launch.Close()
		if err != nil {
			if attempt == 2 || !q4.TransportError(err) {
				return nil, err
			}
			fmt.Fprintln(log, "EFI transfer interrupted")
			continue
		}
		fmt.Fprintln(log, "EFI VERIFIED", attempt)
		got, err := l.wait(ctx)
		if err != nil {
			return nil, err
		}
		if got == app {
			return l.accept(app)
		}
		// VERIFIED precedes StartImage. Only the paired launcher returning
		// before the application permits a second offer of the same bytes.
	}
	return nil, errors.New("launcher returned twice before application")
}
