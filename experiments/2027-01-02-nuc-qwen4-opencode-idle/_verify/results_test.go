package chat

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	q4 "github.com/ieee0824/pi-llm/internal/nucq4"
)

const idleDir = "experiments/2027-01-02-nuc-qwen4-opencode-idle"

// Offline, including when the NUC and model disk are both disconnected.
func TestIdleReport(t *testing.T) {
	dir := os.Getenv("NUC_IDLE_DATA")
	if dir == "" {
		dir = idleDir
	}
	read := func(name string, n int) []liveTrial { return records[liveTrial](t, filepath.Join(dir, name), n) }
	base := read("board", 16)
	all := append(slices.Clone(base), read("long", 3)...)
	refs := make(map[string][]controlTurn)
	d := distribution{}
	pairs := map[string][2]float64{}
	var total, requests, steps int
	for _, x := range all {
		nt := 2
		if x.Task == "sign" {
			nt = 1
		}
		requireBench(t, len(x.Turns) == nt && !x.Started.IsZero(), "turn count")
		first := x.Turns[0]
		var seq []controlTurn
		for _, y := range x.Turns {
			requests++
			total += y.Outputs
			requireBench(t, y.HTTP == 200 && y.End && y.Receipt != nil && y.First > 0 && y.Body >= y.First && y.Total >= y.Body && y.Rate > 0 && len(y.Draft) == 4, "foreground completion")
			requireBench(t, len(y.TopSHA) == 64 && len(y.InputSHA) == 64 && y.Inputs > 272 && y.Outputs > 1, "digests")
			seq = append(seq, y.controlTurn)
		}
		if old, ok := refs[x.Task]; ok {
			requireBench(t, slices.Equal(old, seq), x.Task+" changed inputs or top2")
		} else {
			refs[x.Task] = seq
		}
		requireBench(t, first.Receipt.Skipped == q4.GuidePos && first.Receipt.Reason == "guide", "public prefix")
		key := x.Task + "/" + x.Mode
		if x.Task == "sign" {
			requireBench(t, first.Warning && first.Code > 0 && (x.Mode == "stream") == (first.Code+1 < first.Total), "code visibility")
			t.Logf("%s: notice %.3f def %.3f done %.3f", key, first.Body, first.Code, first.Total)
			continue
		}
		next := x.Turns[1]
		if x.Task == "history" {
			requireBench(t, first.Inputs == 4096, "4K history")
		}
		point := first.Receipt.Points[0]
		var active float64
		for _, s := range x.Steps {
			steps++
			requireBench(t, s.Skip == point && s.Point == point+16 && s.Seconds > 0, "contiguous checkpoints")
			point = s.Point
			active += s.Seconds
			d.add(key+"/step", s.Seconds)
		}
		requireBench(t, next.Receipt.Skipped == point && next.Receipt.LCP >= point && next.Receipt.Reason == "hit" && x.Active >= active, "restored prefix")
		switch x.Mode {
		case "immediate":
			requireBench(t, len(x.Steps) == 0 && x.Stopped && x.Active == 0, "early stop")
		case "during":
			requireBench(t, len(x.Steps) == 1 && x.Stopped && x.Steps[0].Cancelled && x.Steps[0].Remaining > 0 && x.Steps[0].Remaining < x.Steps[0].Seconds, "in-flight stop")
			d.add(key+"/overlap", x.Steps[0].Remaining)
		case "off", "ready":
			on := x.Mode == "ready"
			requireBench(t, !x.Stopped && on == (len(x.Steps) > 0) && on == (x.Active > 0), "idle completion")
			k := fmt.Sprintf("%s/%d", x.Task, x.Round)
			p := pairs[k]
			if on {
				p[1] = next.Body
			} else {
				p[0] = next.Body
			}
			pairs[k] = p
		default:
			t.Fatal("mode", x.Mode)
		}
		for tag, v := range map[string]float64{"initial": first.Body, "body": next.Body, "total": next.Total, "skipped": float64(point), "tps": next.Rate, "prep": x.Active} {
			d.add(key+"/"+tag, v)
		}
	}
	requireBench(t, len(pairs) == 7, "pair count")
	for k, p := range pairs {
		requireBench(t, p[0] > p[1] && p[1] > 0, k+" next body")
		d.add(filepath.Dir(k)+"/paired-saving", p[0]-p[1])
	}
	t.Logf("HTTP: %d calls, %d predictions (EOG included), %d idle steps", requests, total, steps)
	d.show("Direct HTTP")
	for _, file := range []string{"screen", "screen-repeat"} {
		rows := records[screenTrial](t, filepath.Join(dir, file), 4)
		for _, r := range rows {
			requireBench(t, len(r.Turns) == len(refs[r.Task]), "UI turns")
			for i, x := range r.Turns {
				requireBench(t, x.controlTurn == refs[r.Task][i] && x.Marker > x.First, "UI timing or predictions")
			}
			x := r.Turns[len(r.Turns)-1]
			if r.Task == "sign" {
				requireBench(t, x.Notice > 0 && (r.Mode == "stream") == (x.Marker < x.Completed), "early code")
			}
			if r.Task == "rises" {
				requireBench(t, x.Skip == 320+16*len(r.Steps) && (r.Mode == "ready") == (len(r.Steps) > 0), "UI restore")
			}
			t.Logf("%s %s/%s notice %.3f visible %.3f done %.3f", file, r.Task, r.Mode, x.Notice, x.Marker, x.Completed)
		}
	}
}
