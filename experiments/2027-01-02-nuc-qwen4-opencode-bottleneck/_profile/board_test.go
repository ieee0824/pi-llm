package chat

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type condition struct {
	Task  string `json:"task"`
	Round int    `json:"round"`
	Arm   string `json:"arm"`
	Pad   int    `json:"pad"`
	Limit int    `json:"limit"`
}

func scheduleBoard() []condition {
	var seq []condition
	for i, order := range []string{"AB", "BA", "AB"} {
		for _, name := range []string{"rises", "sign", "triples"} {
			for _, arm := range order {
				seq = append(seq, condition{name, i + 1, string(arm), 0, 1024})
			}
		}
	}
	for i := range 3 {
		for j := range 3 {
			seq = append(seq, condition{"triples", i + 1, "scale", []int{0, 128, 512}[(j+i)%3], 1})
		}
	}
	return seq
}

type cpuTimes struct {
	IDs      []int `json:"ids"`
	Jobs     int   `json:"jobs"`
	Work     []int `json:"work"`
	Entered  []int `json:"entered"`
	Restored []int `json:"restored"`
	Ticks    []int `json:"ticks"`
	Total    int   `json:"total"`
}

type runRecord struct {
	condition
	Inputs     int         `json:"inputs"`
	InputSHA   string      `json:"input_sha"`
	TopSHA     string      `json:"top2_sha"`
	FirstSHA   string      `json:"first_sha"`
	Outputs    int         `json:"outputs"`
	EOG        bool        `json:"eog"`
	Receipt    *q4.Receipt `json:"receipt"`
	First      float64     `json:"first_s"`
	DecodeS    float64     `json:"decode_s"`
	Done       float64     `json:"done_s"`
	TPS        float64     `json:"tps"`
	Hz         int         `json:"hz"`
	Calls      int         `json:"calls"`
	CPU        cpuTimes    `json:"cpu"`
	Phase      []int       `json:"phase"`
	Decode     []int       `json:"decode"`
	Opt        []int       `json:"opt"`
	QSA        []int       `json:"qsa"`
	Batch      []int       `json:"batch"`
	Experts    []int       `json:"experts"`
	Emit       []int       `json:"emit"`
	Draft      []int       `json:"draft,omitempty"`
	Checks     int         `json:"draft_checks,omitempty"`
	Late       int         `json:"draft_no_reply,omitempty"`
	FirstReady int         `json:"draft_ready_at,omitempty"`
	Delivery   *delivery   `json:"delivery,omitempty"`
}

// Observe only fields owned by the synchronous side of the Go worker.
// A nil offer is ambiguous. next.width distinguishes an available reply
// with no suitable suggestion from returning without starting another job.
type observedWorker struct {
	*worker
	row *runRecord
}

func (w observedWorker) Propose(history []int, n int) []int {
	out := w.worker.Propose(history, n)
	w.row.Checks++
	if w.next.width == 0 {
		w.row.Late++
	} else if w.row.FirstReady == 0 {
		w.row.FirstReady = len(history)
	}
	return out
}
func benchReady(q *q4.Channel, h q4.Hello) error {
	if h.Status != (q4.Status{Pages: q4.Pages, Wide: 1, Checked: 1}) || h.State != q4.State {
		return errors.New("model or vector state mismatch")
	}
	if err := q.CheckState(h, false); err != nil {
		return err
	}
	lim, err := q.Limits()
	if err != nil {
		return err
	}
	if lim != q4.CurrentLimits {
		return errors.New("wrong limits")
	}
	for _, item := range [][2]string{
		{"Q4 SESSION LAST", q4.NoSession}, {"Q4 SESSION", "Q4 SESSION 1 2"}, {"Q4 GUIDE", "Q4 GUIDE 1 256 1"},
		{"Q4 SMP", "Q4 SMP 2"}, {"Q4 MODE", "Q4 MODE " + q4.Fast + " 4 0"}, {"Q4 QSA", "Q4 QSA 7"},
		{"Q4 OPT", "Q4 OPT 2 770000"}, {"Q4 SPEC", "Q4 SPEC 0"}, {"Q4 INDEX", "Q4 INDEX 1 2051"},
		{"Q4 DOT", "Q4 DOT 0"}, {"Q4 BATCH", "Q4 BATCH 16 127"}, {"Q4 DRAFT", "Q4 DRAFT 1 3"},
	} {
		if err := q.Check(item[0], item[1]); err != nil {
			return err
		}
	}
	if p, e := q.Prefix(""); e != nil {
		return e
	} else if !p.Enabled {
		return errors.New("need prefix on")
	}
	if p, e := q.Prefill(""); e != nil {
		return e
	} else if p.Name != "mix4" {
		return errors.New("need mix4")
	}
	return nil
}
func (row *runRecord) counters(q *q4.Channel) error {
	line, err := q.Ask("Q4 LAST")
	if err != nil {
		return err
	}
	body, ok := strings.CutPrefix(line, "Q4 LAST "+q4.Fast+" 4 ")
	s := &row.CPU
	fields := strings.Fields(body)
	names := []string{"ids", "jobs", "work", "entered", "restored", "ticks", "total"}
	dst := []any{&s.IDs, &s.Jobs, &s.Work, &s.Entered, &s.Restored, &s.Ticks, &s.Total}
	if !ok || len(fields) != len(names) {
		return errors.New("unexpected Q4 LAST format")
	}
	for i, key := range names {
		text, found := strings.CutPrefix(fields[i], key+"=")
		if !found || json.Unmarshal([]byte(text), dst[i]) != nil {
			return fmt.Errorf("invalid CPU %s", key)
		}
	}
	for _, item := range []struct {
		cmd string
		n   int
		dst *[]int
	}{
		{"PHASE", 6, &row.Phase}, {"DECODE LAST", 13, &row.Decode}, {"OPT LAST", 8, &row.Opt},
		{"QSA LAST", 4, &row.QSA}, {"BATCH LAST", 6, &row.Batch}, {"EXPERT LAST", 3, &row.Experts}, {"EMIT LAST", 4, &row.Emit},
	} {
		*item.dst, err = q.Counts("Q4 "+item.cmd, item.n)
		if err != nil {
			return err
		}
	}
	return nil
}

