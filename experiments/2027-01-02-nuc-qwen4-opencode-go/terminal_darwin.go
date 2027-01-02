package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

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
	for _, marker := range []string{"def", "func", "Qwen4"} {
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

func (s *screen) question(path string, turn int, text string) (stats, float64, error) {
	var info stats
	keyword := []byte([]string{"def", "func"}[turn])
	if strings.Contains(text, string(keyword)) {
		return info, 0, errors.New("marker in input")
	}
	enter, err := s.send(text)
	if err != nil {
		return info, 0, err
	}
	var candidates []float64
	got := false
	end := enter.Add(150 * time.Second)
	var nextPoll time.Time
	for time.Now().Before(end) {
		plain, now, e := s.read()
		if e != nil {
			return info, 0, e
		}
		if bytes.Contains(plain, keyword) {
			candidates = append(candidates, now.Sub(enter).Seconds())
		}
		if !got && time.Now().After(nextPoll) {
			nextPoll = time.Now().Add(90 * time.Millisecond)
			b, err := os.ReadFile(path)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return info, 0, err
			}
			if !bytes.HasSuffix(b, []byte{'\n'}) {
				continue
			}
			rows := bytes.Split(bytes.TrimSpace(b), []byte{'\n'})
			if len(rows) > turn+1 {
				return info, 0, errors.New("unexpected additional generation")
			}
			if len(rows) == turn+1 {
				if err = json.Unmarshal(rows[turn], &info); err != nil {
					return info, 0, err
				}
				info.ToHTTP = info.ReceivedUnix - float64(enter.UnixMicro())/1e6
				info.ReceivedUnix = 0
				got = true
				end = time.Now().Add(3 * time.Second)
			}
		}
		if got {
			if first := info.firstDisplay(candidates); first > 0 {
				return info, first, nil
			}
		}
	}
	return info, 0, fmt.Errorf("missing response: stats=%v keyword=%v", got, len(candidates) > 0)
}

func session(ctx context.Context, root, project string, run trial) (r result, err error) {
	r.Trial = run
	home := filepath.Join(root, profile)
	if err = os.Mkdir(home, 0700); err != nil {
		return r, err
	}
	defer os.RemoveAll(home)
	m, slave, err := pty()
	if err != nil {
		return r, err
	}
	defer m.Close()
	s := screen{ctx: ctx, master: m}
	var args []string
	if run.Mode == "agent" {
		args = []string{"--agent-mode"}
	}
	cmd := exec.Command(filepath.Join(root, cli), args...)
	cmd.Dir = project
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	// Keep the normal Mac HOME for Metal. Both launchers assign isolated
	// XDG paths below the disposable checkout. No user OpenCode database.
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(key, "NUC_") && !strings.HasPrefix(key, "OPENCODE_") && key != "PWD" && key != "TERM" {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "PWD="+project, "TERM=xterm-256color", "NUC_OPENCODE_FAST=1", "NUC_SESSION_CACHE=2", "NUC_DRAFT=utility")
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
		b, now, e := s.read()
		if e != nil {
			return r, e
		}
		if bytes.Contains(b, []byte("Qwen4")) {
			r.Ready = now.Sub(start).Seconds()
			break
		}
	}
	if r.Ready == 0 {
		return r, errors.New("model name not visible")
	}
	if e := s.drain(1200 * time.Millisecond); e != nil {
		return r, e
	}
	for turn, text := range prompts[run.Task] {
		info, elapsed, e := s.question(filepath.Join(home, "session-stats.jsonl"), turn, text)
		info.Display = elapsed
		r.Turns = append(r.Turns, info)
		if e != nil {
			return r, e
		}
		if e = info.check(turn); e != nil {
			// Let the launcher release its test checkpoints on normal exit.
			// collect validates the complete record again after saving it.
			break
		}
		if e = s.drain(1500 * time.Millisecond); e != nil {
			return r, e
		}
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
