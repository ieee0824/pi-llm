package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

// No reconnect/replay and no user-supplied --port in the worker. A buffered
// reply and the device lock belong to the entire job, including cooldown.
func withQueueDevice(fn func(*device) error) error {
	opened := false
	err := openOwnedPiPort("", func(rw io.ReadWriter) error {
		opened = true
		return fn(&device{rw, bufio.NewReaderSize(rw, 16384)})
	})
	if !opened && err != nil {
		return piqueue.Blocked(err)
	}
	return err
}

func idleQueueDevice(d *device, w io.Writer) (devInfo, devCapabilities, error) {
	v, e := d.devWait(w)
	if e != nil {
		return v, devCapabilities{}, piqueue.Uncertain(e)
	}
	v.print(w)
	if !v.valid || v.phase != "idle" {
		return v, devCapabilities{}, piqueue.Blocked(fmt.Errorf("board not idle: valid=%t phase=%s", v.valid, v.phase))
	}
	c, e := d.devCapabilities(v)
	if e != nil {
		return v, c, piqueue.Uncertain(e)
	}
	if v.caps {
		c.print(w)
	}
	return v, c, nil
}

func queueProbe() error {
	return withQueueDevice(func(d *device) error {
		_, _, err := idleQueueDevice(d, io.Discard)
		return err
	})
}

func executeMeasurement(r *piqueue.Run, req piqueue.Request) error {
	if err := checkMeasurement(req); err != nil {
		return err
	}
	if err := r.Step("connect"); err != nil {
		return err
	}
	return withQueueDevice(func(d *device) error {
		for _, b := range req.Blocks {
			k, err := openDevImage(b.Kernel)
			if err != nil {
				return err
			}
			m := measurement{d: d, run: r, dir: filepath.Join(r.Dir, b.Name), b: b, k: k}
			if err = m.execute(); err != nil {
				return err
			}
		}
		return nil
	})
}

type measureProgress interface {
	Step(string) error
	Mark(string) error
}

type measurement struct {
	d   *device
	run measureProgress
	dir string
	b   piqueue.Block
	k   devImage
}

func (m *measurement) step(phase string) error { return m.run.Step(m.b.Name + " " + phase) }
func (m *measurement) mark(phase string) error { return m.run.Mark(m.b.Name + " " + phase) }

// Keep partial traces visible even if the worker dies mid-answer. Protocol
// callbacks may ignore fmt.Fprint errors, so remember the first one.
type traceWriter struct {
	file *os.File
	err  error
}

func (w *traceWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	n, err := w.file.Write(p)
	w.err = err
	return n, err
}

