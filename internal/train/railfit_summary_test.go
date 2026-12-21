package train

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"index/suffixarray"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const fitArchive = "experiments/2026-12-21-yamanote-fit/"

type fitStats struct {
	railTotals
	byOrder                                 [2]railTotals
	groups, solved, aligned, later, earlier int
	role, order, absRole, absOrder          float64
}

func fitSum(t *testing.T, rows []railPair, scores map[string]railScore, task, cond string) fitStats {
	return fitSumWhere(t, rows, scores, task, func(c string) bool { return c == cond })
}

func fitSumWhere(t *testing.T, rows []railPair, scores map[string]railScore, task string, selectCond func(string) bool) fitStats {
	var x fitStats
	for i, r := range rows {
		cond := r.Condition
		if !selectCond(cond) || task != "all" && task != r.Task {
			continue
		}
		s, ok := scores[r.id()]
		if !ok {
			t.Fatal("missing", r.id())
		}
		x.add(s)
		if r.First {
			x.byOrder[0].add(s)
		} else {
			x.byOrder[1].add(s)
		}
		if cond != "seen" && cond != "gap64" && r.Form == 2 {
			first := rows[i-1]
			if first.Scene != r.Scene || first.Form != 1 || first.Condition != cond || first.Task != r.Task {
				t.Fatal(first, r)
			}
			var a, b railTotals
			a.add(scores[first.id()])
			b.add(s)
			if !first.First || r.First || first.End != r.End {
				t.Fatal("inconsistent reversed question", first, r)
			}
			x.groups++
			role, order := (a.delta+b.delta)/2, (b.delta-a.delta)/2
			x.role += role
			x.order += order
			x.absRole += math.Abs(role)
			x.absOrder += math.Abs(order)
			if a.both+b.both == 2 {
				x.solved++
			}
			if a.react+b.react == 2 {
				switch {
				case a.up+b.up == 2:
					x.aligned++
				case b.up == 1:
					x.later++
				case a.up == 1:
					x.earlier++
				}
			}
		}
	}
	return x
}

func (x fitStats) pct() float64 { return 50 * x.hits / float64(x.n) }
func (x fitStats) write(out *strings.Builder, arm, cond, task string) {
	order := "NA,NA"
	if x.byOrder[0].n > 0 && x.byOrder[1].n > 0 {
		order = fmt.Sprintf("%.4f,%.4f", 50*x.byOrder[0].hits/float64(x.byOrder[0].n), 50*x.byOrder[1].hits/float64(x.byOrder[1].n))
	}
	fmt.Fprintf(out, "%s,%s,%s,%d,%.1f,%.4f,%d,%d,%d,%d,%.1f,%d,%d,%d,%s,%d,%d,%d,%d,%d\n", arm, cond, task, x.n, x.hits, x.pct(), x.both, x.opposite, x.same, x.tie, x.initial, x.retained, x.react, x.up, order, x.groups, x.solved, x.aligned, x.later, x.earlier)
}

// Four questions for the same scene travel together. Sample within each
// domain to keep the four types equally represented in every replicate.
func fitContrast(rows []railPair, left, right map[string]railScore) (float64, float64, float64) {
	var byTask [4][16]float64
	var sum float64
	for j, d := range railTasks {
		for _, r := range rows {
			if r.Condition != "new64" || r.Task != d.name {
				continue
			}
			var a, b railTotals
			a.add(left[r.id()])
			b.add(right[r.id()])
			byTask[j][r.Scene-1] += a.hits - b.hits
			sum += a.hits - b.hits
		}
	}
	rng := rand.New(rand.NewPCG(42, 42))
	v := make([]float64, 10000)
	for i := range v {
		for _, d := range byTask {
			for range d {
				v[i] += d[rng.IntN(16)]
			}
		}
		v[i] *= 100.0 / 256
	}
	slices.Sort(v)
	return sum * 100 / 256, v[250], v[9749]
}

func fitCSV(t *testing.T, path string) [][]string {
	t.Helper()
	b, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	rows, e := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if e != nil {
		t.Fatal(e)
	}
	return rows[1:]
}
func fitLanguage(t *testing.T, root, arm string, out *strings.Builder) {
	fitLanguageFor(t, root, arm, out, fitTransfer())
}

func fitLanguageFor(t *testing.T, root, arm string, out *strings.Builder, probes []railPair) {
	var bits float64
	var hit, n int
	for _, x := range fitCSV(t, root+arm+"-language.csv") {
		if x[0] != arm {
			t.Fatal(x)
		}
		if x[4] != "4" {
			continue
		}
		b, e := strconv.ParseFloat(x[5], 64)
		if e != nil {
			t.Fatal(e)
		}
		h, e := strconv.Atoi(x[6])
		if e != nil {
			t.Fatal(e)
		}
		k, e := strconv.Atoi(x[7])
		if e != nil {
			t.Fatal(e)
		}
		bits += b
		hit += h
		n += k
	}
	var correct, other, opposite, stories, tri, windows int
	labels := map[string][2]string{}
	for _, r := range probes {
		labels[r.id()] = r.End
	}
	for _, x := range fitCSV(t, root+arm+"-free.csv") {
		if x[0] != arm {
			t.Fatal(x)
		}
		s := []rune(x[5])
		if x[1] == "story" {
			if len(s) != 128 {
				t.Fatal("length")
			}
			stories++
			seen := map[[3]rune]bool{}
			for j := 0; j+3 <= len(s); j++ {
				a := [3]rune(s[j : j+3])
				if seen[a] {
					tri++
				}
				seen[a] = true
				windows++
			}
			continue
		}
		pair, ok := labels[x[1]]
		i := strings.Index("AB", x[2])
		if !ok || len(s) != 32 || i < 0 {
			t.Fatal(x)
		}
		switch s[0] {
		case []rune(pair[i])[0]:
			correct++
		case []rune(pair[1-i])[0]:
			opposite++
		default:
			other++
		}
	}
	if n != 12160 || stories != 8 || correct+opposite+other != 128 {
		t.Fatal("incomplete language data")
	}
	fmt.Fprintf(out, "%s,%d,%.7f,%d,%.5f,%d,%d,%d,%d,%d\n", arm, n, bits/float64(n), hit, 100*float64(hit)/float64(n), correct, opposite, other, tri, windows)
}

