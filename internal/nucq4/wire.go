// Package nucq4 speaks the resident Qwen4 guest protocol. The Mac listens.
// Only the directly attached NUC may connect to the hardware listener.
package nucq4

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	Host       = "10.0.2.100"
	Peer       = "10.0.2.15"
	Port       = 24041
	State      = "VSTATE 1 0 1 0 231 743 228 2688"
	Missing    = "ERROR Q4 command"
	NoSession  = "ERROR Q4 session"
	PageSize   = 64 << 20
	FrameSize  = 4 << 20
	ModelSize  = 32897838496
	Pages      = (ModelSize + PageSize - 1) / PageSize
	VocabSize  = 248320
	MaxContext = 32768
	MaxOutput  = 1024
)

var ErrBounds = errors.New("question bounds")
var ErrBusy = errors.New("NUC is busy")

type Limits struct{ Context, Output int }

var CurrentLimits = Limits{MaxContext, MaxOutput}

type Status struct{ Pages, Wide, Checked int }
type Memory struct {
	Pages, Allocated, Runtime, Free, Largest int
}
type Hello struct {
	Status
	State string
}

type Channel struct {
	conn    net.Conn
	reader  *bufio.Reader
	Timeout time.Duration
	// Log is for public boot/transfer checks only. No private requests.
	Log io.Writer
}

func NewChannel(c net.Conn) *Channel {
	return &Channel{conn: c, reader: bufio.NewReaderSize(c, 8192), Timeout: 180 * time.Second}
}

func (q *Channel) Close() error { return q.conn.Close() }

func (q *Channel) WriteAll(b []byte) error {
	if err := q.conn.SetWriteDeadline(time.Now().Add(q.Timeout)); err != nil {
		return err
	}
	n, err := q.conn.Write(b)
	if err == nil && n != len(b) {
		return io.ErrShortWrite
	}
	return err
}

func (q *Channel) Send(cmd string) error {
	limit := 32767
	for _, prefix := range []string{"Q4 ASK ", "Q4 DRAFT ASK "} {
		if strings.HasPrefix(cmd, prefix) {
			limit = len(prefix+"1024 1") + 7*MaxContext
		}
	}
	if len(cmd) > limit || len(cmd) == 0 {
		return errors.New("outgoing frame length")
	}
	for i := range len(cmd) {
		if cmd[i] < 32 || cmd[i] >= 127 {
			return errors.New("outgoing frame character")
		}
	}
	if q.Log != nil {
		if strings.HasPrefix(cmd, "Q4 SESSION USE ") || strings.HasPrefix(cmd, "Q4 ASK ") || strings.HasPrefix(cmd, "Q4 DRAFT ASK ") {
			return errors.New("private frames cannot be logged")
		}
		if _, err := fmt.Fprintln(q.Log, ">", cmd); err != nil {
			return err
		}
	}
	return q.WriteAll([]byte(cmd + "\n"))
}

func (q *Channel) Line() (string, error) {
	if err := q.conn.SetReadDeadline(time.Now().Add(q.Timeout)); err != nil {
		return "", err
	}
	b, err := q.reader.ReadSlice('\n')
	if err != nil {
		return "", err
	}
	for _, c := range b[:len(b)-1] {
		if c < 32 || c >= 127 {
			return "", errors.New("malformed guest line")
		}
	}
	s := string(b[:len(b)-1])
	if q.Log != nil {
		if _, err = fmt.Fprintln(q.Log, s); err != nil {
			return "", err
		}
	}
	return s, nil
}

func (q *Channel) Expect(want string) error {
	got, err := q.Line()
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("NUC expected %.90q, received %.90q", want, got)
	}
	return nil
}
func (q *Channel) Ask(cmd string) (string, error) {
	if err := q.Send(cmd); err != nil {
		return "", err
	}
	return q.Line()
}
func (q *Channel) Check(cmd, want string) error {
	if err := q.Send(cmd); err != nil {
		return err
	}
	return q.Expect(want)
}
func (q *Channel) Set(cmd string) error { return q.Check(cmd, cmd) }
func (q *Channel) Capability(name string) (bool, error) {
	s, err := q.Ask("Q4 " + name)
	if err != nil || s == Missing {
		return false, err
	}
	if s != "Q4 "+name+" 1" {
		return false, fmt.Errorf("invalid %s capability", name)
	}
	return true, nil
}

// Numbers parses exactly n unsigned decimal fields after a command echo.
func Numbers(line, prefix string, n int) ([]int, error) {
	tail, ok := strings.CutPrefix(line, prefix+" ")
	parts := strings.Split(tail, " ")
	if !ok || len(parts) != n {
		return nil, fmt.Errorf("malformed %s receipt", prefix)
	}
	vs := make([]int, n)
	for i, s := range parts {
		v, err := strconv.Atoi(s)
		if err != nil || v < 0 || strconv.Itoa(v) != s {
			return nil, fmt.Errorf("invalid %s value", prefix)
		}
		vs[i] = v
	}
	return vs, nil
}
func (q *Channel) Counts(cmd string, n int) ([]int, error) {
	line, err := q.Ask(cmd)
	if err != nil {
		return nil, err
	}
	return Numbers(line, cmd, n)
}

