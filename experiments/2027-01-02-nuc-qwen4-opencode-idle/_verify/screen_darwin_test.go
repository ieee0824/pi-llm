package chat

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type screenTurn struct {
	controlTurn
	Skip      int     `json:"skip"`
	First     float64 `json:"first_s"`
	Notice    float64 `json:"notice_s,omitempty"`
	Marker    float64 `json:"marker_s"`
	Completed float64 `json:"completed_s"`
}
type screenTrial struct {
	Task    string       `json:"task"`
	Mode    string       `json:"mode"`
	Started time.Time    `json:"started"`
	Turns   []screenTurn `json:"turns"`
	Steps   []stepLog    `json:"steps,omitempty"`
}

func (a *trialHost) screenTurn(s *screen, task string, i int) (x screenTurn, err error) {
	marker := []byte([]string{"def", "func"}[i])
	text := questions[task][i]
	if bytes.Contains([]byte(text), marker) {
		return x, errors.New("marker in prompt")
	}
	start, err := s.send(text)
	if err != nil {
		return x, err
	}
	var marks, notices []time.Time
	var done time.Time
	var last []byte
	for done.IsZero() || time.Since(done) < 700*time.Millisecond {
		part, now, e := s.read()
		if e != nil {
			return x, e
		}
		if len(part) > 0 {
			b := append(last, part...)
			if bytes.Contains(b, marker) {
				marks = append(marks, now)
			}
			if bytes.Contains(b, []byte("ツール要求")) {
				notices = append(notices, now)
			}
			last = append([]byte(nil), b[max(0, len(b)-2):]...)
		}
		select {
		case <-a.drained:
			if !done.IsZero() {
				return x, errors.New("unexpected extra request")
			}
			done = time.Now()
			if task == "sign" || i == 1 {
				a.h.idle.interrupt()
			}
		default:
		}
	}
	var o observed
	select {
	case o = <-a.calls:
	default:
		return x, errors.New("missing request")
	}
	if o.controlTurn != a.prev[task][i] || !o.r.EOG || o.r.Receipt == nil || !a.d.enabled {
		return x, errors.New("real TUI input, ranking, draft or checkpoint mismatch")
	}
	x.controlTurn = o.controlTurn
	x.Skip = o.r.Receipt.Skipped
	first := o.r.Started.Add(time.Duration(o.r.Times[0] * float64(time.Second)))
	x.First = first.Sub(start).Seconds()
	x.Completed = o.r.Done.Sub(start).Seconds()
	delay := func(times []time.Time) float64 {
		for _, at := range times {
			if !at.Before(first) {
				return at.Sub(start).Seconds()
			}
		}
		return 0
	}
	x.Marker, x.Notice = delay(marks), delay(notices)
	if x.Marker == 0 {
		return x, errors.New("no visible code")
	}
	return x, nil
}

func (p *probeBoard) screenProbe(t *testing.T, task, mode string) (x screenTrial, err error) {
	x.Task, x.Mode, x.Started = task, mode, time.Now()
	a := p.host(t, mode)
	defer a.close(t)
	ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
	defer cancel()
	home := t.TempDir()
	work := filepath.Join(home, "empty")
	if err = os.Mkdir(work, 0700); err != nil {
		return x, err
	}
	addr := a.srv.Listener.Addr().(*net.TCPAddr)
	configJSON, err := json.Marshal(config(addr.Port, a.key, true, q4.CurrentLimits))
	if err != nil {
		return x, err
	}
	cmd, err := client(ctx, home, true, nil)
	if err != nil {
		return x, err
	}
	cmd.Dir = work
	cmd.Env = append(environment(home), "PWD="+work, "TERM=xterm-256color", "OPENCODE_CONFIG_CONTENT="+string(configJSON))
	err = drive(ctx, cmd, func(s *screen) error {
		n := 1
		if task == "rises" {
			n = 2
		}
		for i := range n {
			if i == 1 && a.h.idle != nil {
				done := a.h.idle.done
				if done == nil {
					return errors.New("missing history job")
				}
				for done != nil {
					select {
					case <-done:
						done = nil
					default:
						if _, _, e := s.read(); e != nil {
							return e
						}
					}
				}
			}
			turn, e := a.screenTurn(s, task, i)
			if e != nil {
				return e
			}
			t.Logf("%s %s turn%d: skip %d first %.3f notice %.3f visible %.3f completed %.3f", task, mode, i+1, turn.Skip, turn.First, turn.Notice, turn.Marker, turn.Completed)
			x.Turns = append(x.Turns, turn)
		}
		return nil
	})
	if err != nil {
		return x, err
	}
	a.h.idle.shutdown()
	x.Steps = a.steps
	if len(a.calls) != 0 || len(a.drained) != 0 {
		return x, errors.New("unexpected request")
	}
	if task == "sign" && mode == "stream" && x.Turns[0].Marker >= x.Turns[0].Completed {
		return x, errors.New("no early code")
	}
	if task == "rises" && (x.Turns[1].Skip != 320+16*len(a.steps) || (mode == "ready") != (len(a.steps) > 0)) {
		return x, errors.New("unexpected skipped prefix")
	}
	return x, err
}

