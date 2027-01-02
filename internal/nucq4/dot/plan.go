package dot

import (
	"errors"
	"fmt"
	"slices"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const (
	modes          = 5
	blocks         = (q4.VocabSize + 30*12288) * 64
	projectionRows = 32768
	microRows      = 8192 + 2048 + projectionRows + 2048 + 256
)

type step struct{ round, variant int }

func order() []step {
	var seq []step
	for r := range modes {
		for m := range modes {
			seq = append(seq, step{r, (r + m) % modes})
		}
	}
	return seq
}
func schedule(name string, winner int) []step {
	var seq []step
	if name == dev {
		for m := range modes {
			seq = append(seq, step{0, m})
		}
		for _, s := range order() {
			seq = append(seq, step{s.round + 1, s.variant})
		}
		return seq
	}
	if !slices.Contains(names[1:], name) || winner < 1 || winner >= modes {
		return nil
	}
	seq = []step{{0, 0}, {0, winner}}
	pattern := "ABBABAAB"
	if name == "routes" {
		pattern = "ABBA"
	}
	for i, ch := range pattern {
		m := 0
		if ch == 'B' {
			m = winner
		}
		seq = append(seq, step{1 + i/2, m})
	}
	return seq
}

type stats struct {
	IDs      []int  `json:"ids"`
	Jobs     int    `json:"jobs"`
	Work     []int  `json:"work"`
	Entered  []int  `json:"entered"`
	Restored []int  `json:"restored"`
	Ticks    []int  `json:"ticks"`
	Total    int    `json:"total"`
	Logits   string `json:"logits,omitempty"`
	Routes   string `json:"routes,omitempty"`
}
type microRow struct {
	Trial int   `json:"trial"`
	Mode  int   `json:"mode"`
	Hz    int   `json:"hz"`
	Shape []int `json:"shape"`
	Prep  int   `json:"prep"`
	Dot   []int `json:"dot"`
	Stats stats `json:"stats"`
}
type row struct {
	Opt         []int   `json:"opt"`
	Dot         []int   `json:"dot"`
	Phase       []int   `json:"phase"`
	Decode      []int   `json:"decode"`
	Batch       []int   `json:"batch"`
	Experts     []int   `json:"experts"`
	Emit        []int   `json:"emit"`
	QSA         []int   `json:"qsa"`
	Stats       stats   `json:"stats"`
	Case        string  `json:"case"`
	Audit       bool    `json:"audit"`
	Hz          int     `json:"hz"`
	Limit       int     `json:"limit"`
	EOG         bool    `json:"eog"`
	Visible     int     `json:"visible"`
	FirstS      float64 `json:"first_s"`
	TotalS      float64 `json:"total_s"`
	DecodeS     float64 `json:"decode_s"`
	TPS         float64 `json:"tps"`
	Inputs      int     `json:"inputs"`
	Predictions int     `json:"predictions"`
	First       string  `json:"first"`
	InputHash   string  `json:"input_hash"`
	Top2        string  `json:"top2"`
	Free        int     `json:"free"`
	Mode        string  `json:"mode"`
	Skipped     int     `json:"skipped"`
	SkipS       float64 `json:"skip_s"`
	Variant     int     `json:"variant"`
	Round       int     `json:"round"`
}
type series map[string][]row
type measurements struct {
	EFI     string     `json:"efi"`
	Pages   string     `json:"pages"`
	Micro   []microRow `json:"micro"`
	Samples series     `json:"samples"`
	Packed  series     `json:"packed"`
}

func sum(ns []int) int {
	v := 0
	for _, n := range ns {
		v += n
	}
	return v
}
func counters(ns []int, n int) bool {
	return len(ns) == n && slices.Min(ns) >= 0 && slices.Max(ns) < 1<<55
}
func (s stats) validate(audit bool) error {
	if !slices.Equal(s.IDs, []int{0, 2, 3, 1}) || s.Jobs <= 0 || !slices.Equal(s.Entered, s.Restored) ||
		!counters(s.Entered, 4) || slices.Min(s.Entered) == 0 || !counters(s.Work, 4) || slices.Min(s.Work) == 0 {
		return errors.New("missing work or CPU guard")
	}
	if !counters(s.Ticks, 7) || s.Total <= 0 || sum(s.Ticks) > s.Total {
		return errors.New("invalid CPU timing")
	}
	for _, v := range []string{s.Logits, s.Routes} {
		if audit && !q4.ValidDigest(v) || !audit && v != "" {
			return errors.New("invalid audit digest")
		}
	}
	return nil
}
func (r microRow) validate() error {
	if err := r.Stats.validate(false); err != nil {
		return err
	}
	if r.Mode < 0 || r.Mode >= modes || r.Trial < 0 || r.Trial >= modes || r.Hz <= 0 || !counters(r.Shape, 5) || slices.Min(r.Shape) == 0 ||
		sum(r.Shape) != r.Stats.Ticks[1] || r.Prep <= 0 || r.Prep >= sum(r.Shape) {
		return errors.New("bad Q8 timings")
	}
	var expected [3]int
	const n = projectionRows * 4
	if r.Mode == 1 {
		expected = [3]int{n * 32, n * 16, n * 16}
	} else if r.Mode != 0 {
		expected[2] = n * 64
	}
	if !slices.Equal(r.Dot, expected[:]) || slices.Min(r.Stats.Work) != microRows/8 || slices.Max(r.Stats.Work) != microRows/8 {
		return errors.New("CPU or packed block accounting")
	}
	return nil
}

// Fixed BATCH 16 127. Widths 16,8,4,2 are grouped separately before
// dispatching a possible scalar tail and the first predicted position.
func (r row) validateInput() error {
	n := r.Inputs - 1
	n16, n8, n4, n2, n1 := n/16, n/8%2, n/4%2, n/2%2, n%2
	jobs := n16 + n8 + n4 + n2
	mult := n - n1
	b, e := r.Batch, r.Experts
	if r.Skipped != 0 || r.SkipS != 0 || r.Mode != "16-127" || !counters(b, 6) || !counters(e, 3) ||
		b[0] != n8 || b[1] != n16 || b[2] != jobs+n1 || e[0] != 40*jobs || e[1] != 40*mult || 2*e[2] > 8*e[1] ||
		b[3] <= 0 || b[3] > 80*mult || b[4] != 8*e[1] || b[5] != 140*(mult-2*n2) {
		return errors.New("input or expert schedule")
	}
	if !counters(r.Emit, 4) || r.Emit[0] != r.Predictions || r.Emit[1] != 0 || r.Emit[2] <= 0 || r.Emit[3] != 0 {
		return errors.New("overlap or missing output")
	}
	return nil
}
func (r row) validate() error {
	if r.Variant < 0 || r.Variant >= modes || r.Audit != (r.Round == 0) {
		return errors.New("bad mode")
	}
	x, ok := inputs[r.Case]
	if !ok || r.Inputs != x.length || r.Limit != x.limit || r.InputHash != x.digest {
		return errors.New("wrong input")
	}
	n := r.Predictions - 1
	if n <= 0 || n >= r.Limit || !r.EOG && r.Predictions != r.Limit {
		return errors.New("wrong token count")
	}
	expected := n * blocks
	if r.Variant == 0 {
		expected = 0
	}
	if !counters(r.Dot, 3) || sum(r.Dot) != expected || r.Variant != 1 && (r.Dot[0] != 0 || r.Dot[1] != 0) {
		return errors.New("unexpected projection count")
	}
	if err := r.Stats.validate(r.Audit); err != nil {
		return err
	}
	if !q4.ValidDigest(r.First) || !q4.ValidDigest(r.Top2) {
		return errors.New("missing score digest")
	}
	p, d, o, s := r.Phase, r.Decode, r.Opt, r.Stats
	if !counters(p, 6) || !counters(d, 13) || !counters(o, 8) || !counters(r.QSA, 4) {
		return errors.New("missing phase counters")
	}
	if p[0] == 0 || slices.Min(o[:6]) == 0 || sum(o[:6]) != d[1] || d[1] != p[4]-p[1] || sum(d[:7]) > p[3]-p[0] ||
		p[3] != s.Total || p[4] != s.Ticks[1] || sum(s.Ticks)-sum(d[:7]) > p[0] ||
		p[5] < p[2] || p[5]-p[2] > d[1] || p[2] > p[1] || p[1] > p[0] || o[6] < o[7] || d[7] == 0 || d[8] == 0 {
		return errors.New("timing partition")
	}
	for i, v := range s.Ticks {
		if v < d[i] || (v == 0) != (i == 0) {
			return errors.New("timing component")
		}
	}
	for _, v := range d[9:] {
		if (v > 0) != r.Audit {
			return errors.New("decode audit state")
		}
	}
	visible := r.Predictions
	if r.EOG {
		visible--
	}
	if r.Hz <= 0 || r.FirstS <= 0 || r.TotalS <= r.FirstS || r.DecodeS <= 0 || r.DecodeS > r.TotalS-r.FirstS ||
		r.Visible != visible || r.TPS != float64(visible-1)/r.DecodeS {
		return errors.New("Mac timing")
	}
	return r.validateInput()
}
func (r row) match(ref row) error {
	if ref.First != r.First || ref.Top2 != r.Top2 || ref.EOG != r.EOG || ref.Predictions != r.Predictions || ref.InputHash != r.InputHash {
		return errors.New("answer changed")
	}
	if r.Audit && (!ref.Audit || ref.Stats.Logits != r.Stats.Logits || ref.Stats.Routes != r.Stats.Routes) {
		return errors.New("logit or expert mismatch")
	}
	return nil
}
func check(rows []row, name string, winner int) error {
	order := schedule(name, winner)
	if len(order) == 0 || len(rows) != len(order) {
		return fmt.Errorf("%s: incomplete trial schedule", name)
	}
	var digits []int
	for i, r := range rows {
		if r.Case != name || order[i] != (step{r.Round, r.Variant}) {
			return fmt.Errorf("%s: mixed case or reordered trial %d", name, i)
		}
		if err := r.validate(); err != nil {
			return fmt.Errorf("%s trial %d: %w", name, i, err)
		}
		if err := r.match(rows[0]); err != nil {
			return fmt.Errorf("%s trial %d: %w", name, i, err)
		}
		if r.Variant == 1 {
			if digits != nil && !slices.Equal(r.Dot, digits) {
				return errors.New("unstable eligibility")
			}
			digits = r.Dot
		}
	}
	return nil
}
