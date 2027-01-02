package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
)

type pair struct{ py, goHost result }

// The same report command accepts the four-launch pilot or a complete
// 32-launch series. Reject reordered, unmatched or partial measurements.
func pairsFrom(r io.Reader) ([]pair, error) {
	d := json.NewDecoder(r)
	d.DisallowUnknownFields()
	var rows []result
	for {
		var x result
		err := d.Decode(&x)
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if err = x.check(); err != nil {
			return nil, fmt.Errorf("launch %d: %w", len(rows)+1, err)
		}
		rows = append(rows, x)
	}
	if len(rows) == 0 {
		return nil, errors.New("empty log")
	}
	plan := schedule(rows[0].Trial.Task == "pilot")
	if len(rows) != len(plan) {
		return nil, fmt.Errorf("got %d launches, expected %d", len(rows), len(plan))
	}
	var out []pair
	for i, t := range plan {
		if rows[i].Trial != t {
			return nil, fmt.Errorf("unexpected launch %d", i+1)
		}
		if i%2 == 0 {
			continue
		}
		a, b := rows[i-1], rows[i]
		if a.Trial.Version != "python" {
			a, b = b, a
		}
		for k, s := range a.Turns {
			if err := compare(s, b.Turns[k]); err != nil {
				return nil, fmt.Errorf("%s pair %d turn %d: %w", t.Mode, t.Pair, k+1, err)
			}
		}
		out = append(out, pair{a, b})
	}
	return out, nil
}

type sample []float64

func (s sample) median() float64 {
	t := slices.Clone(s)
	slices.Sort(t)
	return (t[len(t)/2] + t[(len(t)-1)/2]) / 2
}

func (s sample) String() string {
	return fmt.Sprintf("%.4f [%.4f,%.4f]", s.median(), slices.Min(s), slices.Max(s))
}

type comparison struct {
	a, b, diff, pct sample
	wins, losses    int
}

func (c *comparison) add(a, b float64, higherBetter bool) {
	c.a = append(c.a, a)
	c.b = append(c.b, b)
	c.diff = append(c.diff, b-a)
	c.pct = append(c.pct, 100*(b/a-1))
	if a != b {
		if (b > a) == higherBetter {
			c.wins++
		} else {
			c.losses++
		}
	}
}

func (c comparison) show(w io.Writer, name string) {
	fmt.Fprintf(w, "%-16s %s   %s   %+.4f %+.2f%%  %d/%d/%d\n", name, c.a, c.b, c.diff.median(), c.pct.median(), c.wins, c.losses, len(c.a)-c.wins-c.losses)
}

type totals struct{ inputs, skipped, visible, accepted, proposed, empty int }

func (t *totals) count(s stats) {
	t.inputs += s.Inputs
	t.skipped += s.Skipped
	t.visible += s.Outputs - 1
	t.accepted += *s.Accepted
	t.proposed += *s.Proposed
	if *s.Proposed == 0 {
		t.empty++
	}
}

func report(r io.Reader, w io.Writer) error {
	pairs, err := pairsFrom(r)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "%d launches, %d matched requests per host\n", len(pairs)*2, len(pairs)*2)
	fmt.Fprintln(w, "metric           Python median [min,max]  Go median [min,max]    paired median delta, %, Go wins/losses/ties")
	var all [2]totals
	var decodeSeconds [2]float64
	metrics := []struct {
		name  string
		high  bool
		value func(stats) float64
	}{
		{"display_s", false, func(s stats) float64 { return s.Display }},
		{"tok/s", true, stats.speed},
		{"to_last_text", true, stats.speedText},
		{"enter_to_sse_s", false, func(s stats) float64 { return s.ToHTTP + s.FirstHTTP }},
		{"first_http_s", false, func(s stats) float64 { return s.FirstHTTP }},
		{"first_s", false, func(s stats) float64 { return s.First }},
		{"to_http_s", false, func(s stats) float64 { return s.ToHTTP }},
		{"encode_s", false, func(s stats) float64 { return s.Encode }},
		{"wait+setup_s", false, func(s stats) float64 { return s.Wait + s.Setup }},
		{"sse_to_pty_s", false, func(s stats) float64 { return s.Display - s.ToHTTP - s.FirstHTTP }},
		{"http_s", false, func(s stats) float64 { return s.HTTP }},
		{"enter_to_end_s", false, func(s stats) float64 { return s.ToHTTP + s.HTTP }},
	}
	for _, mode := range []string{"chat", "agent"} {
		var ready, fromLaunch comparison
		fmt.Fprintln(w, "\n"+mode)
		for _, p := range pairs {
			if p.py.Trial.Mode == mode {
				ready.add(p.py.Ready, p.goHost.Ready, false)
				fromLaunch.add(p.py.Ready+p.py.Turns[0].Display, p.goHost.Ready+p.goHost.Turns[0].Display, false)
			}
		}
		ready.show(w, "ready_s")
		fromLaunch.show(w, "ready+display_s")
		for k := 0; k < 2; k++ {
			fmt.Fprintf(w, "turn %d\n", k+1)
			var group [2]totals
			c := make([]comparison, len(metrics))
			for _, p := range pairs {
				if p.py.Trial.Mode != mode {
					continue
				}
				a, b := p.py.Turns[k], p.goHost.Turns[k]
				for i, s := range []stats{a, b} {
					group[i].count(s)
					all[i].count(s)
					decodeSeconds[i] += s.Last - s.First
				}
				for i, m := range metrics {
					c[i].add(m.value(a), m.value(b), m.high)
				}
			}
			for i, m := range metrics {
				c[i].show(w, m.name)
			}
			fmt.Fprintf(w, "totals [Python Go] %+v\n", group)
		}
	}
	fmt.Fprintf(w, "all [Python Go] %+v\n", all)
	var pooled [2]float64
	for i, total := range all {
		pooled[i] = float64(total.visible-2*len(pairs)) / decodeSeconds[i]
	}
	fmt.Fprintf(w, "Pooled continuation: %.4f -> %.4f tok/s (%+.2f%%), %.4f -> %.4fs\n", pooled[0], pooled[1], 100*(pooled[1]/pooled[0]-1), decodeSeconds[0], decodeSeconds[1])
	if len(pairs) > 2 {
		fmt.Fprintln(w, "\nBy task: display_s / first_http_s / first_s / tok/s (Python -> Go medians)")
		for _, mode := range []string{"chat", "agent"} {
			for _, task := range []string{"rises", "sign"} {
				for k := range 2 {
					var display, http, ask, speed comparison
					for _, p := range pairs {
						if p.py.Trial.Mode != mode || p.py.Trial.Task != task {
							continue
						}
						s, t := p.py.Turns[k], p.goHost.Turns[k]
						display.add(s.Display, t.Display, false)
						http.add(s.FirstHTTP, t.FirstHTTP, false)
						ask.add(s.First, t.First, false)
						speed.add(s.speed(), t.speed(), true)
					}
					fmt.Fprintf(w, "%s %s turn %d", mode, task, k+1)
					for _, c := range []comparison{display, http, ask, speed} {
						fmt.Fprintf(w, "  %.4f -> %.4f", c.a.median(), c.b.median())
					}
					fmt.Fprintln(w)
				}
			}
		}
	}
	return nil
}
