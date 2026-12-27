// Package piqueue serializes complete Raspberry Pi measurements on one host.
// Clients only update local files. The worker owns the device for its lifetime.
package piqueue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unicode/utf8"
)

var ErrBusy = errors.New("Pi-LLM USB is in use; see pillm queue list")

const (
	Queued      = "queued"
	Running     = "running"
	Succeeded   = "succeeded"
	Failed      = "failed"
	Cancelled   = "cancelled"
	Interrupted = "interrupted"
)

type Job struct {
	ID              uint64        `json:"id"`
	Name            string        `json:"name"`
	Key             string        `json:"key,omitempty"`
	Digest          string        `json:"digest"`
	Status          string        `json:"status"`
	Submitted       time.Time     `json:"submitted_at"`
	StartBy         time.Time     `json:"start_by,omitzero"`
	Started         time.Time     `json:"started_at,omitzero"`
	Finished        time.Time     `json:"finished_at,omitzero"`
	RunTimeout      time.Duration `json:"run_timeout_ns,omitempty"`
	CancelRequested bool          `json:"cancel_requested,omitempty"`
	Phase           string        `json:"phase,omitempty"`
	Reason          string        `json:"reason,omitempty"`
}

func (j Job) Terminal() bool { return j.Status != Queued && j.Status != Running }

type State struct {
	Version   int       `json:"version"`
	Next      uint64    `json:"next"`
	Paused    bool      `json:"paused,omitempty"`
	Blocked   string    `json:"blocked,omitempty"`
	Worker    string    `json:"worker,omitempty"`
	Heartbeat time.Time `json:"heartbeat,omitzero"`
	Jobs      []*Job    `json:"jobs"`
}

func (s *State) WorkerStatus() string {
	switch {
	case s.Blocked != "":
		return "blocked"
	case s.Worker != "" && time.Since(s.Heartbeat) > 30*time.Second:
		return "unresponsive"
	case s.Paused && s.Worker != "":
		return "draining"
	case s.Paused:
		return "paused"
	case s.Worker == "":
		return "offline"
	default:
		return "online"
	}
}

func (s *State) Find(id uint64) (*Job, int, error) {
	ahead := 0
	for _, j := range s.Jobs {
		if j.ID == id {
			if j.Terminal() {
				ahead = 0
			}
			return j, ahead, nil
		}
		if !j.Terminal() {
			ahead++
		}
	}
	return nil, 0, fmt.Errorf("job %d not found", id)
}

// Reject an empty, incompatible or inconsistent ledger. In particular, do
// not skip an unknown job state and silently give its device to another job.
func (s *State) validate() error {
	if s.Version != 1 || s.Next == 0 || s.Jobs == nil || (s.Worker == "") != s.Heartbeat.IsZero() {
		return errors.New("invalid queue state")
	}
	var last uint64
	keys := make(map[string]bool)
	active := false
	for _, j := range s.Jobs {
		if j == nil || j.ID <= last || j.ID >= s.Next || !validDigest(j.Digest) ||
			j.Submitted.IsZero() || j.Name == "" || j.RunTimeout <= 0 ||
			(j.Key != "" && keys[j.Key]) || j.Terminal() == j.Finished.IsZero() {
			return errors.New("invalid queue job or sequence")
		}
		keys[j.Key] = true
		last = j.ID
		switch j.Status {
		case Queued:
			if !j.Started.IsZero() || j.CancelRequested {
				return fmt.Errorf("invalid queued job %d", j.ID)
			}
			active = true
		case Running:
			if active || j.Started.IsZero() || s.Worker == "" || s.Blocked != "" {
				return fmt.Errorf("invalid running job %d", j.ID)
			}
			active = true
		case Succeeded, Interrupted:
			if j.Started.IsZero() {
				return fmt.Errorf("invalid completed job %d", j.ID)
			}
		case Cancelled, Failed:
		default:
			return fmt.Errorf("unknown job state %q", j.Status)
		}
	}
	return nil
}

type Queue struct{ root string }

// Default is deliberately independent of cwd, worktree, port and job options.
func Default() (*Queue, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return Open(filepath.Join(home, "Library", "Application Support", "pi-llm", "queue", "PILLM1"))
}

func Open(root string) (*Queue, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, p := range []string{root, filepath.Join(root, "jobs"), filepath.Join(root, "objects")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			return nil, err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if !st.IsDir() || st.Mode().Perm()&0077 != 0 {
			return nil, fmt.Errorf("queue directory must be private (0700): %s", p)
		}
	}
	return &Queue{root: root}, nil
}

func (q *Queue) Dir(id uint64) string {
	return filepath.Join(q.root, "jobs", strconv.FormatUint(id, 10))
}

func (q *Queue) LockDevice() (*os.File, error) {
	return lock(filepath.Join(q.root, "device.lock"), true)
}

func syncDir(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func atomicFile(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".pending-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		return err
	}
	return syncDir(dir)
}

func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return atomicFile(path, append(b, '\n'))
}

func decode(data []byte, v any) error {
	if !utf8.Valid(data) {
		return errors.New("invalid UTF-8 in queue JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return errors.New("unexpected trailing JSON")
	}
	return nil
}

// A transaction never includes hardware I/O, a model copy or a wait.
// Initial creation happens under the same lock as subsequent publications.
func (q *Queue) update(fn func(*State) (bool, error)) error {
	l, err := lock(filepath.Join(q.root, "state.lock"), false)
	if err != nil {
		return err
	}
	defer l.Close()
	path := filepath.Join(q.root, "state.json")
	var s State
	b, err := os.ReadFile(path)
	fresh := errors.Is(err, os.ErrNotExist)
	if fresh {
		entries, e := os.ReadDir(filepath.Join(q.root, "jobs"))
		if e != nil {
			return e
		}
		if len(entries) != 0 {
			return errors.New("missing state.json with existing jobs; inspect queue before recovery")
		}
		s = State{Version: 1, Next: 1, Jobs: []*Job{}}
		if err := writeJSON(path, &s); err != nil {
			return err
		}
	} else {
		if err != nil {
			return err
		}
		if err := decode(b, &s); err != nil {
			return fmt.Errorf("read queue state: %w", err)
		}
		if err := s.validate(); err != nil {
			return err
		}
	}
	dirty, err := fn(&s)
	if err != nil {
		return err
	}
	if dirty {
		if err := s.validate(); err != nil {
			return err
		}
		return writeJSON(path, &s)
	}
	return nil
}

func (s *State) expire(now time.Time) bool {
	changed := false
	for _, j := range s.Jobs {
		if j.Status == Queued && !j.StartBy.IsZero() && !now.Before(j.StartBy) {
			j.Status, j.Reason, j.Finished = Failed, "start_deadline", now
			changed = true
		}
	}
	return changed
}

func (q *Queue) Snapshot() (*State, error) {
	var result *State
	err := q.update(func(s *State) (bool, error) {
		result = s
		return s.expire(time.Now().UTC()), nil
	})
	return result, err
}

func (q *Queue) Cancel(id uint64) error {
	return q.update(func(s *State) (bool, error) {
		j, _, err := s.Find(id)
		if err != nil {
			return false, err
		}
		changed := s.expire(time.Now().UTC())
		switch j.Status {
		case Queued:
			j.Status, j.Finished, j.Reason = Cancelled, time.Now().UTC(), "cancelled before start"
		case Running:
			j.CancelRequested = true
		default:
			return changed, nil
		}
		return true, nil
	})
}

func (q *Queue) Pause() error {
	return q.update(func(s *State) (bool, error) {
		s.Paused = true
		return true, nil
	})
}
