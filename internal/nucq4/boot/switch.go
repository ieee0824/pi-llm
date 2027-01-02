package boot

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

// A probe stops issuing commands at the first mismatch, in particular before
// the destructive QUIT that releases the predecessor's resident model.
type probe struct {
	ask   func(string) (string, error)
	err   error
	state string
	wide  bool
}

func (p *probe) get(cmd string) string {
	if p.err != nil {
		return ""
	}
	got, err := p.ask(cmd)
	if err != nil {
		p.err = fmt.Errorf("%.64q: %w", cmd, err)
	}
	return got
}
func (p *probe) want(cmd, want string) {
	if got := p.get(cmd); p.err == nil && got != want {
		p.err = fmt.Errorf("%.64q: expected %q, got %.210q", cmd, want, got)
	}
}
func (p *probe) q(cmd, value string) { p.want("Q4 "+cmd, "Q4 "+cmd+" "+value) }
func (p *probe) set(cmd string)      { p.want("Q4 "+cmd, "Q4 "+cmd) }
func (p *probe) unchanged()          { p.want("VSTATE", p.state) }
func (p *probe) caps() {
	p.q("LIMITS", "32768 1024")
	p.q("SMP", "2")
	for _, feature := range features {
		p.q(feature, "1")
	}
}
func (p *probe) batch() {
	p.q("BATCH", "4 0")
	p.want("Q4 BATCH LAST", noStats)
	p.q("GUIDE", "1 256 0")
	if p.wide {
		p.q("BATCH TEST", "5760")
	} else {
		p.want("Q4 BATCH TEST", badConfig)
	}
}

const (
	noStats    = "ERROR Q4 no stats"
	badConfig  = "ERROR Q4 config"
	incomplete = "ERROR Q4 incomplete"
)

// Inspect the old guest without changing modes, clearing a session or
// issuing an inference. Only a healthy, idle, indexed predecessor may exit.
func leaveOld(q *q4.Channel, vm bool) (q4.Hello, error) {
	h, err := q.Hello(vm, false)
	if err != nil {
		return h, err
	}
	if vm {
		if h.Pages != 0 {
			return h, errors.New("expected empty VM")
		}
	} else {
		s, err := q.Status(false)
		if err != nil {
			return h, err
		}
		if s != h.Status || s != (q4.Status{Pages: q4.Pages, Wide: 1, Checked: 1}) {
			return h, errors.New("expected checked resident model")
		}
	}
	if _, err = q.Memory(h.Pages); err != nil {
		return h, err
	}
	if err = q.Check("Q4 CHECK", fmt.Sprint("Q4 CHECK 80 ", h.Wide)); err != nil {
		return h, err
	}
	h.Checked = 1
	if err = q.CheckState(h, vm); err != nil {
		return h, err
	}
	p := probe{ask: q.Ask}
	p.caps()
	p.q("SESSION", "1 2")
	p.want("Q4 SESSION LAST", q4.NoSession)
	p.q("QSA", "7")
	if vm {
		p.q("OPT", "2 0")
	} else {
		p.q("OPT", "2 770000")
	}
	p.q("SPEC", "0")
	p.q("DRAFT", "1 3")
	if vm {
		p.q("BATCH", "4 0")
	} else {
		p.q("BATCH", "16 127")
	}
	if p.err != nil {
		return h, p.err
	}
	supported, ready, err := q.Guide()
	if err != nil {
		return h, err
	}
	if !supported || vm && ready {
		return h, errors.New("unexpected public guide state")
	}
	p.q("INDEX", "1 2051")
	p.want("Q4 DOT", q4.Missing)
	p.want("QUIT", "BYE")
	return h, p.err
}

