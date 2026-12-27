package piqueue

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

var (
	ErrCancel  = errors.New("cancel_requested")
	ErrTimeout = errors.New("run_timeout")
)

// A fault inhibits further measurements, even when its outcome is known.
type fault struct {
	error
	uncertain bool
}

// MustStop reports a board fault for which no more USB commands are safe.
func MustStop(err error) bool {
	var f fault
	return errors.As(err, &f)
}

func Blocked(err error) error   { return fault{err, false} }
func Uncertain(err error) error { return fault{err, true} }

type Worker struct {
	Probe   func() error
	Execute func(*Run, Request) error
	Version string
	Log     io.Writer
}

type Stage struct {
	Name    string    `json:"name"`
	At      time.Time `json:"at"`
	Elapsed int64     `json:"duration_us"`
}

type Run struct {
	Job    Job
	Dir    string
	q      *Queue
	log    *os.File
	stages []Stage
	owner  string
}

func (r *Run) record(phase string, now time.Time) {
	if n := len(r.stages); n > 0 {
		last := &r.stages[n-1]
		last.Elapsed = now.Sub(last.At).Microseconds()
	}
	if phase != "" {
		r.stages = append(r.stages, Stage{Name: phase, At: now})
	}
}

func stopReason(j *Job, now time.Time) error {
	if j.CancelRequested {
		return ErrCancel
	}
	if !now.Before(j.Started.Add(j.RunTimeout)) {
		return ErrTimeout
	}
	return nil
}

// Mark also records cleanup phases. Step is for boundaries where it is safe
// to stop before sending another request. Neither interrupts a frame on USB.
func (r *Run) Mark(phase string) error { return r.progress(phase, false) }
func (r *Run) Step(phase string) error { return r.progress(phase, true) }

func (r *Run) progress(phase string, check bool) error {
	now := time.Now().UTC()
	err := r.q.update(func(s *State) (bool, error) {
		j, _, e := s.Find(r.Job.ID)
		if e != nil {
			return false, e
		}
		if j.Status != Running || s.Worker != r.owner {
			return false, errors.New("lost queue ownership")
		}
		if check {
			if e := stopReason(j, now); e != nil {
				return false, e
			}
		}
		j.Phase = phase
		return true, nil
	})
	if err != nil {
		if errors.Is(err, ErrCancel) || errors.Is(err, ErrTimeout) {
			return err
		}
		return Blocked(err)
	}
	r.record(phase, now)
	if _, e := fmt.Fprintln(r.log, now.Format(time.RFC3339Nano), phase); e != nil {
		return Blocked(e)
	}
	return nil
}

