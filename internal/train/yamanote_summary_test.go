package train

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Replay stored scores without the checkpoint or a Metal-capable host.
const railArtifact = "experiments/2026-12-21-yamanote-"

func readRail(t *testing.T, path string, n int) map[string]railScore {
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	lines, e := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if e != nil || len(lines) != n+1 || len(lines[0]) != 11 {
		t.Fatal("score table", e)
	}
	out := map[string]railScore{}
	for _, line := range lines[1:] {
		var r railScore
		if _, ok := out[line[0]]; ok {
			t.Fatal("repeated score", line[0])
		}
		for i, v := range []*float64{&r.Bits[0][0], &r.Bits[0][1], &r.Bits[1][0], &r.Bits[1][1], &r.Initial[0], &r.Initial[1]} {
			*v, e = strconv.ParseFloat(line[1+i], 64)
			if e != nil || math.IsNaN(*v) || math.IsInf(*v, 0) || (i < 4 && *v < 0) {
				t.Fatal("bad value", line)
			}
		}
		for i := range 2 {
			r.Rank[i], e = strconv.Atoi(line[7+i])
			if e != nil || r.Rank[i] < 1 || r.Rank[i] > 4095 {
				t.Fatal("rank", line)
			}
			r.Kept[i], e = strconv.ParseBool(line[9+i])
			if e != nil || r.Kept[i] && r.Rank[i] > 20 {
				t.Fatal("selection", line)
			}
		}
		out[line[0]] = r
	}
	return out
}

func railWin(margin float64) float64 {
	if margin > 0.001 {
		return 1
	}
	if margin < -0.001 {
		return 0
	}
	return 0.5
}

type railTotals struct {
	n, both, opposite, same, tie, react, up, retained int
	hits, initial, delta, absDelta                    float64
}

func (s *railTotals) add(r railScore) {
	a := r.Bits[0][1] - r.Bits[0][0]
	b := r.Bits[1][1] - r.Bits[1][0]
	x, y := railWin(a), railWin(-b)
	s.n++
	s.hits += x + y
	s.initial += railWin(r.Initial[0]) + railWin(-r.Initial[1])
	switch {
	case x == 1 && y == 1:
		s.both++
	case x == 0 && y == 0:
		s.opposite++
	case x == 0.5 || y == 0.5:
		s.tie++
	default:
		s.same++
	}
	if math.Abs(a-b) > 0.001 {
		s.react++
	}
	if a-b > 0.001 {
		s.up++
	}
	s.delta += a - b
	s.absDelta += math.Abs(a - b)
	for _, k := range r.Kept {
		if k {
			s.retained++
		}
	}
}

// Cluster at scene level. Each draw keeps the same four forms, their
// paired endings and the same resampling indices across conditions.
func railCI(scenes [16]railTotals) string {
	rng := rand.New(rand.NewPCG(42, 42))
	var values [3][]float64
	for range 10000 {
		var hits, both, shift, n float64
		for range scenes {
			s := scenes[rng.IntN(len(scenes))]
			hits += s.hits
			both += float64(s.both)
			shift += s.delta
			n += float64(s.n)
		}
		for i, v := range []float64{50 * hits / n, 100 * both / n, shift / n} {
			values[i] = append(values[i], v)
		}
	}
	var out strings.Builder
	for _, v := range values {
		slices.Sort(v)
		fmt.Fprintf(&out, ",%.6f,%.6f", v[250], v[9749])
	}
	return out.String()
}

func railSummary(t *testing.T, scores map[string]railScore) string {
	var buf strings.Builder
	fmt.Fprintln(&buf, "task,condition,pairs,points,accuracy_pct,both,opposite,same,tied_pairs,changed,correct_direction,mean_shift_bits,mean_abs_shift_bits,initial_points,kept,earlier_answer_pct,later_answer_pct,acc_lo,acc_hi,both_pct_lo,both_pct_hi,shift_lo,shift_hi")
	rows := railPairs()
	for _, d := range railTasks {
		for _, cond := range []string{"gap0", "gap16", "gap64", "gap128", "recent", "tail", "one0", "one64"} {
			var scenes [16]railTotals
			var all, early, late railTotals
			for _, r := range rows {
				if r.Task != d.name || r.Condition != cond {
					continue
				}
				s, ok := scores[r.id()]
				if !ok {
					t.Fatal("missing", r.id())
				}
				all.add(s)
				scenes[r.Scene-1].add(s)
				if r.First {
					early.add(s)
				} else {
					late.add(s)
				}
			}
			n := float64(all.n)
			order := ",NA,NA"
			if all.n == 64 {
				if early.n != 32 || late.n != 32 {
					t.Fatal("order")
				}
				order = fmt.Sprintf(",%.6f,%.6f", early.hits*50/32, late.hits*50/32)
			}
			if cond == "tail" && (all.react != 0 || all.hits != n) {
				t.Fatal("tail", all)
			}
			fmt.Fprintf(&buf, "%s,%s,%d,%.1f,%.6f,%d,%d,%d,%d,%d,%d,%.7f,%.7f,%.1f,%d%s%s\n", d.name, cond, all.n, all.hits, all.hits*50/n, all.both, all.opposite, all.same, all.tie, all.react, all.up, all.delta/n, all.absDelta/n, all.initial, all.retained, order, railCI(scenes))
		}
	}
	return buf.String()
}

