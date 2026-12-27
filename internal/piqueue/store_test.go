//go:build darwin || linux

package piqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testStore(t *testing.T) (*Queue, Request) {
	t.Helper()
	dir := t.TempDir()
	q, err := Open(filepath.Join(dir, "queue"))
	if err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(dir, "rebuilt")
	if err = os.WriteFile(artifact, []byte("frozen"), 0600); err != nil {
		t.Fatal(err)
	}
	return q, Request{Version: 1, Kind: "dev-measure", Name: "test", RunTimeout: "2m",
		Blocks: []Block{{Name: "variant", Activation: "require", Kernel: artifact, Model: artifact,
			Questions: []Question{{ID: "1-D", Length: 12, Prompt: "hello", Reference: artifact}}}}}
}

func accept(Request) error { return nil }

func submit(t *testing.T, q *Queue, r Request, key string) *Job {
	t.Helper()
	j, err := q.Submit(key, r, accept)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func snapshot(t *testing.T, q *Queue) *State {
	t.Helper()
	s, err := q.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSnapshotAndDedup(t *testing.T) {
	q, r := testStore(t)
	j := submit(t, q, r, "a-1")
	if again := submit(t, q, r, "a-1"); again.ID != j.ID {
		t.Fatal("duplicate key")
	}
	if err := os.WriteFile(r.Blocks[0].Kernel, []byte("new build"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Submit("a-1", r, accept); err == nil {
		t.Fatal("changed input accepted for one key")
	}
	resolved, e := q.load(*j)
	if e != nil {
		t.Fatal(e)
	}
	b := resolved.Blocks[0]
	if b.Kernel != b.Model || b.Model != b.Questions[0].Reference {
		t.Fatal("objects not shared")
	}
	data, err := os.ReadFile(b.Kernel)
	if err != nil || string(data) != "frozen" {
		t.Fatal(string(data), err)
	}
	if err := os.Chmod(b.Kernel, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.Kernel, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = q.load(*j); err == nil {
		t.Fatal("accepted corrupted snapshot")
	}
	if err := os.WriteFile(filepath.Join(q.Dir(j.ID), "request.json"), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = q.load(*j); err == nil || !strings.Contains(err.Error(), "request checksum") {
		t.Fatal(err)
	}
}

func TestRequestValidationAndLedger(t *testing.T) {
	q, r := testStore(t)
	for _, s := range []string{`{"unknown":1}`, `{}{}`, "bad", string([]byte{'"', 255, '"'})} {
		if _, e := ReadRequest(strings.NewReader(s)); e == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, id := range []string{"", "../escape", "a/b", "Warm", "plan", "boot", "."} {
		r.Blocks[0].Questions[0].ID = id
		if _, err := q.Submit("", r, accept); err == nil {
			t.Errorf("accepted %q", id)
		}
	}
	r.Blocks[0].Questions[0].ID = "a"
	r.Blocks[0].Questions = append(r.Blocks[0].Questions, Question{ID: "A"})
	if _, err := q.Submit("", r, accept); err == nil {
		t.Fatal("case insensitive collision")
	}
	r.Blocks[0].Questions = r.Blocks[0].Questions[:1]
	snapshot(t, q)
	if err := os.Mkdir(q.Dir(1), 0700); err != nil {
		t.Fatal(err)
	}
	if submit(t, q, r, "").ID != 2 {
		t.Fatal("ran leftover directory")
	}
	for _, bad := range []string{"", `{}`, `{"version":1,"next":1,"jobs":[null]}`, `{"version":2,"next":1,"jobs":[]}`} {
		if e := os.WriteFile(filepath.Join(q.root, "state.json"), []byte(bad), 0600); e != nil {
			t.Fatal(e)
		}
		if _, err := q.Snapshot(); err == nil {
			t.Errorf("accepted corrupted ledger %q", bad)
		}
	}
	if err := os.Remove(filepath.Join(q.root, "state.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := q.Snapshot(); err == nil {
		t.Fatal("forgot existing jobs")
	}
}

func TestCancelAndDeadlines(t *testing.T) {
	q, r := testStore(t)
	j := submit(t, q, r, "")
	if err := q.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	r.StartWithin = "1ns"
	submit(t, q, r, "")
	r.StartWithin = ""
	r.RunTimeout = "1ns"
	submit(t, q, r, "")
	r.RunTimeout = "1m"
	submit(t, q, r, "")
	submit(t, q, r, "")
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var got []uint64
	e := q.Work(ctx, false, Worker{Execute: func(run *Run, req Request) error {
		got = append(got, run.Job.ID)
		if run.Job.ID == 4 {
			if e := q.Cancel(4); e != nil {
				return e
			}
			if e := run.Step("next ask"); !errors.Is(e, ErrCancel) {
				t.Errorf("cancel: %v", e)
			}
			if e := run.Mark("cooldown"); e != nil {
				return e
			}
			return nil
		}
		cancel()
		return nil
	}})
	if e != nil || !slices.Equal(got, []uint64{4, 5}) {
		t.Fatal(got, e)
	}
	if e = q.Cancel(5); e != nil {
		t.Fatal(e)
	}
	s := snapshot(t, q)
	for i, want := range []string{Cancelled, Failed, Failed, Cancelled, Succeeded} {
		if s.Jobs[i].Status != want {
			t.Errorf("job %d: %+v", i+1, s.Jobs[i])
		}
	}
	if s.Jobs[1].Reason != "start_deadline" || s.Jobs[2].Reason != "run_timeout" {
		t.Fatal("deadline attribution")
	}
}

func TestPauseFaultResume(t *testing.T) {
	q, r := testStore(t)
	for range 3 {
		submit(t, q, r, "")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	w := Worker{Execute: func(run *Run, _ Request) error { return q.Pause() }}
	if err := q.Work(ctx, false, w); err != nil {
		t.Fatal(err)
	}
	if s := snapshot(t, q); s.WorkerStatus() != "paused" || s.Jobs[1].Status != Queued {
		t.Fatal(s)
	}
	if err := q.Work(ctx, false, w); err == nil {
		t.Fatal("implicit resume")
	}
	w.Probe = func() error { return errors.New("not idle") }
	if err := q.Work(ctx, true, w); err == nil {
		t.Fatal("bad probe")
	}
	w.Probe = func() error { return nil }
	w.Execute = func(r *Run, _ Request) error {
		if e := q.Cancel(r.Job.ID); e != nil {
			t.Fatal(e)
		}
		return Uncertain(errors.New("disconnected"))
	}
	if err := q.Work(ctx, true, w); err == nil {
		t.Fatal("lost fault")
	}
	if s := snapshot(t, q); s.WorkerStatus() != "blocked" || s.Jobs[1].Status != Interrupted || s.Jobs[2].Status != Queued {
		t.Fatal(s)
	}
	w.Execute = func(r *Run, _ Request) error {
		cancel()
		return Blocked(errors.New("too hot"))
	}
	if err := q.Work(ctx, true, w); err == nil {
		t.Fatal("lost thermal fault")
	}
	if s := snapshot(t, q); s.WorkerStatus() != "blocked" || s.Jobs[2].Status != Failed {
		t.Fatal(s)
	}
}

func TestCancelRacesClaim(t *testing.T) {
	q, req := testStore(t)
	const owner = "test-worker"
	lock, err := q.LockDevice()
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if err := q.start(owner, false, nil); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		j := submit(t, q, req, "")
		done := make(chan error, 1)
		go func() { done <- q.Cancel(j.ID) }()
		claimed, stop, err := q.claim(owner)
		cancelErr := <-done
		if err != nil || stop || cancelErr != nil {
			t.Fatal(err, stop, cancelErr)
		}
		if claimed != nil {
			// The claim won, but cancellation is already durable before
			// the verify step. Never enter the device callback.
			r := Run{Job: *claimed, q: q, Dir: q.Dir(claimed.ID), owner: owner}
			if err := r.process(Worker{Log: io.Discard, Execute: func(*Run, Request) error {
				t.Fatal("cancelled job executed")
				return nil
			}}); err != nil {
				t.Fatal(err)
			}
		}
		state, _, err := snapshot(t, q).Find(j.ID)
		if err != nil || state.Status != Cancelled || state.Started.IsZero() != (claimed == nil) {
			t.Fatal(err, state)
		}
	}
}

func TestStaleHeartbeatCannotStealLock(t *testing.T) {
	q, req := testStore(t)
	submit(t, q, req, "")
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	err := q.Work(ctx, false, Worker{Execute: func(*Run, Request) error {
		defer stop()
		if err := q.update(func(s *State) (bool, error) {
			s.Heartbeat = time.Now().Add(-time.Minute)
			return true, nil
		}); err != nil {
			return err
		}
		if snapshot(t, q).WorkerStatus() != "unresponsive" {
			t.Fatal("stalled worker not reported")
		}
		if err := q.Work(ctx, true, Worker{}); !errors.Is(err, ErrBusy) {
			t.Fatal("running worker lost lock", err)
		}
		return nil
	}})
	if err != nil || snapshot(t, q).Jobs[0].Status != Succeeded {
		t.Fatal(err)
	}
}

func TestQueueChild(t *testing.T) {
	root := os.Getenv("PILLM_TEST_QUEUE_CHILD")
	if root == "" {
		t.Skip("subprocess only")
	}
	q, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PILLM_TEST_CRASH") != "" {
		err = q.Work(t.Context(), false, Worker{Execute: func(r *Run, _ Request) error {
			if err := r.Step("usb sent"); err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(r.Dir, "result.json"), []byte("{}"), 0600); err != nil {
				return err
			}
			os.Exit(17) // no defers, just like a killed worker
			return nil
		}})
		t.Fatal(err)
	}
	var r Request
	if e := json.Unmarshal([]byte(os.Getenv("PILLM_TEST_REQUEST")), &r); e != nil {
		t.Fatal(e)
	}
	submit(t, q, r, os.Getenv("PILLM_TEST_KEY"))
}

func child(t *testing.T, q *Queue, r Request, extra string) *exec.Cmd {
	t.Helper()
	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestQueueChild$")
	c.Env = append(os.Environ(), "PILLM_TEST_QUEUE_CHILD="+q.root, "PILLM_TEST_REQUEST="+string(raw), extra)
	return c
}

func TestMultipleProcesses(t *testing.T) {
	q, r := testStore(t)
	const n = 8
	var processes []*exec.Cmd
	for i := range n + 2 {
		c := child(t, q, r, fmt.Sprintf("PILLM_TEST_KEY=k%d", i%n))
		c.Stderr = os.Stderr
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		processes = append(processes, c)
	}
	for _, c := range processes {
		if err := c.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if len(snapshot(t, q).Jobs) != n {
		t.Fatal("lost or duplicated job")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	count := 0
	e := q.Work(ctx, false, Worker{Execute: func(run *Run, _ Request) error {
		count++
		if run.Job.ID != uint64(count) {
			t.Fatal("not FIFO")
		}
		if e := q.Work(ctx, false, Worker{}); !errors.Is(e, ErrBusy) {
			t.Fatalf("second worker: %v", e)
		}
		if count == n {
			cancel()
		}
		return nil
	}})
	if e != nil || count != n {
		t.Fatal(e, count)
	}
	s := snapshot(t, q)
	for i, j := range s.Jobs {
		if j.Status != Succeeded || i > 0 && j.Started.Before(s.Jobs[i-1].Finished) {
			t.Fatal("overlap", j)
		}
		if _, err := os.Stat(filepath.Join(q.Dir(j.ID), "result.json")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCrashDoesNotReplay(t *testing.T) {
	q, r := testStore(t)
	submit(t, q, r, "")
	submit(t, q, r, "")
	c := child(t, q, r, "PILLM_TEST_CRASH=1")
	out, err := c.CombinedOutput()
	if err == nil || c.ProcessState.ExitCode() != 17 {
		t.Fatal(string(out), err)
	}
	s := snapshot(t, q)
	if s.Jobs[0].Status != Running || s.Jobs[0].Phase != "usb sent" {
		t.Fatal(s)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	w := Worker{Probe: func() error { return nil }, Execute: func(r *Run, _ Request) error {
		if r.Job.ID != 2 {
			t.Fatal("replayed job")
		}
		cancel()
		return nil
	}}
	if err := q.Work(ctx, true, w); err == nil {
		t.Fatal("first recovery must stop")
	}
	if s = snapshot(t, q); s.Jobs[0].Status != Interrupted || s.Jobs[1].Status != Queued || s.Blocked == "" {
		t.Fatal(s)
	}
	if err := q.Work(ctx, true, w); err != nil {
		t.Fatal(err)
	}
	if s = snapshot(t, q); s.Jobs[1].Status != Succeeded || s.Blocked != "" {
		t.Fatal(s)
	}
}
