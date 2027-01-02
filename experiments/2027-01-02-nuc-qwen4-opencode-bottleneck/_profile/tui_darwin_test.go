// PTY support adapted from ../2027-01-02-nuc-qwen4-opencode-go/terminal_darwin.go.
package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http/httptest"
	"os"
	"regexp"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
	"unsafe"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
	"golang.org/x/sys/unix"
)

func pty() (*os.File, *os.File, error) {
	fd, e := unix.Open("/dev/ptmx", unix.O_NOCTTY|unix.O_RDWR|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if e != nil {
		return nil, nil, e
	}
	m := os.NewFile(uintptr(fd), "pty")
	fail := func(e error) (*os.File, *os.File, error) { m.Close(); return nil, nil, e }
	for _, req := range []uint{unix.TIOCPTYGRANT, unix.TIOCPTYUNLK} {
		if e = unix.IoctlSetInt(fd, req, 0); e != nil {
			return fail(e)
		}
	}
	var name [128]byte
	if _, _, e := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), unix.TIOCPTYGNAME, uintptr(unsafe.Pointer(&name[0]))); e != 0 {
		return fail(e)
	}
	slave, e := os.OpenFile(unix.ByteSliceToString(name[:]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if e != nil {
		return fail(e)
	}
	if e = unix.IoctlSetWinsize(fd, unix.TIOCSWINSZ, &unix.Winsize{Row: 36, Col: 140}); e != nil {
		slave.Close()
		return fail(e)
	}
	return m, slave, nil
}

var ansi = regexp.MustCompile("\\x1b\\][^\\x07\\x1b]*(?:\\x07|\\x1b\\\\)|\\x1b\\[[0-?]*[ -/]*[@-~]")

// A private, single-use pseudo-terminal. Never save screen captures or
// forward the user's stdin. The only keys sent are the fixed tasks and /exit.
type screen struct {
	ctx    context.Context
	master *os.File
	buf    [65536]byte
	tail   []byte
}

func (s *screen) read() ([]byte, time.Time, error) {
	if e := s.ctx.Err(); e != nil {
		return nil, time.Time{}, e
	}
	fd := int(s.master.Fd())
	n, e := unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 35)
	if e == unix.EINTR {
		return nil, time.Time{}, nil
	}
	if e != nil || n == 0 {
		return nil, time.Time{}, e
	}
	n, e = unix.Read(fd, s.buf[:])
	now := time.Now()
	if e == unix.EAGAIN || e == unix.EINTR {
		return nil, now, nil
	}
	if e != nil || n == 0 {
		return nil, now, errors.New("OpenCode closed PTY")
	}
	// Keep a small suffix to complete split ANSI control sequences and words.
	before := ansi.ReplaceAll(s.tail, nil)
	all := append(s.tail, s.buf[:n]...)
	plain := ansi.ReplaceAll(all, nil)
	s.tail = append([]byte(nil), all[max(0, len(all)-256):]...)
	if bytes.Contains(plain, []byte("Permission required")) || bytes.Contains(plain, []byte("Allow once")) {
		return nil, now, errors.New("unexpected permission request, no keys sent")
	}
	if bytes.Contains(plain, []byte("先読みを停止")) || bytes.Contains(plain, []byte("先読み無効")) {
		return nil, now, errors.New("small draft disabled")
	}
	// A carried-over word is not another display. Keep at most the
	// unfinished part of each keyword when the read splits a word.
	i := 0
	for i < len(before) && i < len(plain) && before[i] == plain[i] {
		i++
	}
	for _, marker := range []string{"def", "Qwen4", "readyvalue"} {
		for k := min(i, len(marker)-1); k > 0; k-- {
			if bytes.HasSuffix(plain[:i], []byte(marker[:k])) && bytes.HasPrefix(plain[i:], []byte(marker[k:])) {
				return plain[i-k:], now, nil
			}
		}
	}
	return plain[i:], now, nil
}

func (s *screen) drain(d time.Duration) error {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if _, _, err := s.read(); err != nil {
			return err
		}
	}
	return nil
}

func (s *screen) send(text string) (time.Time, error) {
	if _, err := s.master.WriteString(text); err != nil {
		return time.Time{}, err
	}
	if err := s.drain(450 * time.Millisecond); err != nil {
		return time.Time{}, err
	}
	s.tail = nil
	_, err := s.master.WriteString("\r")
	return time.Now(), err
}

type sentTimes struct{ marker, flushed, name, end, line time.Time }