func TestYamanoteSummary(t *testing.T) {
	t.Chdir("../..")
	if os.Getenv("YAMANOTE") == "summary" {
		buf := railSummary(t, readRail(t, "build/yamanote/scores.csv", len(railPairs())))
		if err := os.WriteFile("build/yamanote/summary.csv", []byte(buf), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	got := railSummary(t, readRail(t, railArtifact+"scores.csv", len(railPairs())))
	want, e := os.ReadFile(railArtifact + "summary.csv")
	if e != nil || string(want) != got {
		t.Fatal("summary mismatch", e)
	}
}

func TestYamanoteDirection(t *testing.T) {
	var s railTotals
	for _, b := range [][2][2]float64{{{1, 2}, {3, 2}}, {{2, 1}, {2, 3}}, {{1, 2}, {1, 2}}, {{2, 2}, {2, 2}}} {
		s.add(railScore{Bits: b})
	}
	if s.hits != 4 || s.both != 1 || s.opposite != 1 || s.same != 1 || s.tie != 1 || s.up != 1 || s.react != 2 || s.delta != 0 {
		t.Fatal(s)
	}
}

func TestYamanoteContinuations(t *testing.T) {
	t.Chdir("../..")
	path := railArtifact + "free.csv"
	if os.Getenv("YAMANOTE") == "summary" {
		path = "build/yamanote/free.csv"
	}
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	lines, e := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if e != nil || len(lines) != 129 || len(lines[0]) != 5 {
		t.Fatal("continuations", e)
	}
	want := map[string]railPair{}
	for _, r := range railPairs() {
		if r.Condition == "gap64" && r.Form <= 2 && r.Scene <= 4 {
			want[r.id()] = r
		}
	}
	var same, firstSame, commas int
	var counts [3][4]int
	seen := map[string]string{}
	for _, line := range lines[1:] {
		id, side, seed, s := line[0], line[1], line[2], line[3]
		r, ok := want[id]
		if !ok || side != "A" && side != "B" || seed != "42" && seed != "77" || len([]rune(s)) != 32 {
			t.Fatal(line)
		}
		i := strings.Index("AB", side)
		if seen[id+seed+side] != "" {
			t.Fatal("duplicate", line)
		}
		seen[id+seed+side] = s
		if other := seen[id+seed+string("BA"[i])]; other != "" {
			if other == s {
				same++
			}
			if []rune(other)[0] == []rune(s)[0] {
				firstSame++
			}
		}
		if strings.HasPrefix(s, "、") {
			commas++
		}
		x, y := []rune(r.End[i])[0], []rune(r.End[1-i])[0]
		sent, _, _ := strings.Cut(s, "。")
		for j, part := range []string{string([]rune(s)[0]), sent, s} {
			k := 0
			if strings.ContainsRune(part, x) {
				k++
			}
			if strings.ContainsRune(part, y) {
				k += 2
			}
			counts[j][k]++
			if j == 0 && line[4] != []string{"other", "correct", "opposite"}[k] {
				t.Fatal("label", line)
			}
		}
	}
	t.Logf("same initial %d/64, same text %d/64, leading comma %d/128, [neither,correct only,other only,both] initial/sentence/all %v", firstSame, same, commas, counts)
}

func TestYamanoteOrder(t *testing.T) {
	t.Chdir("../..")
	rows := railQuestions()
	path := railArtifact + "questions.csv"
	if os.Getenv("YAMANOTE") == "summary" {
		path = "build/yamanote/questions.csv"
	}
	scores := readRail(t, path, len(rows))
	var out strings.Builder
	fmt.Fprintln(&out, "task,condition,quartets,points,both_correct_direction,later,earlier,reversed,tie,all_four_correct")
	for _, task := range railTasks {
		for _, condition := range []string{"ask0", "ask64"} {
			var groups [5]int
			var totals railTotals
			allCorrect := 0
			for i := 0; i < len(rows); i += 2 {
				if rows[i].Task != task.name || rows[i].Condition != condition {
					continue
				}
				var q [2]railTotals
				for j := range 2 {
					s, ok := scores[rows[i+j].id()]
					if !ok {
						t.Fatal("missing", rows[i+j].id())
					}
					q[j].add(s)
					totals.add(s)
				}
				if q[0].both+q[1].both == 2 {
					allCorrect++
				}
				switch {
				case q[0].react+q[1].react < 2:
					groups[4]++
				case q[0].up == 1 && q[1].up == 1:
					groups[0]++
				case q[1].up == 1:
					groups[1]++ // second query asks for later mention
				case q[0].up == 1:
					groups[2]++
				default:
					groups[3]++
				}
			}
			if totals.n != 32 {
				t.Fatal(totals)
			}
			fmt.Fprintf(&out, "%s,%s,16,%.1f,%d,%d,%d,%d,%d,%d\n", task.name, condition, totals.hits, groups[0], groups[1], groups[2], groups[3], groups[4], allCorrect)
		}
	}
	if os.Getenv("YAMANOTE") == "summary" {
		if err := os.WriteFile("build/yamanote/order.csv", []byte(out.String()), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if want, e := os.ReadFile(railArtifact + "order.csv"); e != nil || string(want) != out.String() {
		t.Fatal("order table mismatch", e)
	}
}
