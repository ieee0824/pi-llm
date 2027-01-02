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

// Three calls at most per conversation. Never feed the follow-up (even as a
// partial token) to the optional preparation. All text stays in memory.
type historyCase struct {
	name, answer, tag string
	generatedLCP      int
	first, next       benchInput
	suffix            []int
	firstTop          string
}
type stageResult struct {
	InputSHA string      `json:"input_sha"`
	TopSHA   string      `json:"top2_sha"`
	Inputs   int         `json:"inputs"`
	Outputs  int         `json:"outputs"`
	Receipt  *q4.Receipt `json:"receipt"`
	Encode   float64     `json:"encode_s"`
	Setup    float64     `json:"setup_s"`
	First    float64     `json:"first_s"`
	Wall     float64     `json:"wall_s"`
	Calls    int         `json:"calls"`
}
type historyResult struct {
	Task         string       `json:"task"`
	Round        int          `json:"round"`
	Arm          string       `json:"arm"`
	Tag          string       `json:"tag_class"`
	GeneratedLCP int          `json:"generated_lcp"`
	Initial      stageResult  `json:"initial"`
	Advance      *stageResult `json:"advance,omitempty"`
	Followup     stageResult  `json:"followup"`
}

func lcpLen(a, b []int) int {
	i := 0
	for i < min(len(a), len(b)) && a[i] == b[i] {
		i++
	}
	return i
}

func (f *fixtures) historyInput(name, answer string, suffix []int, includeNext bool) (benchInput, error) {
	c := completion{guide: f.tools.prompt(true, true), limit: 1024, turns: []turn{{"user", questions[name][0]}, {"assistant", answer}}}
	if includeNext {
		c.turns = append(c.turns, turn{"user", questions[name][1]})
	}
	if err := c.encode(q4.CurrentLimits, f.vocab.Encode); err != nil {
		return benchInput{}, err
	}
	x := benchInput{ids: c.ids, end: bodyEnd(c.ids, suffix), sha: hashIDs(c.ids)}
	if !q4.PublicGuide(x.ids, x.end) {
		return x, errors.New("missing public explanation")
	}
	return x, nil
}
func (f *fixtures) historyCase(q *q4.Channel, h q4.Hello, name string, suffix []int) (historyCase, error) {
	tc := historyCase{name: name, first: f.input[benchKey{name, 0}], suffix: suffix}
	original := slices.Clone(tc.first.ids)
	f.observe = func(r *q4.Result) {
		for _, p := range r.Tokens[:r.Visible()] {
			original = append(original, p.ID)
		}
	}
	defer func() { f.observe = nil }()
	row := runRecord{condition: condition{name, 0, "A", 0, 1024}}
	answer, err := f.runBoard(q, h, &row)
	if err != nil {
		return tc, err
	}
	if row.Delivery.Call || row.Delivery.Warning {
		return tc, errors.New("not an ordinary answer")
	}
	tc.answer, tc.firstTop = answer, row.FirstSHA
	if strings.HasPrefix(strings.TrimSpace(answer), "<tool_call>") {
		tc.tag = "other"
		if _, after, ok := strings.Cut(answer, "<function="); ok {
			n, _, _ := strings.Cut(after, ">")
			if t := f.tools.find(n); t != nil {
				tc.tag = "declared-" + t.name
			} else {
				tc.tag = "undeclared"
			}
		}
	}
	tc.next, err = f.historyInput(name, answer, suffix, true)
	if err != nil {
		return tc, err
	}
	if tc.next.sha != f.prev[name][1].InputSHA {
		return tc, errors.New("follow-up digest mismatch")
	}
	tc.generatedLCP = lcpLen(original, tc.next.ids)
	return tc, nil
}

