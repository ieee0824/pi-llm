package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/ieee0824/pi-llm/internal/piqueue"
)

const queueUsage = `pillm queue worker [--resume]       own PILLM1 until paused or stopped
pillm queue submit [--key KEY] JOB.json     print job ID (- reads stdin)
pillm queue run [--key KEY] [--timeout 30m] JOB.json
pillm queue wait ID [--timeout 30m]         print successful result directory
pillm queue list [--all] [--json]           active jobs, or include history
pillm queue show ID [--json] | logs ID | cancel ID | pause

Run and wait only stop waiting on Ctrl+C or --timeout. Use cancel to
request a stop at a safe boundary. Exit 1 failed, 3 cancelled, 4 interrupted,
75 worker unavailable (job retained), 124 wait timeout (job retained).
See MEASUREMENT_QUEUE.md for job JSON, recovery and board checks.`

type queueExit struct {
	code int
	error
}

func queueCommand(args []string, in io.Reader, out, diag io.Writer) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "help" {
		fmt.Fprintln(out, queueUsage)
		return nil
	}
	q, err := piqueue.Default()
	if err != nil {
		return err
	}
	return runQueue(q, args, in, out, diag)
}

type queueView struct {
	*piqueue.Job
	Ahead        int    `json:"ahead"`
	Dir          string `json:"result_dir"`
	WorkerStatus string `json:"worker_status"`
	Blocked      string `json:"blocked,omitempty"`
}

func describeQueueJob(q *piqueue.Queue, s *piqueue.State, id uint64) (queueView, error) {
	j, n, err := s.Find(id)
	if err != nil {
		return queueView{}, err
	}
	return queueView{j, n, q.Dir(id), s.WorkerStatus(), s.Blocked}, nil
}

func runQueue(q *piqueue.Queue, args []string, in io.Reader, out, diag io.Writer) error {
	cmd, params := args[0], args[1:]
	flags := flag.NewFlagSet("queue "+cmd, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	var resume, asJSON, all bool
	var key string
	var timeout time.Duration
	count := 1
	switch cmd {
	case "worker":
		flags.BoolVar(&resume, "resume", false, "")
		count = 0
	case "pause":
		count = 0
	case "show", "list":
		flags.BoolVar(&asJSON, "json", false, "")
		if cmd == "list" {
			count = 0
			flags.BoolVar(&all, "all", false, "")
		}
	case "submit", "run", "wait":
		if cmd != "wait" {
			flags.StringVar(&key, "key", "", "")
		}
		if cmd != "submit" {
			flags.DurationVar(&timeout, "timeout", 0, "")
		}
	case "logs", "cancel":
	default:
		return errors.New(queueUsage)
	}
	// Permit both "wait 42 --timeout 2m" and "wait --timeout 2m 42".
	if count == 1 && len(params) > 1 && !strings.HasPrefix(params[0], "-") {
		params = append(append([]string{}, params[1:]...), params[0])
	}
	if err := flags.Parse(params); err != nil {
		return fmt.Errorf("%w\n%s", err, queueUsage)
	}
	if flags.NArg() != count || timeout < 0 {
		return errors.New(queueUsage)
	}
	arg := flags.Arg(0)
	switch cmd {
	case "worker":
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		f, err := os.Open(exe)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(h, f)
		f.Close()
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return q.Work(ctx, resume, piqueue.Worker{
			Version: fmt.Sprintf("%x", h.Sum(nil)), Log: diag,
			Probe: queueProbe, Execute: executeMeasurement,
		})
	case "pause":
		return q.Pause()
	case "submit", "run":
		if arg != "-" {
			f, err := os.Open(arg)
			if err != nil {
				return err
			}
			defer f.Close()
			in = f
		}
		req, err := piqueue.ReadRequest(in)
		if err != nil {
			return err
		}
		j, err := q.Submit(key, req, checkMeasurement)
		if err != nil {
			return err
		}
		if cmd == "submit" {
			_, err = fmt.Fprintln(out, j.ID)
			return err
		}
		fmt.Fprintf(diag, "job %d (%s)\n", j.ID, j.Name)
		return waitQueue(q, j.ID, timeout, out, diag)
	case "list":
		s, err := q.Snapshot()
		if err != nil {
			return err
		}
		views := []queueView{}
		ahead := 0
		for _, j := range s.Jobs {
			if j.Terminal() && !all {
				continue
			}
			v := queueView{Job: j, Dir: q.Dir(j.ID), WorkerStatus: s.WorkerStatus(), Blocked: s.Blocked}
			if !j.Terminal() {
				v.Ahead = ahead
				ahead++
			}
			views = append(views, v)
		}
		if asJSON {
			return json.NewEncoder(out).Encode(map[string]any{"worker_status": s.WorkerStatus(), "worker": s.Worker, "blocked": s.Blocked, "jobs": views})
		}
		fmt.Fprintln(out, strings.TrimSpace(fmt.Sprint("worker ", s.WorkerStatus(), " ", s.Worker, " ", s.Blocked)))
		tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "ID\tSTATE\tAHEAD\tNAME\tELAPSED\tPROGRESS")
		for _, v := range views {
			fmt.Fprintf(tw, "%d\t%s\t%d\t%s\t%s\t%s\n", v.ID, v.Status, v.Ahead, v.Name, jobElapsed(v.Job), strings.TrimSpace(v.Phase+" "+v.Reason))
		}
		return tw.Flush()
	}
	id, err := strconv.ParseUint(arg, 10, 64)
	if err != nil || id == 0 {
		return errors.New("expected a positive job ID")
	}
	switch cmd {
	case "cancel":
		return q.Cancel(id)
	case "wait":
		return waitQueue(q, id, timeout, out, diag)
	}
	s, err := q.Snapshot()
	if err != nil {
		return err
	}
	v, err := describeQueueJob(q, s, id)
	if err != nil {
		return err
	}
	if cmd == "logs" {
		f, e := os.Open(filepath.Join(v.Dir, "events.log"))
		if errors.Is(e, os.ErrNotExist) && (v.Started.IsZero() || v.Status == piqueue.Running) {
			return nil
		}
		if e != nil {
			return e
		}
		defer f.Close()
		_, e = io.Copy(out, f)
		return e
	}
	if asJSON {
		return json.NewEncoder(out).Encode(v)
	}
	fmt.Fprintf(out, "job=%d name=%s state=%s ahead=%d worker=%s elapsed=%s cancel_requested=%t\nphase=%s reason=%s\nsubmitted=%s started=%s finished=%s\nresult_dir=%s\n",
		v.ID, v.Name, v.Status, v.Ahead, v.WorkerStatus, jobElapsed(v.Job), v.CancelRequested, v.Phase, v.Reason,
		v.Submitted, v.Started, v.Finished, v.Dir)
	if v.Blocked != "" {
		fmt.Fprintln(out, "blocked:", v.Blocked)
	}
	return nil
}

