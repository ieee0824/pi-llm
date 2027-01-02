package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
)

// Separate exploratory runs of both chat launchers. Each block has
// its own pair of extracted hosts, reused for a second launch.
func startupSchedule() []trial {
	var rows []trial
	for i, v := range []string{"python", "go", "go", "python", "go", "python", "python", "go"} {
		rows = append(rows, trial{Pair: i/2 + 1, Mode: fmt.Sprintf("startup%d", i/4+1), Task: "rises", Version: v, Order: i%2 + 1})
	}
	return rows
}

func directSchedule() []trial {
	rows := startupSchedule()[:4]
	for i := range rows {
		rows[i].Mode = fmt.Sprintf("direct%d", rows[i].Pair)
	}
	return rows
}

func (t trial) direct() bool { return t.Mode == "direct1" || t.Mode == "direct2" }

func (t trial) install() string {
	if t.Mode == "startup1" || t.Mode == "startup2" || t.direct() {
		return t.Mode + "-" + t.Version
	}
	return t.Version
}

// No per-token timers. The empty request completes only after the Metal
// process is ready. Stats are read once its worker has been joined.
func traceSetup(root, rev string) error {
	if rev == before {
		path := filepath.Join(root, "experiments/2027-01-01-nuc-qwen4-small-draft/small.py")
		for _, p := range [][2]string{
			{"def __enter__(self):", "\n        global bench_start, bench_mapped\n        bench_start = time.monotonic()"},
			{"self.bridge = bridge(self.helper, self.model, self.stderr, self.target)", "\n        bench_mapped = time.monotonic()"},
			{"self._send([], 0)\n        self._read()", "\n        global bench_ready\n        bench_ready = time.monotonic()"},
		} {
			if err := insert(path, p[0], p[1]); err != nil {
				return err
			}
		}
		return insert(filepath.Join(root, legacy, "session_cache.py"), "http_s=finished-received)", `
        import small
        self.stats["warmup"] = [v-ask for v in (small.bench_start, small.bench_mapped, small.bench_ready)]
`)
	}
	path := filepath.Join(root, "internal/nucq4/chat/draft.go")
	for _, p := range [][2]string{
		{"func (w *worker) run(ids []int) (err error) {", "\n\tbenchStart=time.Now()"},
		{"if err = d.load(w.ctx); err != nil {\n\t\treturn err\n\t}", "\n\tbenchMapped=time.Now()"},
		{"if _, err = query(job{}); err != nil {\n\t\treturn err\n\t}", "\n\tbenchReady=time.Now()"},
	} {
		if err := insert(path, p[0], p[1]); err != nil {
			return err
		}
	}
	session := filepath.Join(root, "internal/nucq4/chat/session.go")
	if err := insert(session, "type timings struct{ received, encoded, ready, displayed time.Time }", "\nvar benchStart,benchMapped,benchReady time.Time"); err != nil {
		return err
	}
	return insert(session, "s[\"http_s\"] = time.Since(clock.received).Seconds()", `
    s["warmup"]=[]float64{benchStart.Sub(r.Started).Seconds(),benchMapped.Sub(r.Started).Seconds(),benchReady.Sub(r.Started).Seconds()}
`)
}

func setupResults(board, extra io.Reader, w io.Writer) error {
	pairs, err := pairsFrom(board)
	if err != nil {
		return err
	}
	if len(pairs) != 16 {
		return errors.New("need the main time series")
	}
	plan := startupSchedule()
	d := json.NewDecoder(extra)
	d.DisallowUnknownFields()
	fmt.Fprintln(w, "block host turn vocab_s metal_s ready_vs_ask_s first_s last_s offered tok/s")
	for i := 0; i < len(plan); i++ {
		var r result
		if err = d.Decode(&r); err != nil {
			return err
		}
		if i == 0 && r.Trial.direct() {
			plan = directSchedule()
		}
		if r.Trial != plan[i] {
			return errors.New("unexpected setup order")
		}
		if err = r.check(); err != nil {
			return err
		}
		for k, s := range r.Turns {
			if err = compare(s, pairs[0].py.Turns[k]); err != nil {
				return err
			}
			v := s.Warmup
			if len(v) != 3 || v[0] > v[1] || v[1] > v[2] || v[2] > s.HTTP {
				return errors.New("missing or invalid setup timing")
			}
			fmt.Fprintf(w, "%s %s %d %.4f %.4f %.4f %.4f %.4f %d %.3f\n", r.Trial.Mode, r.Trial.Version, k+1, v[1]-v[0], v[2]-v[1], v[2], s.First, s.Last, *s.Proposed, s.speed())
		}
	}
	if d.Decode(new(result)) != io.EOF {
		return errors.New("extra startup observations")
	}
	return nil
}