func sessionStep(q *q4.Channel, h q4.Hello, scope string, x benchInput, limit int, prev *benchInput, stage *stageResult) error {
	req := q4.Request{IDs: x.ids, Session: &q4.Reservation{End: x.end, Slots: 2, Guide: true, Scope: scope}, Limit: limit}
	begin := time.Now()
	r, err := q.Generate(req, q4.Options{})
	stage.Wall = time.Since(begin).Seconds()
	if err != nil {
		return err
	}
	stage.Inputs, stage.Outputs, stage.Receipt = len(x.ids), len(r.Tokens), r.Receipt
	stage.First, stage.Setup, stage.Calls = r.Times[0], r.Started.Sub(begin).Seconds(), r.Calls
	stage.InputSHA, stage.TopSHA = x.sha, hashTop(r.Tokens)
	if err := q.CheckState(h, false); err != nil {
		return err
	}
	// No clock calibration is needed here. Use actual host timestamps and
	// verify the UEFI timer partition and four CPU guards after the wall sample.
	row := runRecord{condition: condition{Arm: "A", Limit: limit}, First: stage.First, Calls: r.Calls, Outputs: stage.Outputs, Receipt: r.Receipt, EOG: r.EOG}
	if err := row.counters(q); err != nil {
		return err
	}
	if prev == nil {
		return row.checkReceipt("guide", q4.GuidePos)
	}
	lcp := lcpLen(prev.ids, x.ids)
	if r.Receipt == nil || r.Receipt.LCP != lcp {
		return errors.New("LCP mismatch")
	}
	saved := q4.Points(prev.end, 2)[0]
	if saved > lcp {
		return errors.New("checkpoint after divergence")
	}
	return row.checkReceipt("hit", saved)
}
func (f *fixtures) historyTrial(q *q4.Channel, h q4.Hello, tc historyCase, row *historyResult) (err error) {
	if err = benchReady(q, h); err != nil {
		return err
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
	row.Task, row.GeneratedLCP, row.Tag = tc.name, tc.generatedLCP, tc.tag
	scope := randomID(16)
	if err = sessionStep(q, h, scope, tc.first, 1, nil, &row.Initial); err != nil {
		return err
	}
	if row.Initial.TopSHA != tc.firstTop {
		return errors.New("first token changed")
	}
	prev := tc.first
	if row.Arm == "B" {
		begin := time.Now()
		// Uses only first user message and confirmed answer.
		pre, e := f.historyInput(tc.name, tc.answer, tc.suffix, false)
		row.Advance = &stageResult{Encode: time.Since(begin).Seconds()}
		if e != nil {
			return e
		}
		if err = sessionStep(q, h, scope, pre, 1, &prev, row.Advance); err != nil {
			return err
		}
		prev = pre
	}
	if err = sessionStep(q, h, scope, tc.next, 1024, &prev, &row.Followup); err != nil {
		return err
	}
	ref := f.prev[tc.name][1]
	if row.Followup.Outputs != ref.Outputs || row.Followup.TopSHA != ref.TopSHA {
		return errors.New("follow-up predictions differ from original OpenCode")
	}
	return nil
}

func TestBottleneckHistory(t *testing.T) {
	if os.Getenv("NUC_BENCH_BOARD") != "direct" {
		t.Skip("requires exclusive access to the direct NUC")
	}
	f := benchFixtures(t)
	suffix, err := f.vocab.Suffix()
	if err != nil {
		t.Fatal(err)
	}
	out := benchOutput(t)
	b := q4.Board{Timeout: 80 * time.Second}
	err = b.With(context.Background(), func(q *q4.Channel, h q4.Hello) error {
		if err := benchReady(q, h); err != nil {
			return err
		}
		for _, name := range []string{"rises", "sign"} {
			tc, e := f.historyCase(q, h, name, suffix)
			if e != nil {
				return e
			}
			for i, order := range []string{"AB", "BA", "AB"} {
				for _, arm := range order {
					row := historyResult{Round: i + 1, Arm: string(arm)}
					e = f.historyTrial(q, h, tc, &row)
					if err := json.NewEncoder(out).Encode(row); err != nil {
						return err
					}
					if err := out.Sync(); err != nil {
						return err
					}
					if e != nil {
						return fmt.Errorf("%s %d %s: %w", name, i+1, string(arm), e)
					}
					prep := 0.0
					if row.Advance != nil {
						prep = row.Advance.Wall + row.Advance.Encode
					}
					fmt.Printf("%s %d %s generated-LCP=%d tag=%s prep=%.3fs restored=%d first=%.3fs outputs=%d\n", name, i+1, string(arm), row.GeneratedLCP, row.Tag, prep, row.Followup.Receipt.Skipped, row.Followup.First, row.Followup.Outputs)
				}
			}
		}
		return benchReady(q, h)
	})
	if err != nil {
		t.Fatal(err)
	}
}