func tickSum(v []int) int {
	n := 0
	for _, x := range v {
		n += x
	}
	return n
}
func (row *runRecord) check() error {
	if row.Hz <= 0 {
		return errors.New("missing clock")
	}
	return row.checkReceipt("guide", q4.GuidePos)
}
func (row *runRecord) checkReceipt(reason string, skipped int) error {
	s := row.CPU
	for _, c := range []struct {
		values []int
		length int
	}{
		{s.Ticks, 7}, {row.Phase, 6}, {row.Decode, 13}, {row.Opt, 8}, {row.QSA, 4}, {row.Batch, 6}, {row.Experts, 3}, {row.Emit, 4},
	} {
		if len(c.values) != c.length || slices.Min(c.values) < 0 {
			return errors.New("malformed counters")
		}
	}
	if !slices.Equal(s.IDs, []int{0, 2, 3, 1}) || len(s.Work) != 4 || slices.Min(s.Work) <= 0 || s.Jobs <= 0 || len(s.Entered) != 4 ||
		!slices.Equal(s.Entered, s.Restored) || slices.Min(s.Entered) <= 0 || tickSum(s.Entered) != row.Calls {
		return errors.New("CPU state or work mismatch")
	}
	if row.Receipt == nil || row.Receipt.Reason != reason || row.Receipt.Skipped != skipped {
		return errors.New("unexpected session restoration")
	}
	if row.First <= 0 || row.EOG != (row.Limit > 1) || row.Outputs < 1 || row.Outputs > row.Limit || row.Outputs != row.Emit[0] || row.Emit[1] != 0 || row.Emit[3] != 0 {
		return errors.New("answer or timing mismatch")
	}
	if (row.Arm == "B") != (len(row.Draft) == 4) || row.Arm == "B" && row.Checks == 0 {
		return errors.New("draft state mismatch")
	}
	p, d := row.Phase, row.Decode
	if tickSum(row.Opt[:6]) != d[1] || p[2] > p[1] || p[2] > p[5] || p[5]-p[2] > d[1] || tickSum(row.Opt[6:]) != 0 {
		return errors.New("Q8 partition mismatch")
	}
	if s.Total != p[3] || p[0] <= 0 || p[3] < p[0] || s.Ticks[1] != p[4] || p[4]-p[1] != d[1] || tickSum(s.Ticks)-tickSum(d[:7]) > p[0] || tickSum(d[:7]) > p[3]-p[0] || tickSum(row.QSA) != 0 || tickSum(d[9:]) != 0 {
		return errors.New("timer partition mismatch")
	}
	for i, w := range s.Ticks {
		if d[i] > w {
			return errors.New("negative phase")
		}
	}
	return nil
}