func verifyNew(q *q4.Channel, vm bool, old q4.Hello) error {
	h, err := q.Hello(vm, true)
	if err != nil {
		return err
	}
	if h.Pages != 0 || h.Wide != old.Wide || h.State != old.State {
		return errors.New("unexpected CPU state or weights after handoff")
	}
	p := probe{ask: q.Ask, state: h.State, wide: h.Wide == 1}
	p.caps()
	p.q("PREFIX", "0 0 0 0")
	p.q("PREFILL", "off 0 0")
	p.q("SESSION", "1 2")
	p.q("SESSION TEST", "66158592")
	p.unchanged()
	p.want("Q4 SESSION CLEAR", "Q4 SESSION CLEARED")
	if p.err != nil {
		return p.err
	}
	s, err := q.Status(vm)
	if err != nil {
		return err
	}
	if s != h.Status {
		return errors.New("session test changed model state")
	}
	p.want("Q4 SESSION LAST", q4.NoSession)
	p.q("QSA", "7")
	p.want("Q4 QSA LAST", noStats)
	p.unchanged()
	p.q("OPT", "2 0")
	p.want("Q4 OPT LAST", noStats)
	p.unchanged()
	p.specOff()
	p.unchanged()
	// No prompt frames, even synthetic ones, go into a board transcript.
	log := q.Log
	q.Log = nil
	p.draft()
	q.Log = log
	p.unchanged()
	p.batch()
	p.q("INDEX", "1 2051")
	p.q("DOT", "0")
	p.want("Q4 DOT LAST", noStats)
	if p.err != nil {
		return p.err
	}
	if err = q.CheckState(h, vm); err != nil {
		return err
	}
	return q.Check("DETACH", "DETACHED")
}
func (p *probe) specOff() {
	p.q("SPEC", "0")
	p.q("SPEC LAST", "0 0 0 0")
}
func (p *probe) draft() {
	p.q("DRAFT", "1 3")
	p.want("Q4 DRAFT ASK 4 0 123", incomplete)
	p.specOff()
}
func (l *links) handoff(ctx context.Context, key ed25519.PrivateKey, blob []byte, log io.Writer) error {
	fmt.Fprintln(log, "Q4 BATCH candidate", q4.Digest(blob))
	old, err := l.connect(ctx, app)
	if err != nil {
		return err
	}
	old.Log = log
	h, err := leaveOld(old, l.vm)
	old.Close()
	if err != nil {
		return fmt.Errorf("predecessor: %w", err)
	}
	start := time.Now()
	if err = l.install(ctx, key, blob, h, log); err != nil {
		return err
	}
	_, err = fmt.Fprintf(log, "Q4_SWITCH_OK elapsed_after_bye_s=%.3f\n", time.Since(start).Seconds())
	return err
}

// A cold start reaches the same signed loader and checked guest. Unlike
// handoff, it must not terminate or reconfigure an already running guest.
func (l *links) install(ctx context.Context, key ed25519.PrivateKey, blob []byte, h q4.Hello, log io.Writer) error {
	next, err := l.offer(ctx, key, blob, log)
	if err != nil {
		return err
	}
	defer next.Close()
	next.Log = log
	if err = verifyNew(next, l.vm, h); err != nil {
		return fmt.Errorf("new guest: %w", err)
	}
	return nil
}
func marker(path, want string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if s.Text() == want {
			return nil
		}
	}
	if err = s.Err(); err != nil {
		return err
	}
	return fmt.Errorf("%s: missing %q", path, want)
}
func newLog(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_EXCL|os.O_CREATE, 0600)
}
func launchBoard(ctx context.Context, root, efi, sha, path string, cold bool) error {
	dir := filepath.Dir(path)
	if err := marker(filepath.Join(dir, "vm.log"), "Q4_DOT_VM_OK both "+sha); err != nil {
		return err
	}
	if err := marker(filepath.Join(dir, "boot.log"), "Q4_VM_OK "+sha); err != nil {
		return err
	}
	key, blob, err := preflight(root, efi, sha)
	if err != nil {
		return err
	}
	defer clear(key)
	log, err := newLog(path)
	if err != nil {
		return err
	}
	defer log.Close()
	l, err := listen(false)
	if err != nil {
		return err
	}
	defer l.close()
	if cold {
		if _, err = fmt.Fprintln(log, "Q4 cold start", sha); err != nil {
			return err
		}
		expected := q4.Hello{Status: q4.Status{Wide: 1}, State: q4.State}
		if err = l.install(ctx, key, blob, expected, log); err != nil {
			return err
		}
		if _, err = fmt.Fprintln(log, "Q4_START_OK", sha); err != nil {
			return err
		}
	} else if err = l.handoff(ctx, key, blob, log); err != nil {
		return err
	}
	return log.Sync()
}