func uiSession(t *testing.T, pair int, arm string) (r uiRecord, err error) {
	r.Pair, r.Arm = pair, arm
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	home := t.TempDir()
	key := randomID(32)
	sends := make(chan sentTimes, 1)
	var count atomic.Int32
	h := newHandler(key, q4.CurrentLimits, func(string, int) ([]int, error) { return []int{1, 2, 3}, nil },
		func(ctx context.Context, req q4.Request, emit func(string)) (*q4.Result, error) {
			if count.Add(1) != 1 {
				return nil, errors.New("unexpected extra request")
			}
			// Only the wrapper differs. An equally paced identifier after def
			// distinguishes client buffering from the marker itself appearing in UI chrome.
			chunks := []string{"\n", "\n", "def", " readyvalue", "(", "xs", ")", ":", "\n", "    ", "total", " =", " 0", "\n", "    ", "for", " x", " in", " xs", ":", "\n", "        ", "total", " +=", " x", "\n", "    ", "return", " total", "\n", "\n"}
			if arm == "B" {
				chunks[0] = "\x60\x60\x60python"
				chunks[len(chunks)-1] = "\x60\x60\x60"
			}
			var ts sentTimes
			epoch := time.Now().Add(350 * time.Millisecond)
			for i, chunk := range chunks {
				deadline := epoch.Add(time.Duration(i) * 100 * time.Millisecond)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(time.Until(deadline)):
				}
				switch i {
				case 2:
					ts.marker = time.Now()
				case 3:
					ts.name = time.Now()
				case 8:
					ts.line = time.Now()
				}
				emit(chunk)
				if i == 2 {
					ts.flushed = time.Now()
				}
			}
			ts.end = time.Now()
			sends <- ts
			return &q4.Result{Tokens: make([]q4.Prediction, len(chunks)+1), EOG: true}, nil
		})
	h.dedicated, h.fast = true, true
	srv := httptest.NewServer(h)
	defer srv.Close()
	addr := srv.Listener.Addr().(*net.TCPAddr)
	if !addr.IP.IsLoopback() {
		return r, errors.New("requires loopback")
	}
	content, err := json.Marshal(config(addr.Port, key, false, q4.CurrentLimits))
	if err != nil {
		return r, err
	}
	cmd, err := client(ctx, home, false, nil)
	if err != nil {
		return r, err
	}
	cmd.Env = append(cmd.Env, "TERM=xterm-256color", "OPENCODE_CONFIG_CONTENT="+string(content))
	m, slave, err := pty()
	if err != nil {
		return r, err
	}
	defer m.Close()
	s := screen{ctx: ctx, master: m}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	start := time.Now()
	err = cmd.Start()
	slave.Close()
	if err != nil {
		return r, err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var reaped bool
	defer func() {
		if !reaped {
			select {
			case <-done:
				return
			default:
			}
			// Only our own process group. Never look up or stop other clients.
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(8 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-done
			}
		}
	}()

	for time.Since(start) < 40*time.Second {
		plain, now, e := s.read()
		if e != nil {
			return r, e
		}
		if bytes.Contains(plain, []byte("Qwen4")) {
			r.Ready = now.Sub(start).Seconds()
			break
		}
	}
	if r.Ready == 0 {
		return r, errors.New("model name not visible")
	}
	if err = s.drain(1200 * time.Millisecond); err != nil {
		return r, err
	}
	enter, err := s.send("Show one short example in Python.")
	if err != nil {
		return r, err
	}
	var defs, names []time.Time
	var ts sentTimes
	for time.Since(enter) < 12*time.Second {
		plain, now, e := s.read()
		if e != nil {
			return r, e
		}
		if bytes.Contains(plain, []byte("def")) {
			defs = append(defs, now)
		}
		if bytes.Contains(plain, []byte("readyvalue")) {
			names = append(names, now)
		}
		select {
		case ts = <-sends:
		default:
		}
		if !ts.end.IsZero() && time.Since(ts.end) > 900*time.Millisecond {
			break
		}
	}
	delay := func(values []time.Time, after time.Time) float64 {
		for _, v := range values {
			if !v.Before(after) {
				return v.Sub(after).Seconds()
			}
		}
		return -1
	}
	if ts.end.IsZero() || count.Load() != 1 {
		return r, errors.New("unexpected stream count or incomplete response")
	}
	r.Enter = ts.marker.Sub(enter).Seconds()
	r.End = ts.end.Sub(ts.marker).Seconds()
	r.Line = ts.line.Sub(ts.marker).Seconds()
	r.Flushed = ts.flushed.Sub(ts.marker).Seconds()
	r.Marker = delay(defs, ts.marker)
	r.Name = delay(names, ts.name)
	if r.Marker < 0 || r.Name < 0 {
		return r, fmt.Errorf("missing marker: def=%t name=%t", r.Marker >= 0, r.Name >= 0)
	}
	if _, e := s.send("/exit"); e != nil {
		return r, e
	}
	timeout := time.After(15 * time.Second)
	for {
		select {
		case err = <-done:
			reaped = true
			return r, err
		case <-timeout:
			return r, errors.New("OpenCode exit timeout")
		default:
			if _, _, e := s.read(); e != nil {
				select {
				case err = <-done:
					reaped = true
					return r, err
				case <-timeout:
					return r, e
				}
			}
		}
	}
}

func TestBottleneckTUI(t *testing.T) {
	if os.Getenv("NUC_BENCH_TUI") != "loopback" {
		t.Skip("set NUC_BENCH_TUI=loopback to run the local client")
	}
	_ = benchRoot(t)
	out := benchOutput(t)
	for i, order := range []string{"AB", "BA", "BA", "AB"} {
		for _, k := range order {
			r, e := uiSession(t, i+1, string(k))
			if e != nil {
				t.Fatalf("%d %s: %v", i+1, string(k), e)
			}
			if e = json.NewEncoder(out).Encode(r); e != nil {
				t.Fatal(e)
			}
			if e = out.Sync(); e != nil {
				t.Fatal(e)
			}
			fmt.Printf("%d %s def %.4fs name %.4fs\n", r.Pair, r.Arm, r.Marker, r.Name)
		}
	}
}