func (m *measurement) capture(name string, fn func(io.Writer) error) error {
	f, err := os.OpenFile(filepath.Join(m.dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return piqueue.Blocked(err)
	}
	w := &traceWriter{file: f}
	err = fn(w)
	if e := errors.Join(w.err, f.Sync(), f.Close()); e != nil {
		return piqueue.Uncertain(errors.Join(e, err))
	}
	return err
}

func (m *measurement) write(name, text string) error {
	return m.capture(name, func(w io.Writer) error {
		_, err := io.WriteString(w, text)
		return err
	})
}

func (m *measurement) matches(v devInfo, c devCapabilities) bool {
	return v.source == "ram" && v.image == m.k.id.crc && v.model == m.k.model &&
		v.window == qwen4096 && c.mode == "Y" && c.layout == m.k.layout
}

func (m *measurement) status(name string, checked bool) error {
	return m.capture(name+".txt", func(w io.Writer) error {
		v, c, e := idleQueueDevice(m.d, w)
		if e != nil {
			return e
		}
		if !m.matches(v, c) || checked && !c.checked {
			return piqueue.Blocked(fmt.Errorf("unexpected %s state (image=%08x model=%08x GPU checked=%t)", name, v.image, v.model.crc, c.checked))
		}
		if m.b.Stage != "" && !v.penalty {
			return errors.New("study requires a penalty-capable image")
		}
		for _, p := range m.b.Questions {
			if p.RepeatPenalty != "" && !v.penalty {
				return errors.New("requested penalty unsupported by image")
			}
		}
		if m.b.Warmup != nil && m.b.Warmup.RepeatPenalty != "" && !v.penalty {
			return errors.New("warmup penalty unsupported by image")
		}
		return nil
	})
}

func (m *measurement) activate() error {
	b, k := m.b, m.k
	model := b.Model
	err := m.capture("source.txt", func(w io.Writer) error {
		v, c, e := idleQueueDevice(m.d, w)
		if e != nil {
			return e
		}
		if b.Activation == "require" && !m.matches(v, c) {
			return fmt.Errorf("required RAM image %08x is not active (got %08x)", k.id.crc, v.image)
		}
		if v.model == k.model && c.layout == k.layout {
			model = "" // No implicit model upload even if the board changes.
		} else if b.RequireResidentModel {
			return errors.New("required resident model is not active")
		}
		return nil
	})
	if err != nil {
		return err
	}
	k.ifChanged = b.Activation != "reload"
	k.requireIdle = true
	if err = m.step("plan"); err != nil {
		return err
	}
	k.planOnly = true
	err = m.capture("plan.log", func(w io.Writer) error {
		if e := m.d.devRun(w, k, model, false); e != nil {
			return piqueue.Uncertain(e)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if err = m.step("activate"); err != nil {
		return err
	}
	k.planOnly = false
	err = m.capture("boot.log", func(w io.Writer) error {
		if b.Activation == "require" {
			fmt.Fprintln(w, "RAM unchanged, 0 bytes sent")
			return nil
		}
		start := time.Now()
		if e := m.d.devRun(w, k, model, false); e != nil {
			return piqueue.Uncertain(e)
		}
		fmt.Fprintf(w, "update_total_us=%d\n", time.Since(start).Microseconds())
		return nil
	})
	if err != nil {
		return err
	}
	return m.status("current", false)
}

func (m *measurement) execute() error {
	if e := m.step("source"); e != nil {
		return e
	}
	if e := os.Mkdir(m.dir, 0700); e != nil {
		return piqueue.Blocked(e)
	}
	b := m.b
	meta := fmt.Sprintf("kernel_bytes=%d sha256=%s\nvariant=%s crc=%08x", m.k.id.size, filepath.Base(b.Kernel), b.Name, m.k.id.crc)
	if b.Stage != "" {
		meta += fmt.Sprintf(" stage=%s pass=%d order=%s", b.Stage, b.Pass, b.Order)
	}
	if err := m.write("image.txt", meta+"\n"); err != nil {
		return err
	}
	if e := m.activate(); e != nil {
		return e
	}
	var err error
	if b.Warmup != nil {
		err = m.ask(*b.Warmup, "warm", "warmup")
	}
	if err == nil {
		err = m.status("before", b.Warmup != nil)
	}
	if err == nil {
		err = m.questions()
	}
	if piqueue.MustStop(err) {
		return err
	}
	// Never advance on a local mismatch or cancellation until the target
	// is known idle again. No extra command after an uncertain exchange.
	if e := m.mark("verify idle"); e != nil {
		return e
	}
	if e := m.status("after", err == nil); e != nil {
		return e
	}
	return err
}

func (m *measurement) questions() error {
	return m.capture("order.txt", func(w io.Writer) error {
		for i, p := range m.b.Questions {
			label := fmt.Sprintf("ask %d/%d %s", i+1, len(m.b.Questions), p.ID)
			if err := m.step(label); err != nil {
				return err
			}
			if _, err := fmt.Fprintln(w, p.ID); err != nil {
				return piqueue.Blocked(err)
			}
			if err := m.ask(p, p.ID, ""); err != nil {
				return fmt.Errorf("%s/%s: %w", m.b.Name, p.ID, err)
			}
		}
		return nil
	})
}

func (m *measurement) ask(p piqueue.Question, id, phase string) error {
	if phase != "" {
		if err := m.step(phase); err != nil {
			return err
		}
	}
	frame, opt, err := measureFrame(p)
	if err != nil {
		return err
	}
	err = m.capture(id+".log", func(w io.Writer) error {
		e := m.d.devAskTarget(w, opt.apply(frame, w), "", qwen4096, false, true, &m.k)
		if e == nil || errors.Is(e, errSaraContext) {
			return e
		}
		return piqueue.Uncertain(e)
	})
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(m.dir, id+".log"))
	if err != nil {
		return piqueue.Blocked(err)
	}
	trace, err := readMeasureTrace(data)
	if err != nil {
		return piqueue.Blocked(err)
	}
	if err = trace.health(); err != nil {
		return piqueue.Blocked(err)
	}
	err = trace.validateAnswer(m.b, p, opt)
	if p.Reference != "" {
		msg := fmt.Sprintf("strict_match=%t tokens=%d\n", err == nil, len(trace.tokens))
		if err != nil {
			msg += strings.TrimSpace(err.Error()) + "\n"
		}
		if e := m.write(id+".check", msg); e != nil {
			return e
		}
	}
	if delay := cooldown(m.b, trace.stats["temp_mc"]); delay > 0 {
		if e := m.mark(fmt.Sprintf("cooldown %s %s", id, delay)); e != nil {
			return e
		}
		time.Sleep(delay)
	}
	return err
}