func jobElapsed(j *piqueue.Job) time.Duration {
	start, end := j.Started, j.Finished
	if start.IsZero() {
		start = j.Submitted
	}
	if end.IsZero() {
		end = time.Now()
	}
	return end.Sub(start).Round(time.Second)
}

func waitQueue(q *piqueue.Queue, id uint64, timeout time.Duration, out, diag io.Writer) error {
	var deadline <-chan time.Time
	if timeout > 0 {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		deadline = timer.C
	}
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	var last string
	var reported time.Time
	for {
		s, err := q.Snapshot()
		if err != nil {
			return err
		}
		v, err := describeQueueJob(q, s, id)
		if err != nil {
			return err
		}
		if v.Terminal() {
			if v.Status == piqueue.Succeeded {
				_, err = fmt.Fprintln(out, v.Dir)
				return err
			}
			code := map[string]int{piqueue.Failed: 1, piqueue.Cancelled: 3, piqueue.Interrupted: 4}[v.Status]
			return queueExit{code, fmt.Errorf("job %d %s: %s (%s)", id, v.Status, v.Reason, v.Dir)}
		}
		if v.WorkerStatus != "online" && !(v.WorkerStatus == "draining" && v.Status == piqueue.Running) {
			return queueExit{75, fmt.Errorf("job %d retained, worker %s; retry pillm queue wait %d", id, strings.TrimSpace(v.WorkerStatus+" "+v.Blocked), id)}
		}
		line := strings.TrimSpace(fmt.Sprintf("job %d %s ahead=%d %s", id, v.Status, v.Ahead, v.Phase))
		if v.CancelRequested {
			line += " cancel_requested"
		}
		if line != last || time.Since(reported) >= 30*time.Second {
			fmt.Fprintf(diag, "%s elapsed=%s\n", line, jobElapsed(v.Job))
			last, reported = line, time.Now()
		}
		select {
		case <-deadline:
			return queueExit{124, fmt.Errorf("wait timed out; job %d retained", id)}
		case <-t.C:
		}
	}
}
