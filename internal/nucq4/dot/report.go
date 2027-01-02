package dot

import (
	"errors"
	"math"
	"slices"
	"strconv"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

type metrics map[string]float64
type distribution [3]float64 // median, minimum, maximum
type summary map[int]map[string]distribution
type comparison struct {
	Change distribution `json:"change_pct"`
	Wins   int          `json:"wins"`
	Pairs  int          `json:"pairs"`
}
type microResult struct {
	US        distribution `json:"us"`
	Change    float64      `json:"change_pct"`
	Wins      int          `json:"wins"`
	Bandwidth float64      `json:"effective_GBs"`
}
type pairResult struct {
	Measures summary               `json:"measures"`
	Paired   map[string]comparison `json:"paired"`
	Percent  []float64             `json:"digit_percent,omitempty"`
}
type totals struct {
	Calls       int `json:"calls"`
	Predictions int `json:"predictions"`
	Audited     int `json:"audited_predictions"`
	Guards      int `json:"guards"`
}
type report struct {
	Micro       map[int]microResult   `json:"micro"`
	Winner      int                   `json:"winner"`
	DevWins     int                   `json:"dev_wins"`
	DevPass     bool                  `json:"dev_pass"`
	Development summary               `json:"development"`
	Fresh       map[string]pairResult `json:"fresh"`
	Percent     []float64             `json:"digit_percent"`
	Estimated   map[string]metrics    `json:"estimated_vnni_per_step"`
	Short       map[string]comparison `json:"short"`
	Supported   bool                  `json:"supported"`
	Packed      map[string]pairResult `json:"packed"`
	PackedShort map[string]comparison `json:"packed_short"`
	Totals      totals                `json:"totals"`
}

// Decimal round-to-even without multiplying by a power of ten first.
func round(v float64, digits int) float64 {
	x, _ := strconv.ParseFloat(strconv.FormatFloat(v, 'f', digits, 64), 64)
	return x
}
func median(xs []float64) float64 {
	v := slices.Clone(xs)
	slices.Sort(v)
	return (v[len(v)/2] + v[(len(v)-1)/2]) / 2
}
func dist(xs []float64) distribution {
	return distribution{round(median(xs), 6), round(slices.Min(xs), 6), round(slices.Max(xs), 6)}
}
func wins(v, base []float64) int {
	count := 0
	for i, x := range v {
		if x < base[i] {
			count++
		}
	}
	return count
}
func (r row) metrics() metrics {
	k := 1e3 / (float64(r.Predictions-1) * float64(r.Hz))
	return metrics{
		"target_ms": float64(r.Opt[0]+r.Opt[1]) * k,
		"vocab_ms":  float64(r.Opt[0]) * k, "qkv_ms": float64(r.Opt[1]) * k,
		"q8_ms": float64(r.Decode[1]) * k, "model_ms": float64(r.Phase[3]-r.Phase[0]) * k,
		"tps": r.TPS, "first_s": r.FirstS,
	}
}
func choose(rows []row) (winner, count int, pass bool, err error) {
	if err = check(rows, dev, 0); err != nil {
		return
	}
	var values [modes][]float64
	for _, r := range rows {
		if !r.Audit {
			values[r.Variant] = append(values[r.Variant], r.metrics()["target_ms"])
		}
	}
	best := math.Inf(1)
	for mode := 1; mode < modes; mode++ {
		if t := median(values[mode]); t < best {
			best = t
			winner = mode
		}
	}
	count = wins(values[winner], values[0])
	pass = count >= 3 && best < median(values[0])
	return
}
func microSummary(rows []microRow) (map[int]microResult, error) {
	seq := order()
	if len(rows) != len(seq) {
		return nil, errors.New("incomplete micro trials")
	}
	var us [modes][]float64
	for i, r := range rows {
		if seq[i] != (step{r.Trial, r.Mode}) {
			return nil, errors.New("micro schedule")
		}
		if err := r.validate(); err != nil {
			return nil, err
		}
		us[r.Mode] = append(us[r.Mode], float64(r.Shape[2])*1e6/(4*float64(r.Hz)))
	}
	out := map[int]microResult{}
	for m, v := range us {
		out[m] = microResult{dist(v), round((median(v)/median(us[0])-1)*100, 5), wins(v, us[0]), round(projectionRows*2176/1e3/median(v), 4)}
	}
	return out, nil
}

func summarize(rows []row) summary {
	byMode := map[int]map[string][]float64{}
	for _, r := range rows {
		if r.Audit {
			continue
		}
		if byMode[r.Variant] == nil {
			byMode[r.Variant] = map[string][]float64{}
		}
		for name, x := range r.metrics() {
			byMode[r.Variant][name] = append(byMode[r.Variant][name], x)
		}
	}
	out := summary{}
	for m, cols := range byMode {
		out[m] = map[string]distribution{}
		for name, values := range cols {
			out[m][name] = dist(values)
		}
	}
	return out
}

// Called only on a validated fresh series, after its two audit trials.
func adjacent(rows []row) []metrics {
	var pairs []metrics
	for i := 2; i < len(rows); i += 2 {
		a, b := rows[i], rows[i+1]
		if a.Variant != 0 {
			a, b = b, a
		}
		u, v := a.metrics(), b.metrics()
		diff := metrics{}
		for k, x := range u {
			diff[k] = (v[k]/x - 1) * 100
		}
		pairs = append(pairs, diff)
	}
	return pairs
}
func compare(pairs []metrics) map[string]comparison {
	result := map[string]comparison{}
	for k := range pairs[0] {
		var values []float64
		wins := 0
		for _, p := range pairs {
			values = append(values, p[k])
			if k == "tps" && p[k] > 0 || k != "tps" && p[k] < 0 {
				wins++
			}
		}
		result[k] = comparison{dist(values), wins, len(pairs)}
	}
	return result
}
func percentages(dot []int) []float64 {
	out := make([]float64, len(dot))
	for i, n := range dot {
		out[i] = round(float64(n*100)/float64(sum(dot)), 6)
	}
	return out
}

// Only VNNI instructions that consume weights. This is a static estimate,
// not a hardware performance counter.
func estimate(r row) (metrics, error) {
	if r.Variant != 1 || len(r.Dot) != 3 {
		return nil, errors.New("expected packed kernel")
	}
	for _, n := range r.Dot {
		if n%8 != 0 {
			return nil, errors.New("expected full eight-row tiles")
		}
	}
	base := sum(r.Dot) / 8 * 4
	bytes := r.Dot[2] / 8 * 4
	words := (r.Dot[0] + r.Dot[1]) / 8 * 8
	n := float64(r.Predictions - 1)
	return metrics{"control": float64(base) / n, "byte": round(float64(bytes)/n, 3),
		"word": round(float64(words)/n, 3), "packed": round(float64(bytes+words)/n, 3)}, nil
}
func (t *totals) add(rows []row) {
	t.Calls += len(rows)
	for _, r := range rows {
		t.Predictions += r.Predictions
		if r.Audit {
			t.Audited += r.Predictions
		}
		t.Guards += sum(r.Stats.Restored)
	}
}
func buildReport(data measurements) (report, error) {
	var result report
	if data.EFI != q4.DotEFI || data.Pages != q4.PageSHA {
		return result, errors.New("unexpected binary or weights")
	}
	if len(data.Samples) != len(names) || data.Packed == nil {
		return result, errors.New("primary comparison coverage")
	}
	training := data.Samples[dev]
	winner, count, pass, err := choose(training)
	if err != nil {
		return result, err
	}
	result.Winner, result.DevWins, result.DevPass = winner, count, pass
	result.Micro, err = microSummary(data.Micro)
	if err != nil {
		return result, err
	}
	result.Development = summarize(training)
	result.Percent = percentages(training[1].Dot)
	result.Estimated = map[string]metrics{}
	result.Estimated[dev], err = estimate(training[1])
	if err != nil {
		return result, err
	}
	result.Totals.add(training)
	if winner == 1 && len(data.Packed) != 0 || winner != 1 && len(data.Packed) != len(names)-1 {
		return result, errors.New("packed comparison coverage")
	}
	result.Fresh = map[string]pairResult{}
	result.Packed = map[string]pairResult{}
	var short, packedShort []metrics
	for _, name := range names[1:] {
		rows := data.Samples[name]
		if err = check(rows, name, winner); err != nil {
			return result, err
		}
		pairs := adjacent(rows)
		result.Fresh[name] = pairResult{Measures: summarize(rows), Paired: compare(pairs)}
		result.Totals.add(rows)
		packed := rows
		if winner != 1 {
			packed = data.Packed[name]
			if err = check(packed, name, 1); err != nil {
				return result, err
			}
			if err = packed[0].match(rows[0]); err != nil {
				return result, err
			}
			result.Totals.add(packed)
		}
		result.Estimated[name], err = estimate(packed[1])
		if err != nil {
			return result, err
		}
		extra := adjacent(packed)
		result.Packed[name] = pairResult{summarize(packed), compare(extra), percentages(packed[1].Dot)}
		if name != "routes" {
			short = append(short, pairs...)
			packedShort = append(packedShort, extra...)
		}
	}
	if len(short) != 8 || len(packedShort) != 8 {
		return result, errors.New("short pair count")
	}
	result.Short = compare(short)
	result.PackedShort = compare(packedShort)
	target := result.Short["target_ms"]
	result.Supported = pass && target.Wins >= 6 && target.Change[0] <= -1 && result.Short["tps"].Change[0] > 0
	return result, nil
}
