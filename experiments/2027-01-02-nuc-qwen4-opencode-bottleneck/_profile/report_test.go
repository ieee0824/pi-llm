package chat

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const recordDir = "experiments/2027-01-02-nuc-qwen4-opencode-bottleneck"

func records[T any](t *testing.T, path string, n int) []T {
	t.Helper()
	file := filepath.Join(benchRoot(t), path+".jsonl")
	if data := os.Getenv("NUC_BENCH_DATA"); data != "" && filepath.Dir(path) == recordDir {
		if !filepath.IsAbs(data) {
			t.Fatal("NUC_BENCH_DATA must be an absolute path")
		}
		file = filepath.Join(data, filepath.Base(path)+".jsonl")
	}
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var result []T
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var x T
		if err := json.Unmarshal(sc.Bytes(), &x); err != nil {
			t.Fatal(err)
		}
		result = append(result, x)
	}
	if sc.Err() != nil || len(result) != n {
		t.Fatal(path, len(result), sc.Err())
	}
	return result
}
func requireBench(t *testing.T, valid bool, scope string) {
	t.Helper()
	if !valid {
		t.Fatalf("invalid %s", scope)
	}
}

type distribution map[string][]float64

func (d distribution) add(k string, x float64) { d[k] = append(d[k], x) }
func (d distribution) show(title string) {
	var keys []string
	for key := range d {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	fmt.Println(title, "median [min,max] n")
	for _, key := range keys {
		values := d[key]
		if len(values) == 0 {
			panic("empty sample")
		}
		sorted := slices.Sorted(slices.Values(values))
		n := len(sorted)
		mid := (sorted[(n-1)/2] + sorted[n/2]) / 2
		fmt.Printf("  %s %.6f [%.6f,%.6f] %d\n", key, mid, sorted[0], sorted[n-1], n)
	}
}

type prevTurn struct {
	controlTurn
	Skipped, LCP, Previous int
	EOG                    bool
	ToHTTP                 float64 `json:"to_http_s"`
	Encode                 float64 `json:"encode_s"`
	Wait                   float64 `json:"wait_s"`
	Setup                  float64 `json:"setup_s"`
	First                  float64 `json:"first_s"`
	Body                   float64 `json:"first_http_s"`
	Last                   float64 `json:"last_s"`
	Display                float64 `json:"display_s"`
}
type prevRow struct {
	Trial struct{ Version, Mode, Task string }
	Ready float64 `json:"ready_s"`
	Turns []prevTurn
}

func previousTimes(t *testing.T) map[string][2]controlTurn {
	ref := map[string][2]controlTurn{}
	ordinary, held, all, groups := distribution{}, distribution{}, distribution{}, distribution{}
	for _, r := range records[prevRow](t, priorDir+"/board", 32) {
		x := r.Trial
		if x.Version != "go" {
			continue
		}
		all.add("ready_s", r.Ready)
		requireBench(t, len(r.Turns) == 2, "prior length")
		if x.Mode == "agent" {
			c := [2]controlTurn{r.Turns[0].controlTurn, r.Turns[1].controlTurn}
			old, ok := ref[x.Task]
			requireBench(t, !ok || c == old, "prior reference")
			ref[x.Task] = c
		}
		for i, s := range r.Turns {
			front := s.Encode + s.Wait + s.Setup
			lag := s.Body - front - s.First
			tail := s.Display - s.ToHTTP - s.Body
			requireBench(t, s.EOG && s.Display > 0 && s.First > 0 && s.Last > s.First && s.ToHTTP >= 0 && lag >= 0 && tail >= 0 && s.Inputs > s.Skipped && q4.ValidDigest(s.InputSHA) && q4.ValidDigest(s.TopSHA), "prior timing")
			requireBench(t, math.Abs(s.ToHTTP+front+s.First+lag+tail-s.Display) < 1e-7, "end-to-end")
			// The first content was withheld at least until the end-of-generation token.
			d := ordinary
			if s.Body >= front+s.Last {
				d = held
			}
			for _, dest := range []distribution{d, all} {
				dest.add("to_http", s.ToHTTP)
				dest.add("encode", s.Encode)
				dest.add("queue_setup", s.Setup+s.Wait)
				dest.add("first", s.First)
				dest.add("lag_to_body", lag)
				dest.add("body_to_code", tail)
				dest.add("code", s.Display)
				dest.add("first_pct", 100*s.First/s.Display)
				dest.add("first_pct_body", 100*s.First/(s.ToHTTP+s.Body))
				dest.add("hold_pct", 100*lag/s.Display)
			}
			name := fmt.Sprintf("%s.%s.turn%d", x.Mode, x.Task, i+1)
			groups.add(name+".new", float64(s.Inputs-s.Skipped))
			groups.add(name+".first", s.First)
			groups.add(name+".lag_to_body", lag)
			groups.add(name+".body_to_code", tail)
			groups.add(name+".code", s.Display)
		}
	}
	requireBench(t, len(ref) == 2 && len(all["ready_s"]) == 16 && len(ordinary["code"]) == 28 && len(held["code"]) == 4, "prior sample count")
	ordinary.show("Ordinary (s)")
	held.show("Held (s)")
	all.show("All (s)")
	groups.show("Conditions (s)")
	return ref
}

func account(t *testing.T, d distribution, r runRecord, decode bool) {
	p, c := r.Phase, r.Decode
	if err := r.check(); err != nil {
		t.Fatal(err)
	}
	n, total, prep, wall := r.Inputs-r.Receipt.Skipped, p[0], p[2], r.First
	parts := slices.Clone(r.CPU.Ticks)
	for i := range parts {
		parts[i] -= c[i]
	}
	if decode {
		n, total, prep, wall = r.Outputs-1, p[3]-p[0], p[5]-p[2], r.DecodeS
		parts = slices.Clone(c[:7])
		requireBench(t, r.EOG && n > 1 && math.Abs(r.TPS-float64(n-1)/wall) < 1e-8, "decode rate")
		for i, key := range []string{"vocab", "qkv_gate", "other2048", "wide4096", "narrow", "hc8192"} {
			d.add("q8."+key, 1000*float64(r.Opt[i])/float64(r.Hz*n))
		}
		d.add("q8.pair_pct", 100*float64(r.Opt[0]+r.Opt[1])/float64(c[1]))
		d.add("jobs", float64(c[7])/float64(n))
	}
	unit := 1000 / float64(r.Hz*n)
	requireBench(t, n > 0 && float64(total)/float64(r.Hz) <= wall && total > 0, "external timing")
	parts = append(parts, total-tickSum(parts))
	for i, key := range []string{"q4_solo", "q8", "bf16", "f32", "experts", "gdn", "attention", "unclassified"} {
		d.add(key+"_ms", float64(parts[i])*unit)
		d.add(key+"_pct", 100*float64(parts[i])/float64(total))
	}
	d.add("prep_inside_q8_ms", float64(prep)*unit)
	d.add("model_ms", float64(total)*unit)
	d.add("wall_ms", wall*1000/float64(n))
	d.add("wall_model_pct", 100*float64(total)/float64(r.Hz)/wall)
	d.add("outside_s", wall-float64(total)/float64(r.Hz))
}

func boardTimes(t *testing.T, ref map[string][2]controlTurn) map[string]runRecord {
	list := records[runRecord](t, recordDir+"/board", 27)
	schedule := scheduleBoard()
	byTask, full, prior, scale := distribution{}, map[string]runRecord{}, map[string]runRecord{}, map[[2]int]runRecord{}
	pre, noDraft, draft := distribution{}, distribution{}, distribution{}
	proposed, accepted, checks, missing := 0, 0, 0, 0
	for i, r := range list {
		requireBench(t, r.condition == schedule[i] && q4.ValidDigest(r.FirstSHA) && q4.ValidDigest(r.TopSHA) && q4.ValidDigest(r.InputSHA), "condition/digests")
		if r.Arm == "scale" {
			requireBench(t, r.Delivery == nil && r.FirstSHA == r.TopSHA && r.Outputs == 1 && r.Inputs == full[r.Task].Inputs+r.Pad, "scaling")
			if r.Pad == 0 {
				requireBench(t, r.InputSHA == full[r.Task].InputSHA && r.FirstSHA == full[r.Task].FirstSHA, "scaling base")
			}
			scale[[2]int{r.Round, r.Pad}] = r
			continue
		}
		if old, ok := full[r.Task]; ok {
			requireBench(t, r.Inputs == old.Inputs && r.InputSHA == old.InputSHA && r.Outputs == old.Outputs && r.TopSHA == old.TopSHA && r.FirstSHA == old.FirstSHA, "same answer")
		} else {
			full[r.Task] = r
		}
		if control, ok := ref[r.Task]; ok {
			requireBench(t, control[0] == (controlTurn{r.Inputs, r.Outputs, r.InputSHA, r.TopSHA}), "OpenCode first turn")
		}
		requireBench(t, r.Delivery != nil && !r.Delivery.Call && !r.Delivery.Warning && r.Delivery.Deferred == (r.Task == "sign"), "delivery")
		account(t, pre, r, false)
		parts := noDraft
		if r.Arm == "B" {
			parts = draft
			byTask.add(r.Task+".B.first_reply_position", float64(r.FirstReady))
			checks += r.Checks
			missing += r.Late
			proposed += r.Draft[2]
			accepted += r.Draft[3]
			requireBench(t, (r.FirstReady > 0) == (r.Late < r.Checks) && r.Late >= 0 && r.Late <= r.Checks && r.Draft[0]+3*r.Draft[1] == r.Draft[2] && r.Draft[3] <= r.Draft[2] && r.Checks+r.Draft[3] == r.Outputs-1, "proposals")
		}
		account(t, parts, r, true)
		name := r.Task + "." + r.Arm + "."
		byTask.add(name+"first", r.First)
		byTask.add(name+"tps", r.TPS)
		byTask.add(name+"intervals", r.DecodeS)
		byTask.add(name+"marker_lag", r.Delivery.MarkerS-r.First)
		byTask.add(name+"body_lag", r.Delivery.FirstS-r.First)
		if a, ok := prior[r.Task]; ok && a.Round == r.Round {
			b := r
			if b.Arm == "A" {
				a, b = b, a
			}
			byTask.add(r.Task+".delta_first_s", b.First-a.First)
			byTask.add(r.Task+".gain_pct", 100*(b.TPS/a.TPS-1))
			byTask.add(r.Task+".decode_saved", a.DecodeS-b.DecodeS)
		}
		prior[r.Task] = r
	}
	fmt.Printf("Draft checks %d, no reply %d, proposed %d, accepted %d\n", checks, missing, proposed, accepted)
	byTask.show("A/B")
	pre.show("Input through first (ms / uncached position)")
	noDraft.show("A (ms / interval)")
	draft.show("B (ms / interval)")
	for _, pad := range []int{0, 128, 512} {
		d := distribution{}
		for i := 1; i <= 3; i++ {
			r, base := scale[[2]int{i, pad}], scale[[2]int{i, 0}]
			other := scale[[2]int{1, pad}]
			requireBench(t, r.FirstSHA == other.FirstSHA && r.InputSHA == other.InputSHA, "padding stability")
			account(t, d, r, false)
			d.add("first_s", r.First)
			if pad != 0 {
				d.add("extra_s", r.First-base.First)
				d.add("extra_ms_per_id", 1000*(r.First-base.First)/float64(pad))
			}
		}
		d.show(fmt.Sprint("Padding ", pad))
	}
	return full
}

type uiRecord struct {
	Pair    int     `json:"pair"`
	Arm     string  `json:"arm"`
	Ready   float64 `json:"ready_s"`
	Enter   float64 `json:"enter_to_marker_s"`
	Marker  float64 `json:"marker_to_pty_s"`
	Name    float64 `json:"name_to_pty_s"`
	End     float64 `json:"marker_to_end_s"`
	Flushed float64 `json:"marker_emit_s"`
	Line    float64 `json:"marker_to_line_s"`
}

func displayTimes(t *testing.T, sign runRecord) {
	u := records[uiRecord](t, recordDir+"/tui", 8)
	d := distribution{}
	for i, r := range u {
		requireBench(t, r.Pair == i/2+1 && r.Arm == string("ABBABAAB"[i]) && r.Marker > 0 && r.Marker < r.End && r.Name >= 0 && r.Flushed > 0 && math.Abs(r.End-2.8) < .03, "UI")
		d.add("marker_"+r.Arm, r.Marker)
		d.add("identifier_"+r.Arm, r.Name)
		d.add("flush_ms", 1000*r.Flushed)
		d.add("stream_s", r.End)
		if i%2 == 1 {
			a, b := u[i-1], r
			if b.Arm == "A" {
				a, b = b, a
			}
			d.add("marker_difference", b.Marker-a.Marker)
			d.add("name_difference", b.Name-a.Name)
		}
	}
	d.show("Synthetic OpenCode")
	example := records[tagDetails](t, recordDir+"/tag", 1)[0]
	trial := example.Board
	if err := trial.check(); err != nil {
		t.Fatal(err)
	}
	s := trial.Delivery
	requireBench(t, trial.InputSHA == sign.InputSHA && trial.TopSHA == sign.TopSHA && s != nil && !s.Warning && !s.Call && s.Deferred && s.Kind == "tag" && example.EndTag && example.Inner == "function-tag" && example.Reason == "non-object" && example.OpeningAt < example.RejectedAt && example.RejectedAt < s.Marker && s.Marker < example.CloseAt && s.First == trial.Outputs, "tag")
	fmt.Printf("Tag: %s at %d, def at %d, EOG at %d, lag to rejection %.6f, upper bounds %.6f s (body), %.6f s (code)\n", example.Inner, example.RejectedAt, s.Marker, s.First, example.RejectedS-trial.First, s.FirstS-example.RejectedS, s.FirstS-max(example.RejectedS, s.MarkerS))
}

func historyTimes(t *testing.T, ref map[string][2]controlTurn, full map[string]runRecord) {
	extra := records[tagDetails](t, recordDir+"/tag", 1)[0]
	h := records[historyResult](t, recordDir+"/history", 12)
	for j, k := range []string{"rises", "sign"} {
		d := distribution{}
		var digest, top string
		for i, x := range h[j*6 : j*6+6] {
			requireBench(t, x.Task == k && x.Round == i/2+1 && x.Arm == string("ABBAAB"[i]) && (x.Advance != nil) == (x.Arm == "B"), "history order")
			start, target := x.Initial, x.Followup
			requireBench(t, x.GeneratedLCP == start.Inputs-7 && (x.Tag == "declared-write") == (k == "sign"), "history boundary or tool classification")
			requireBench(t, start.InputSHA == full[k].InputSHA && start.TopSHA == full[k].FirstSHA && start.Outputs == 1 && start.Receipt != nil && start.Receipt.Reason == "guide" && start.Receipt.Skipped == 256, "initial")
			requireBench(t, (controlTurn{target.Inputs, target.Outputs, target.InputSHA, target.TopSHA}) == ref[k][1], "follow-up identity")
			prev := start
			stages := []stageResult{start, target}
			if x.Advance != nil {
				p := *x.Advance
				if digest == "" {
					digest, top = p.InputSHA, p.TopSHA
				}
				requireBench(t, p.InputSHA == digest && p.TopSHA == top && p.Outputs == 1 && p.Encode > 0 && p.Receipt != nil && p.Receipt.Reason == "hit" && p.Receipt.Skipped == start.Receipt.Points[0] && p.Receipt.LCP == x.GeneratedLCP, "advance")
				prev = p
				stages = append(stages, p)
				d.add("prep", p.Encode+p.Wall)
				d.add("prep_encode", p.Encode)
				d.add("prep_board", p.Wall)
			}
			for _, step := range stages {
				requireBench(t, step.Calls > 0 && step.First > 0 && step.Setup >= 0 && step.Wall > step.First+step.Setup && step.Receipt != nil && len(step.Receipt.Points) == 2 && q4.ValidDigest(step.TopSHA) && q4.ValidDigest(step.InputSHA), "stage")
			}
			requireBench(t, target.Receipt.Reason == "hit" && target.Receipt.Skipped == prev.Receipt.Points[0] && target.Receipt.LCP >= target.Receipt.Skipped && x.GeneratedLCP < start.Inputs, "follow-up hit")
			d.add("first_"+x.Arm, target.First)
			d.add("remaining_"+x.Arm, float64(target.Inputs-target.Receipt.Skipped))
			if x.Arm == "A" {
				requireBench(t, x.GeneratedLCP == target.Receipt.LCP, "no generated suffix reuse")
			}
			if i%2 == 1 {
				a, b := h[j*6+i-1], x
				if b.Arm == "A" {
					a, b = b, a
				}
				delta := a.Followup.First - b.Followup.First
				need := b.Advance.Wall + b.Advance.Encode
				d.add("ask_saved", delta)
				d.add("immediate_penalty", need-delta)
				net := delta + a.Followup.Setup - b.Followup.Setup
				d.add("penalty_with_setup", need-net)
				for _, idle := range []float64{2, 5} {
					d.add(fmt.Sprintf("savings_if_idle_%.0fs", idle), net-max(need-idle, 0))
				}
				d.add("total_wall_penalty", need+b.Followup.Wall-a.Followup.Wall)
				d.add("first_reduction_pct", 100*delta/a.Followup.First)
			}
		}
		d.show("Follow-up " + k)
		fmt.Printf("%s: net previous body IDs %d\n", k, ref[k][1].Inputs-extra.NoBody[k])
	}
}

// No board, OpenCode, model, credentials, or external service required.
func TestBottleneckReport(t *testing.T) {
	ref := previousTimes(t)
	full := boardTimes(t, ref)
	displayTimes(t, full["sign"])
	historyTimes(t, ref, full)
}

// Perturb a copy of the real record. A lost CPU restore, altered timer,
// truncated row or missing guide hit must not silently affect the summary.
func TestBottleneckIntegrity(t *testing.T) {
	rows := records[runRecord](t, recordDir+"/board", 27)
	for i, change := range []func(*runRecord){
		func(r *runRecord) { r.CPU.Restored[1]-- },
		func(r *runRecord) { r.Opt[1]++ },
		func(r *runRecord) { r.Phase = r.Phase[:3] },
		func(r *runRecord) { r.Receipt.Skipped = 0 },
		func(r *runRecord) { r.CPU.Ticks[4] = -1 },
		func(r *runRecord) { r.QSA[1] = 1 },
	} {
		r := &rows[i]
		if err := r.check(); err != nil {
			t.Fatal(err)
		}
		change(r)
		if r.check() == nil {
			t.Fatal("accepted invalid record", i)
		}
	}
}