func (q *Channel) Status(vm bool) (Status, error) {
	a, err := q.Counts("Q4 STATUS", 8)
	if err != nil {
		return Status{}, err
	}
	if a[0] != 1 || a[1] > 1 || (!vm && a[1] != 1) || a[2] > Pages || a[3] != Pages || a[4] != min(ModelSize, a[2]*PageSize) || a[5] != ModelSize || a[6] > 1 || a[7] != 0 {
		return Status{}, errors.New("invalid Q4 model, upload or CPU state")
	}
	return Status{a[2], a[1], a[6]}, nil
}
func (q *Channel) Memory(pages int) (Memory, error) {
	a, err := q.Counts("Q4 MEMORY", 5)
	if err != nil {
		return Memory{}, err
	}
	if a[0] != pages || pages > Pages || a[1] != (min(ModelSize, pages*PageSize)+4095)&^4095 || a[2] > 1 || a[2] == 1 && pages != Pages || a[3]%4096 != 0 || a[4]%4096 != 0 || a[4] > a[3] {
		return Memory{}, errors.New("invalid Q4 memory")
	}
	return Memory{a[0], a[1], a[2], a[3], a[4]}, nil
}
func (q *Channel) CheckState(h Hello, vm bool) error {
	if err := q.Check("VSTATE", h.State); err != nil {
		return err
	}
	s, err := q.Status(vm)
	if err != nil {
		return err
	}
	if s != h.Status {
		return errors.New("モデルの常駐状態が変わりました")
	}
	return nil
}
func (q *Channel) Hello(vm, check bool) (Hello, error) {
	var h Hello
	if err := q.Expect("READY pillm-nuc/1"); err != nil {
		return h, err
	}
	if err := q.Check("PING", "PONG"); err != nil {
		return h, err
	}
	if err := q.Check("CAPS", "RAM 1"); err != nil {
		return h, err
	}
	state, err := q.Ask("VSTATE")
	if err != nil {
		return h, err
	}
	if _, err = Numbers(state, "VSTATE", 8); err != nil || !vm && state != State {
		return h, errors.New("unsupported VSTATE")
	}
	h.State = state
	h.Status, err = q.Status(vm)
	if err != nil {
		return h, err
	}
	if check {
		if err = q.Check("Q4 CHECK", fmt.Sprint("Q4 CHECK 80 ", h.Wide)); err != nil {
			return h, err
		}
		h.Checked = 1
		err = q.CheckState(h, vm)
	}
	return h, err
}
func (q *Channel) Limits() (Limits, error) {
	reply, err := q.Ask("Q4 LIMITS")
	if err != nil {
		return Limits{}, err
	}
	switch reply {
	case Missing:
		return Limits{2048, 128}, nil
	case "Q4 LIMITS 4096 1024":
		return Limits{4096, 1024}, nil
	case "Q4 LIMITS 32768 1024":
		return CurrentLimits, nil
	}
	return Limits{}, errors.New("unsupported Q4 limits")
}

type OpenFunc func(context.Context, time.Duration) (*Channel, error)

func Accept(ctx context.Context, timeout time.Duration) (*Channel, error) {
	l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.ParseIP(Host), Port: Port})
	if err != nil {
		return nil, err
	}
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	if err = l.SetDeadline(time.Now().Add(timeout)); err != nil {
		return nil, err
	}
	c, err := l.AcceptTCP()
	if err != nil {
		return nil, err
	}
	if c.RemoteAddr().(*net.TCPAddr).IP.String() != Peer {
		c.Close()
		return nil, errors.New("unexpected NUC peer")
	}
	return NewChannel(c), nil
}

// Board is either per-request or owned by one OpenCode process. Only an idle
// transport probe can trigger reconnection. A started ASK is never replayed.
type Board struct {
	Open       OpenFunc
	Persistent bool
	Timeout    time.Duration
	busy       atomic.Bool
	q          *Channel
	hello      Hello
}

func (b *Board) timeout() time.Duration {
	if b.Timeout > 0 {
		return b.Timeout
	}
	return 10 * time.Second
}

func (b *Board) drop(clean bool) error {
	if b.q == nil {
		return nil
	}
	c := b.q
	b.q = nil
	defer c.Close()
	if !clean {
		return nil
	}
	c.Timeout = b.timeout()
	return c.Check("DETACH", "DETACHED")
}
func (b *Board) Close() error {
	if !b.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	defer b.busy.Store(false)
	return b.drop(true)
}
func (b *Board) With(ctx context.Context, fn func(*Channel, Hello) error) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	if !b.busy.CompareAndSwap(false, true) {
		return ErrBusy
	}
	defer b.busy.Store(false)
	clean := false
	defer func() {
		if !b.Persistent || !clean {
			if e := b.drop(clean); err == nil {
				err = e
			}
		}
	}()
	if b.q != nil {
		orig := b.q.Timeout
		b.q.Timeout = b.timeout()
		err = b.q.Check("PING", "PONG")
		if err == nil {
			err = b.q.CheckState(b.hello, false)
		}
		b.q.Timeout = orig
		if err != nil {
			if !TransportError(err) {
				return err
			}
			b.drop(false)
		}
	}
	if b.q == nil {
		open := b.Open
		if open == nil {
			open = Accept
		}
		b.q, err = open(ctx, b.timeout())
		if err != nil {
			return err
		}
		b.hello, err = b.q.Hello(false, true)
		if err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	err = fn(b.q, b.hello)
	clean = err == nil
	return err
}
func TransportError(err error) bool {
	var op *net.OpError
	return errors.As(err, &op) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) || errors.Is(err, io.ErrClosedPipe)
}
