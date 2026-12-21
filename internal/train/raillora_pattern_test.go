package train

import (
	"crypto/sha256"
	"encoding/csv"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

var qPatternSets = []string{"A", "B", "C", "D", "E", "F"}

const qPatternArchive = "experiments/2026-12-21-yamanote-lora-patterns/"

func qPatternPrompt(r qGroup, clause string, row int) string {
	verb := "渡した"
	if r.Set == "B" || r.Set == "D" || r.Set == "E" {
		verb = "手渡した"
	}
	cue := []string{"渡した", "受け取った"}[row%2]
	suffix := "のは"
	switch r.Set {
	case "C", "D", "E":
		if r.Set == "E" && row%2 == 0 {
			cue = "手渡した"
		}
		cue = r.Item + "を" + cue
		suffix = "人は"
	case "F":
		suffix = "者は"
	}
	return clause + r.Item + "を" + verb + "。" + cue + suffix
}

// Only the linguistic form changes. Each scene appears twice in the
// original order. One exposure uses A, the other B or C, never D/E/F.
func qPatternStream(seed int) []qGroup {
	stream := qSchedule(false, seed)
	index := map[qGroup]int{}
	rng := rand.New(rand.NewPCG(uint64(seed), 202612212))
	pairs, items := rng.Perm(100), rng.Perm(8)
	for i, r := range qData("train") {
		index[r] = pairs[i/16]*16 + items[i/2%8]*2 + i%2
	}
	for i, r := range stream {
		j := index[r]
		person, item, order := j/16, j/2%8, j%2
		variant := (person + item + order) % 2
		epoch := (person/2 + item/2 + order) % 2
		stream[i].Set = "A"
		if i/1600 == epoch {
			stream[i].Set = []string{"B", "C"}[variant]
		}
	}
	return stream
}

func TestQLoRAPatternSplit(t *testing.T) {
	t.Chdir("../..")
	var c pixelCodec
	if os.Getenv("QL_PATTERN_CHECK") == "1" {
		_, source, e := loadPixel(loopRoot + "W2-42-2048")
		if e != nil {
			t.Fatal(e)
		}
		c = source
	}
	known := map[qPair]bool{}
	for _, set := range []string{"train", "dev", "main"} {
		for _, g := range qData(set) {
			known[g.Names] = true
			known[qPair{g.Names[1], g.Names[0]}] = true
		}
	}
	check := func(s string) {
		if c.ids == nil {
			return
		}
		for _, r := range s {
			if _, ok := c.ids[r]; !ok {
				t.Fatal("outside vocabulary", r, s)
			}
		}
	}
	for _, seed := range qSeeds {
		original := qSchedule(false, seed)
		stream := qPatternStream(seed)
		var tokens, normal int
		prompts := map[string]bool{}
		count := map[string]int{}
		byPair := map[qPair][3]int{}
		hash := sha256.New()
		for i, g := range stream {
			old := original[i]
			same := g
			same.Set = "train"
			if same != old || !slices.Contains(qPatternSets[:3], g.Set) {
				t.Fatal("schedule", i)
			}
			count[g.Set]++
			count[fmt.Sprintf("%d-%s", i/1600, g.Set)]++
			count[g.Item+g.Set]++
			count[fmt.Sprint(g.Reverse, g.Set)]++
			z := byPair[g.Names]
			z[slices.Index(qPatternSets, g.Set)]++
			byPair[g.Names] = z
			for j := range 4 {
				p := g.prompt(j)
				check(p)
				if prompts[p] || g.answer(j) != old.answer(j) || (g.Set == "A") != (p == old.prompt(j)) {
					t.Fatal(i, p)
				}
				prompts[p] = true
				tokens += utf8.RuneCountInString(p)
				normal += utf8.RuneCountInString(old.prompt(j))
				fmt.Fprintf(hash, "%s\t%s\n", p, g.answer(j))
			}
		}
		for _, g := range qData("train") {
			for j := range 4 {
				if !prompts[g.prompt(j)] {
					t.Fatal("missing original")
				}
			}
		}
		if tokens != 214400 || normal != 204800 || len(prompts) != 12800 || len(byPair) != 100 {
			t.Fatal(seed, normal, tokens, len(prompts))
		}
		for _, z := range byPair {
			if z != [3]int{16, 8, 8} {
				t.Fatal(z)
			}
		}
		for _, form := range qPatternSets[:3] {
			n := 800
			if form == "A" {
				n *= 2
			}
			for _, item := range qItems {
				if count[string(item)+form] != n/8 {
					t.Fatal(count)
				}
			}
			for i := range 2 {
				if count[fmt.Sprintf("%d-%s", i, form)] != n/2 || count[fmt.Sprint(i == 1, form)] != n/2 {
					t.Fatal(count)
				}
			}
		}
		t.Logf("seed %d, %d prompts, %d tokens, stream sha256 %x", seed, len(prompts), tokens, hash.Sum(nil))
	}
	unique := map[string]bool{}
	for _, set := range qPatternSets {
		d := qData(set)
		if len(d) != 80 {
			t.Fatal(set)
		}
		for _, g := range d {
			if known[g.Names] {
				t.Fatal("not held out", g)
			}
			for j := range 4 {
				p := g.prompt(j)
				check(p)
				if unique[p] != (set == "E" && j%2 == 1) {
					t.Fatal("unexpected overlap", p)
				}
				unique[p] = true
				old := g
				if set == "E" {
					old.Set = "phrase"
				} else {
					old.Set = "train"
				}
				if (set == "E" || set == "A") && old.prompt(j) != p {
					t.Fatal("wrong baseline")
				}
			}
		}
	}
	if len(unique) != 1760 {
		t.Fatal(len(unique))
	}
	t.Log("distinct evaluation prompts", len(unique))
}

// Assess only the independent reserve here. Avoid scoring the new arm on
// any of the original 50 test pairs, even during development.
func TestQLoRAPatternEval(t *testing.T) {
	list := os.Getenv("QL_PATTERN_EVAL")
	if list == "" {
		t.Skip("QL_PATTERN_EVAL=QV-42,Varied-42,...")
	}
	t.Chdir("../..")
	base, orig, err := loadPixel(loopRoot + "W2-42-2048")
	mustWiki(err)
	for _, id := range strings.Split(list, ",") {
		plan, _, _ := strings.Cut(id, "-")
		if !slices.Contains([]string{"QV", "Varied", "QVWide"}, plan) {
			t.Fatal(id)
		}
		m, c, e := loadPixel(qRoot + id + "-3200")
		mustWiki(e)
		if m.count() != 999492 || c.Loop != "W2" || c.QueryLoRA != queryValue || c.Alphabet != orig.Alphabet {
			t.Fatal(id)
		}
		growthFrozen(t, base, m)
		var b strings.Builder
		w := csv.NewWriter(&b)
		mustWiki(w.Write(strings.Split("id,row,answer,other,argmax,rank,other_rank,answer_bits,margin_bits", ",")))
		for _, set := range qPatternSets {
			var correct int
			for _, g := range qData(set) {
				for j := range 4 {
					d := decoder(m, c)
					var h vec
					for _, v := range c.encode(g.prompt(j)) {
						h = d.push(v)
					}
					z := c.logits(m, &tape{eval: true}, h, absent, 0)
					top := slices.Index(z.x, slices.Max(z.x))
					want, other := g.answer(j), g.answer(j^1)
					goal, alt := qSingle(c, want)[0], qSingle(c, other)[0]
					rank := func(k int) int {
						n := 1
						for i, v := range z.x {
							if v > z.x[k] || v == z.x[k] && i < k {
								n++
							}
						}
						return n
					}
					loss, hit := crossEntropy(z, goal)
					correct += qBool(hit)
					margin := float64(z.x[goal]-z.x[alt]) / math.Ln2
					mustWiki(w.Write([]string{g.id(), fmt.Sprint(j), want, other, qToken(c, top), fmt.Sprint(rank(goal)), fmt.Sprint(rank(alt)), fmt.Sprint(loss / math.Ln2), fmt.Sprint(margin)}))
				}
			}
			fmt.Println(id, set, correct)
		}
		w.Flush()
		mustWiki(w.Error())
		path := qRoot + id + "-patterns.csv"
		mustWiki(os.WriteFile(path, []byte(b.String()), 0644))
		qRead(t, path, qPatternSets)
	}
}

func (s qStats) patternPass() bool {
	return s.n == 320 && s.correct >= 224 && s.topFour >= 40 && min(s.order[0], s.order[1], s.role[0], s.role[1], s.pos[0], s.pos[1]) >= 96
}

func TestQLoRAPatternSummary(t *testing.T) {
	t.Chdir("../..")
	root := qPatternArchive
	if os.Getenv("QL_PATTERN_SUMMARY") == "build" {
		root = qRoot
	}
	var detail, summary, diff strings.Builder
	fmt.Fprintln(&detail, "arm,form,correct,all4,choice,choice_all4,ask_giver,ask_recipient,earlier,later,giver_first,recipient_first,pass,named,same_choice,non_tied_cue_pairs")
	fmt.Fprintln(&summary, "plan,form,correct,top_pct,min_pct,max_pct,all4,all4_pct,choice_pct,choice_all4_pct,ask_giver_pct,ask_recipient_pct,passes,named_pct,same_choice_pct")
	fmt.Fprintln(&diff, "form,top_delta_pp,all4_delta_pp,runs_both_improved,meets_gain")
	stats := map[string]map[string]qStats{}
	for _, plan := range []string{"QV", "Varied", "QVWide"} {
		for _, id := range qRuns(plan) {
			groups := qRead(t, root+id+"-patterns.csv", qPatternSets)
			stats[id] = map[string]qStats{}
			for _, set := range qPatternSets {
				s, _ := qAggregate(t, set, groups[set])
				if s.n != 320 {
					t.Fatal(set, s.n)
				}
				stats[id][set] = s
				fmt.Fprintf(&detail, "%s,%s,%d,%d,%.1f,%d,%d,%d,%d,%d,%d,%d,%t,%d,%d,%d\n", id, set, s.correct, s.topFour, s.choice, s.choiceFour, s.role[0], s.role[1], s.pos[0], s.pos[1], s.order[0], s.order[1], s.patternPass(), s.named, s.sameChoice, s.switchN)
			}
			for i, d := range groups["D"] {
				for _, j := range []int{1, 3} {
					if d[j] != groups["E"][i][j] {
						t.Fatal(id, "different scores for identical receiving question")
					}
				}
			}
		}
		for _, set := range qPatternSets {
			var n, four, both, passes, giver, recipient int
			var named, same, switches int
			var choice float64
			low, high := 320, 0
			for _, id := range qRuns(plan) {
				s := stats[id][set]
				n += s.correct
				four += s.topFour
				giver += s.role[0]
				recipient += s.role[1]
				choice += s.choice
				both += s.choiceFour
				low = min(low, s.correct)
				high = max(high, s.correct)
				passes += qBool(s.patternPass())
				named += s.named
				same += s.sameChoice
				switches += s.switchN
			}
			if switches == 0 {
				t.Fatal("no decision", plan, set)
			}
			fmt.Fprintf(&summary, "%s,%s,%d,%.6f,%.6f,%.6f,%d,%.6f,%.6f,%.6f,%.6f,%.6f,%d,%.6f,%.6f\n", plan, set, n, qPct(n, 960), qPct(low, 320), qPct(high, 320), four, qPct(four, 240), choice*100/960, qPct(both, 240), qPct(giver, 480), qPct(recipient, 480), passes, qPct(named, 960), qPct(same, switches))
		}
	}
	for _, set := range qPatternSets {
		var d, f, up int
		for i, id := range qRuns("Varied") {
			l, r := stats[id][set], stats[qRuns("QV")[i]][set]
			d += l.correct - r.correct
			f += l.topFour - r.topFour
			up += qBool(l.correct > r.correct && l.topFour > r.topFour)
		}
		fmt.Fprintf(&diff, "%s,%.6f,%.6f,%d,%t\n", set, qPct(d, 960), qPct(f, 240), up, d >= 96 && f >= 24 && up >= 2)
	}
	fmt.Print(summary.String(), diff.String())
	for name, table := range map[string]*strings.Builder{"pattern-summary": &summary, "pattern-detail": &detail, "pattern-diff": &diff} {
		path := root + name + ".csv"
		if root == qRoot {
			mustWiki(os.WriteFile(path, []byte(table.String()), 0644))
		} else if raw, e := os.ReadFile(path); e != nil || string(raw) != table.String() {
			t.Fatal("replay failed", path, e)
		}
	}
}