// Exploratory check for training phrases entering unconstrained fiction.
// Zero bytes keep matches from straddling two synthetic examples.
func fitOverlap(t *testing.T, root, modes string) string {
	var corpus, result bytes.Buffer
	for _, r := range fitExamples() {
		for i, p := range r.Prompt {
			corpus.WriteString(p + r.End[i])
			corpus.WriteByte(0)
		}
	}
	idx := suffixarray.New(corpus.Bytes())
	w := csv.NewWriter(&result)
	if e := w.Write([]string{"arm", "seed", "prompt", "length", "match"}); e != nil {
		t.Fatal(e)
	}
	for _, a := range modes {
		for _, row := range fitCSV(t, root+string(a)+"-free.csv") {
			if row[1] != "story" {
				continue
			}
			text := []rune(row[5])
			var longest []rune
			for i := range text {
				for end := i + len(longest) + 1; end <= len(text); end++ {
					if len(idx.Lookup([]byte(string(text[i:end])), 1)) == 0 {
						break
					}
					longest = text[i:end]
				}
			}
			if e := w.Write([]string{row[0], row[3], row[4], strconv.Itoa(len(longest)), string(longest)}); e != nil {
				t.Fatal(e)
			}
		}
	}
	w.Flush()
	if e := w.Error(); e != nil {
		t.Fatal(e)
	}
	return result.String()
}

func TestRailFitSummary(t *testing.T) {
	t.Chdir("../..")
	root := fitArchive
	modes := os.Getenv("RAIL_SUMMARY")
	if modes != "" {
		root = fitRoot
	} else {
		modes = "ABCD"
	}
	rows := fitProbes()
	old := readRail(t, railArtifact+"scores.csv", len(railPairs()))
	questions := readRail(t, railArtifact+"questions.csv", len(railQuestions()))
	var result, language, delta, effect strings.Builder
	fmt.Fprintln(&effect, "arm,condition,task,groups,role_bits,order_bits,mean_abs_role_bits,mean_abs_order_bits")
	fmt.Fprintln(&result, "arm,condition,task,pairs,points,accuracy_pct,both,opposite,same,tie,initial_points,kept,react,up,earlier_answer_pct,later_answer_pct,groups,all_four,both_directions,later_bias,earlier_bias")
	fmt.Fprintln(&language, "arm,tokens,bits_per_token,correct,accuracy_pct,generated_correct,generated_opposite,generated_other,repeated_triples,triples")
	fmt.Fprintln(&delta, "left,right,accuracy_diff_pp,lower,upper")
	scores := map[string]map[string]railScore{}
	for _, name := range modes {
		arm := string(name)
		s := readRail(t, root+arm+"-scores.csv", len(rows))
		scores[arm] = s
		if arm == "A" {
			for _, r := range rows {
				if r.Condition == "gap64" && s[r.id()] != old[r.id()] || r.Condition == "ask64" && s[r.id()] != questions[r.id()] {
					t.Fatal("old scores differ", r.id())
				}
			}
		}
		fitLanguage(t, root, arm, &language)
		for _, cond := range []string{"new64", "new0", "gap64", "ask64", "seen"} {
			for _, task := range []string{"all", "所有", "移動", "時間", "因果"} {
				x := fitSum(t, rows, s, task, cond)
				x.write(&result, arm, cond, task)
				if n := float64(x.groups); n > 0 {
					fmt.Fprintf(&effect, "%s,%s,%s,%d,%.7f,%.7f,%.7f,%.7f\n", arm, cond, task, x.groups, x.role/n, x.order/n, x.absRole/n, x.absOrder/n)
				}
				if task == "all" {
					fmt.Println(arm, cond, x.pct(), "both", x.both, x.n, "all4", x.solved, x.groups, "later", x.later)
				}
			}
		}
		for _, prev := range modes {
			if prev == name {
				break
			}
			d, l, h := fitContrast(rows, s, scores[string(prev)])
			fmt.Fprintf(&delta, "%s,%c,%.6f,%.6f,%.6f\n", arm, prev, d, l, h)
		}
	}
	for file, data := range map[string]string{"summary": result.String(), "language": language.String(), "diff": delta.String(), "effect": effect.String(), "overlap": fitOverlap(t, root, modes)} {
		path := root + file + ".csv"
		if root == fitRoot {
			if e := os.WriteFile(path, []byte(data), 0644); e != nil {
				t.Fatal(e)
			}
		} else if b, e := os.ReadFile(path); e != nil || string(b) != data {
			t.Fatal("replay", file, e)
		}
	}
}