func (f *fixtures) runBoard(q *q4.Channel, h q4.Hello, row *runRecord) (text string, err error) {
	x := f.input[benchKey{row.Task, row.Pad}]
	row.Inputs, row.InputSHA = len(x.ids), x.sha
	req := q4.Request{IDs: x.ids, Limit: row.Limit, Session: &q4.Reservation{Scope: randomID(16), End: x.end, Slots: 2, Guide: true}}
	if row.Arm == "B" {
		d, closeDraft, e := TerminalDraft(f.root, f.vocab, "utility")
		if e != nil {
			return "", e
		}
		defer closeDraft()
		w, ok := d.(*worker)
		if !ok || !w.owner.overlap {
			return "", errors.New("unexpected draft method")
		}
		req.Drafter = observedWorker{w, row}
	}
	clocks, err := q.Counts("CLOCK", 5)
	if err != nil {
		return "", err
	}
	slices.Sort(clocks)
	if clocks[0] <= 1000000 || clocks[4] >= 1000000000 || float64(clocks[4])/float64(clocks[0]) >= 1.1 {
		return "", errors.New("unstable clock")
	}
	row.Hz = clocks[2] * 50
	// This is an exclusive connection. Never clear a pre-existing reservation.
	if err = q.Check("Q4 SESSION LAST", q4.NoSession); err != nil {
		return "", err
	}
	defer func() {
		if err == nil || !q4.TransportError(err) {
			_, e := q.ClearSession()
			if e == nil {
				e = benchReady(q, h)
			}
			err = errors.Join(err, e)
		}
	}()
	r, err := q.Generate(req, q4.Options{})
	if err != nil {
		return "", err
	}
	row.TopSHA, row.FirstSHA = hashTop(r.Tokens), hashTop(r.Tokens[:1])
	row.Outputs, row.EOG, row.Receipt, row.Draft, row.Calls = len(r.Tokens), r.EOG, r.Receipt, r.Draft, r.Calls
	row.First, row.DecodeS, row.Done, row.TPS = r.Times[0], r.DecodeSeconds(), r.Total, r.Speed()
	if err = row.counters(q); err != nil {
		return "", err
	}
	if err = row.check(); err != nil {
		return "", err
	}
	if row.Limit > 1 {
		if prev, ok := f.prev[row.Task]; ok && (prev[0].TopSHA != row.TopSHA || prev[0].Outputs != row.Outputs) {
			return "", errors.New("different from Go OpenCode reference")
		}
		rec, answer, e := f.replay(x, r)
		row.Delivery = &rec
		if f.observe != nil && e == nil {
			f.observe(r)
		}
		return answer, e
	}
	return "", nil
}
func TestBottleneckBoard(t *testing.T) {
	if os.Getenv("NUC_BENCH_BOARD") != "direct" {
		t.Skip("requires exclusive access to the direct NUC")
	}
	f := benchFixtures(t)
	if d, err := draftConfig(f.root, f.vocab.Pieces, "utility", true); err != nil || d.available() != "" {
		t.Fatal("check local draft assets")
	}
	out := benchOutput(t)
	b := q4.Board{Timeout: 80 * time.Second}
	first, full, answers := map[benchKey]string{}, map[string]string{}, map[string]string{}
	err := b.With(context.Background(), func(q *q4.Channel, h q4.Hello) error {
		if err := benchReady(q, h); err != nil {
			return err
		}
		for i, step := range scheduleBoard() {
			row := runRecord{condition: step}
			answer, e := f.runBoard(q, h, &row)
			if err := json.NewEncoder(out).Encode(row); err != nil {
				return err
			}
			if err := out.Sync(); err != nil {
				return err
			}
			if e != nil {
				return fmt.Errorf("row %d: %w", i+1, e)
			}
			key := benchKey{step.Task, step.Pad}
			if prior, ok := first[key]; ok && prior != row.FirstSHA {
				return errors.New("first prediction mismatch")
			}
			first[key] = row.FirstSHA
			if step.Limit > 1 {
				if prior, ok := full[step.Task]; ok && (prior != row.TopSHA || answers[step.Task] != answer) {
					return errors.New("answer mismatch across arms")
				}
				full[step.Task], answers[step.Task] = row.TopSHA, answer
			}
			fmt.Printf("%02d %s %+d %s first %.3fs, %d outputs, %.2f tok/s, draft %v", i+1, step.Task, step.Pad, step.Arm, row.First, row.Outputs, row.TPS, row.Draft)
			if d := row.Delivery; d != nil {
				fmt.Printf(" %s body=%d marker=%d proof=%d %s", d.Kind, d.First, d.Marker, d.Proof, d.Reason)
			}
			fmt.Println()
		}
		return benchReady(q, h)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Re-create the following user turn offline. No output text is persisted.
	for _, name := range []string{"rises", "sign"} {
		c := completion{guide: f.tools.prompt(true, true), limit: 1024, turns: []turn{{"user", questions[name][0]}, {"assistant", answers[name]}, {"user", questions[name][1]}}}
		if err := c.encode(q4.CurrentLimits, f.vocab.Encode); err != nil {
			t.Fatal(err)
		}
		ref := f.prev[name][1]
		fmt.Printf("second %s: inputs=%d, digest match=%t\n", name, len(c.ids), hashIDs(c.ids) == ref.InputSHA)
	}
}