func (q *Queue) start(owner string, resume bool, probe func() error) error {
	var stop string
	err := q.update(func(s *State) (bool, error) {
		// Possession of device.lock is the only evidence that the old
		// process cannot still be using the serial connection.
		for _, j := range s.Jobs {
			if j.Status == Running {
				stop = fmt.Sprintf("worker lost during job %d (%s); inspect the board before --resume", j.ID, j.Phase)
				j.Status, j.Reason, j.Finished = Interrupted, stop, time.Now().UTC()
				s.Worker, s.Heartbeat, s.Blocked = "", time.Time{}, stop
				return true, nil
			}
		}
		if !resume && s.Blocked != "" {
			return false, fmt.Errorf("queue blocked: %s; use worker --resume", s.Blocked)
		}
		if !resume && s.Paused {
			return false, errors.New("queue paused; use worker --resume")
		}
		// Mark the start of a resume so that a concurrent pause wins.
		s.Worker, s.Heartbeat = owner, time.Now().UTC()
		s.Paused = false
		if resume {
			s.Blocked = "checking board for resume"
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	if stop != "" {
		return errors.New(stop)
	}
	if !resume {
		return nil
	}
	probeErr := probe()
	err = q.update(func(s *State) (bool, error) {
		if probeErr != nil {
			s.Worker, s.Heartbeat, s.Blocked = "", time.Time{}, probeErr.Error()
		} else {
			s.Blocked = ""
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	return probeErr
}

func (q *Queue) claim(owner string) (*Job, bool, error) {
	var next *Job
	var stop bool
	err := q.update(func(s *State) (bool, error) {
		if s.Worker != owner {
			return false, errors.New("lost worker ownership")
		}
		now := time.Now().UTC()
		dirty := s.expire(now)
		stop = s.Paused || s.Blocked != ""
		if stop {
			return dirty, nil
		}
		for _, j := range s.Jobs {
			if j.Status == Running {
				return false, errors.New("job still running")
			}
			if j.Status != Queued {
				continue
			}
			j.Status, j.Started, j.Phase = Running, now, "verify"
			next = j
			return true, nil
		}
		return dirty, nil
	})
	return next, stop, err
}

// Work runs in the foreground. Closing a submitter or waiter cannot signal
// this process. SIGINT/SIGTERM on the worker drains the current job.
func (q *Queue) Work(ctx context.Context, resume bool, w Worker) (err error) {
	if w.Log == nil {
		w.Log = io.Discard
	}
	device, err := q.LockDevice()
	if err != nil {
		return err
	}
	defer device.Close()
	owner := fmt.Sprintf("%d-%d", os.Getpid(), time.Now().UnixNano())
	if err = q.start(owner, resume, w.Probe); err != nil {
		return err
	}
	fmt.Fprintln(w.Log, "worker", owner, "ready")
	done := make(chan struct{})
	heartbeat := make(chan error, 1)
	go func() {
		defer close(heartbeat)
		timer := time.NewTicker(5 * time.Second)
		defer timer.Stop()
		for {
			select {
			case <-done:
				heartbeat <- nil
				return
			case <-timer.C:
				e := q.update(func(s *State) (bool, error) {
					if s.Worker != owner {
						return false, errors.New("lost worker ownership")
					}
					s.Heartbeat = time.Now().UTC()
					return true, nil
				})
				if e != nil {
					heartbeat <- e
					return
				}
			}
		}
	}()
	defer func() {
		close(done)
		for e := range heartbeat {
			err = errors.Join(err, e)
		}
		e := q.update(func(s *State) (bool, error) {
			if s.Worker != owner {
				return false, nil
			}
			// An unpublished result is recovered as interrupted on restart.
			for _, j := range s.Jobs {
				if j.Status == Running {
					return false, nil
				}
			}
			s.Worker, s.Heartbeat = "", time.Time{}
			return true, nil
		})
		err = errors.Join(err, e)
	}()
	for {
		select {
		case e := <-heartbeat:
			return e
		case <-ctx.Done():
			return nil
		default:
		}
		job, stop, e := q.claim(owner)
		if e != nil || stop {
			return e
		}
		if job == nil {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(250 * time.Millisecond):
			}
			continue
		}
		fmt.Fprintf(w.Log, "job %d running %s\n", job.ID, job.Name)
		r := &Run{Job: *job, Dir: q.Dir(job.ID), q: q, owner: owner}
		if e := r.process(w); e != nil {
			return e
		}
	}
}

func (r *Run) process(w Worker) error {
	f, err := os.OpenFile(filepath.Join(r.Dir, "events.log"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	r.log = f
	err = r.Step("verify")
	if err == nil {
		var req Request
		req, err = r.q.load(r.Job)
		if err == nil {
			err = w.Execute(r, req)
		}
	}
	now := time.Now().UTC()
	r.record("", now)
	msg := "execution finished"
	if err != nil {
		msg += ": " + err.Error()
	}
	if _, e := fmt.Fprintln(f, now.Format(time.RFC3339Nano), msg); e != nil {
		err = Uncertain(e)
	}
	if e := f.Sync(); e != nil {
		err = Uncertain(e)
	}
	if e := f.Close(); e != nil {
		err = Uncertain(e)
	}

	var final, block string
	e := r.q.update(func(s *State) (bool, error) {
		j, _, e := s.Find(r.Job.ID)
		if e != nil {
			return false, e
		}
		if j.Status != Running || s.Worker != r.owner {
			return false, errors.New("lost running job")
		}
		if err == nil {
			err = stopReason(j, now)
		}
		j.Finished, j.Status = now, Succeeded
		if err != nil {
			j.Status, j.Reason = Failed, err.Error()
			var unsafe fault
			switch {
			case errors.As(err, &unsafe):
				if unsafe.uncertain {
					j.Status = Interrupted
				}
				block = fmt.Sprintf("job %d at %s: %s", j.ID, j.Phase, j.Reason)
				s.Blocked = block
			case errors.Is(err, ErrCancel):
				j.Status = Cancelled
			}
		}
		final = j.Status
		// The ledger remains authoritative if a crash happens between the
		// two renames. A result on disk alone is never a success signal.
		result := struct {
			*Job
			Worker  string  `json:"worker"`
			Version string  `json:"worker_version"`
			Stages  []Stage `json:"stages"`
		}{j, r.owner, w.Version, r.stages}
		return true, writeJSON(filepath.Join(r.Dir, "result.json"), result)
	})
	if e != nil {
		return e
	}
	fmt.Fprintf(w.Log, "job %d %s\n", r.Job.ID, final)
	if block != "" {
		return errors.New(block)
	}
	return nil
}