func TestIdleScreen(t *testing.T) {
	if os.Getenv("NUC_BENCH_TUI") != "loopback" {
		t.Skip("real OpenCode PTY opt-in")
	}
	p := openProbe(t)
	out := benchOutput(t)
	for _, task := range [][2]string{{"sign", "hold"}, {"sign", "stream"}, {"rises", "off"}, {"rises", "ready"}} {
		x, err := p.screenProbe(t, task[0], task[1])
		if err != nil {
			t.Fatal(task, err)
		}
		if err = json.NewEncoder(out).Encode(x); err != nil {
			t.Fatal(err)
		}
	}
}
func drive(ctx context.Context, cmd *exec.Cmd, body func(*screen) error) error {
	m, slave, err := pty()
	if err != nil {
		return err
	}
	defer m.Close()
	s := screen{ctx: ctx, master: m}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	err = cmd.Start()
	slave.Close()
	if err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	reaped := false
	defer func() {
		if !reaped {
			select {
			case <-done:
				return
			default:
			}
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(6 * time.Second):
				_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
				<-done
			}
		}
	}()
	for {
		b, _, e := s.read()
		if e != nil {
			return e
		}
		if bytes.Contains(b, []byte("Qwen4")) {
			break
		}
	}
	if err = s.drain(1200 * time.Millisecond); err != nil {
		return err
	}
	if err = body(&s); err != nil {
		return err
	}
	if _, err = s.send("/exit"); err != nil {
		return err
	}
	// OpenCode repaints the screen while leaving the alternate buffer.
	// Keep consuming the PTY so a full output queue cannot stall exit.
	deadline := time.After(15 * time.Second)
	for !reaped {
		select {
		case err = <-done:
			reaped = true
		case <-deadline:
			return errors.New("exit timeout")
		default:
			if _, _, e := s.read(); e != nil {
				select {
				case err = <-done:
					reaped = true
				case <-deadline:
					return e
				}
			}
		}
	}
	return err
}

// Exercise the independently built, uninstrumented launcher in a fresh
// home. The opt-in stats file stays in the temporary directory.
func TestIdleLauncher(t *testing.T) {
	if os.Getenv("NUC_BENCH_BOARD") != "direct" || os.Getenv("NUC_BENCH_TUI") != "loopback" {
		t.Skip("private launcher opt-in")
	}
	root := benchRoot(t)
	out := benchOutput(t)
	fresh := t.TempDir()
	work := t.TempDir()
	helpers := filepath.Join(fresh, q4.Build)
	if err := os.MkdirAll(helpers, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"draft", "reference"} {
		if err := os.Symlink(filepath.Join(root, q4.Build, tool), filepath.Join(helpers, tool)); err != nil {
			t.Fatal(err)
		}
	}
	home := filepath.Join(fresh, "build/nuc/opencode")
	if err := os.MkdirAll(home, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 160*time.Second)
	defer cancel()
	b := &q4.Board{Timeout: 15 * time.Second}
	if err := b.With(ctx, benchReady); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, filepath.Join(root, "build/nuc/nuc-q4"), "--root", fresh, "opencode", "--agent-mode")
	cmd.Dir = work
	// The launcher itself sets XDG paths for OpenCode; do not change the
	// Metal helper's environment in the parent.
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		if !strings.HasPrefix(key, "NUC_") && !strings.HasPrefix(key, "OPENCODE_") && key != "PWD" && key != "TERM" {
			cmd.Env = append(cmd.Env, v)
		}
	}
	cmd.Env = append(cmd.Env, "NUC_SESSION_CACHE=2", "PWD="+work, "TERM=xterm-256color")
	type sample struct {
		Inputs, Outputs, Skipped int
		Steps                    int     `json:"idle_steps"`
		Proposed                 int     `json:"draft_proposed"`
		Accepted                 int     `json:"draft_accepted"`
		Idle                     float64 `json:"idle_s"`
		First                    float64 `json:"first_http_s"`
		Interrupted              bool    `json:"idle_interrupted"`
		Failed                   bool    `json:"idle_failed"`
	}
	var summary [2]sample
	path := filepath.Join(home, "session-stats.jsonl")
	err := drive(ctx, cmd, func(s *screen) error {
		for i, text := range questions["rises"] {
			if _, e := s.send(text); e != nil {
				return e
			}
			for {
				if e := s.drain(100 * time.Millisecond); e != nil {
					return e
				}
				raw, e := os.ReadFile(path)
				if os.IsNotExist(e) {
					continue
				}
				if e != nil {
					return e
				}
				if !bytes.HasSuffix(raw, []byte("\n")) {
					continue
				}
				rows := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
				if len(rows) < i+1 {
					continue
				}
				if len(rows) != i+1 || json.Unmarshal(rows[i], &summary[i]) != nil {
					return errors.New("launcher session count")
				}
				break
			}
			delay := 600 * time.Millisecond
			if i == 0 {
				delay = 6 * time.Second
			}
			if e := s.drain(delay); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = b.With(ctx, benchReady); err != nil {
		t.Fatal("launcher state", err)
	}
	t.Logf("launcher %+v", summary)
	for _, s := range summary {
		if s.Proposed <= 0 || s.Accepted <= 0 || s.Accepted > s.Proposed {
			t.Fatal("no small-model proposals")
		}
	}
	if summary[0].Inputs != 334 || summary[0].Skipped != 256 || summary[1].Inputs != 424 ||
		summary[1].Skipped != 368 || summary[1].Steps != 3 || summary[1].Failed || summary[1].Interrupted {
		t.Fatal("production launcher did not reuse the prepared state")
	}
	if err = json.NewEncoder(out).Encode(summary); err != nil {
		t.Fatal(err)
	}
}
