package train

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var qPlans = []string{"Base", "Small", "Second", "Both", "FFN", "QVSmall", "QV", "QVBoth", "QVWide"}
var qSets = []string{"seen", "dev", "main", "item", "phrase", "gap64"}

func qRuns(plan string) []string {
	if plan == "Base" {
		return []string{plan}
	}
	var ids []string
	for _, seed := range qSeeds {
		ids = append(ids, fmt.Sprintf("%s-%d", plan, seed))
	}
	return ids
}

func qInt(s string) int {
	n, e := strconv.Atoi(s)
	if e != nil {
		panic(e)
	}
	return n
}
func qFloat(s string) float64 {
	n, e := strconv.ParseFloat(s, 64)
	if e != nil || !finite(n) {
		panic("bad number " + s)
	}
	return n
}

type qResult struct {
	top          string
	rank, alt    int
	bits, margin float64
}

type qBundle [4]qResult

// A difference of at most .001 bit receives half a point on a single
// forced choice. A tied question never qualifies for four out of four.
func qRead(t *testing.T, path string, sets []string) map[string][]qBundle {
	t.Helper()
	rows := fitCSV(t, path)
	data := map[string][]qBundle{}
	for _, set := range sets {
		for _, r := range qData(set) {
			var g qBundle
			for j := range g {
				if len(rows) == 0 {
					t.Fatal("missing", path, r.id())
				}
				line := rows[0]
				rows = rows[1:]
				a, b := r.answer(j), r.answer(j^1)
				if len(line) != 9 || line[0] != r.id() || qInt(line[1]) != j || line[2] != a || line[3] != b {
					t.Fatal("bad label", path, r, j, line)
				}
				s := qResult{line[4], qInt(line[5]), qInt(line[6]), qFloat(line[7]), qFloat(line[8])}
				if s.bits < 0 || s.top == "" || min(s.rank, s.alt) < 1 || max(s.rank, s.alt) > 4352 || s.rank == s.alt ||
					(s.rank == 1) != (s.top == a) || (s.alt == 1) != (s.top == b) || s.margin != 0 && (s.margin > 0) != (s.rank < s.alt) {
					t.Fatal("bad rank", path, line)
				}
				g[j] = s
			}
			data[set] = append(data[set], g)
		}
	}
	if len(rows) != 0 {
		t.Fatal("extra rows", path)
	}
	return data
}

type qStats struct {
	n, correct, named, bothTop2, topFour, choiceFour, ties int
	sameTop, sameChoice, switchN, bothQuestions            int
	choice, bits                                           float64
	// Marginals are balanced within every four-question bundle,
	// apart from word order, which is crossed with every bundle.
	order, role, pos [2]int
}

func qBool(v bool) int {
	if v {
		return 1
	}
	return 0
}
func (s *qStats) add(r qGroup, g qBundle) {
	correct, win := 0, 0
	for j, row := range g {
		hit := qBool(row.top == r.answer(j))
		s.n++
		correct += hit
		s.named += qBool(row.rank == 1 || row.alt == 1)
		s.bothTop2 += qBool(max(row.rank, row.alt) == 2)
		s.bits += row.bits
		point := railWin(row.margin)
		s.choice += point
		s.ties += qBool(point == .5)
		win += qBool(point == 1)
		s.order[qBool(r.Reverse)] += hit
		s.role[j%2] += hit
		s.pos[qBool((j%2 == 1) != r.Reverse)] += hit
		if j%2 == 1 {
			prev := g[j-1]
			s.sameTop += qBool(prev.top == row.top)
			s.bothQuestions += qBool(prev.rank == 1 && row.rank == 1)
			before := railWin(prev.margin)
			if before != .5 && point != .5 {
				// The right person changes when only the cue changes.
				s.sameChoice += qBool(before != point)
				s.switchN++
			}
		}
	}
	s.correct += correct
	s.topFour += qBool(correct == 4)
	s.choiceFour += qBool(win == 4)
}
func (s qStats) pass() bool {
	return s.n == 800 && s.correct >= 560 && s.topFour >= 100 &&
		min(s.order[0], s.order[1], s.role[0], s.role[1], s.pos[0], s.pos[1]) >= 240
}

type qClusters struct {
	pairs             [50]qPair
	top, four, choice [50]float64
}

func qAggregate(t *testing.T, set string, data []qBundle) (qStats, qClusters) {
	var s qStats
	var z qClusters
	groups := qData(set)
	if len(groups) != len(data) {
		t.Fatal(set, len(data))
	}
	for i, r := range groups {
		s.add(r, data[i])
		if set != "main" {
			continue
		}
		k := i / 4 // two items, two orders, four prompts per group
		if i%4 == 0 {
			z.pairs[k] = r.Names
		}
		if z.pairs[k] != r.Names {
			t.Fatal("cluster split", i)
		}
		var one qStats
		one.add(r, data[i])
		z.top[k] += float64(one.correct) / 16
		z.four[k] += float64(one.topFour) / 4
		z.choice[k] += one.choice / 16
	}
	if s.n == 0 || s.order[0]+s.order[1] != s.correct || s.role[0]+s.role[1] != s.correct || s.pos[0]+s.pos[1] != s.correct {
		t.Fatal("wrong denominator", s)
	}
	return s, z
}

func TestQLoRAScoring(t *testing.T) {
	alphabet := codec("A", "r勇")
	if qToken(alphabet, 0x72) != "byte-72" || qToken(alphabet, 256) != "r" || qToken(alphabet, 257) != "勇" {
		t.Fatal("letter and byte tokens must stay distinguishable")
	}
	var perfect, first, constant, tied []qBundle
	for _, r := range qData("main") {
		var p, f, c, tie qBundle
		for j := range 4 {
			yes := qResult{r.answer(j), 1, 2, .1, 1}
			no := qResult{r.answer(j ^ 1), 2, 1, 1.1, -1}
			p[j] = yes
			f[j] = yes
			if !strings.HasPrefix(r.prompt(j), yes.top) {
				f[j] = no
			}
			c[j] = yes
			if yes.top != r.Names[0] {
				c[j] = no
			}
			tie[j] = yes
			tie[j].margin = .001
		}
		perfect = append(perfect, p)
		first = append(first, f)
		constant = append(constant, c)
		tied = append(tied, tie)
	}
	p, pc := qAggregate(t, "main", perfect)
	f, fc := qAggregate(t, "main", first)
	c, _ := qAggregate(t, "main", constant)
	v, _ := qAggregate(t, "main", tied)
	if !p.pass() || p.choice != 800 || p.choiceFour != 200 || p.sameChoice != 0 || p.bothQuestions != 400 || f.pass() || f.pos != [2]int{400, 0} || f.topFour != 0 || f.sameChoice != 400 || c.correct != 400 || c.topFour != 0 || c.sameTop != 400 || c.pos != [2]int{200, 200} || v.choice != 400 || v.choiceFour != 0 || v.ties != 800 || v.switchN != 0 {
		t.Fatal(p, f, c, v)
	}
	for i := range 50 {
		if pc.top[i] != 1 || fc.top[i] != .5 || fc.four[i] != 0 {
			t.Fatal("cluster", i)
		}
	}
	bad := p
	bad.order = [2]int{239, 400}
	if bad.pass() {
		t.Fatal("subgroup check")
	}
}

// Each draw samples 50 unordered pairs with replacement. Keep all
// training seeds, roles, items and word orders together within a pair.
func qCompare(t *testing.T, byArm map[string]qClusters, left, right string, out *strings.Builder) {
	lhs, rhs := qRuns(left), qRuns(right)
	var d [3][50]float64
	for i, k := range lhs {
		other := rhs[i%len(rhs)]
		a, b := byArm[k], byArm[other]
		if a.pairs != b.pairs || a.pairs[0] == (qPair{}) {
			t.Fatal("cluster mismatch", left, right)
		}
		for p := range 50 {
			scale := 100 / float64(len(lhs)*50)
			d[0][p] += (a.top[p] - b.top[p]) * scale
			d[1][p] += (a.four[p] - b.four[p]) * scale
			d[2][p] += (a.choice[p] - b.choice[p]) * scale
		}
	}
	rng := rand.New(rand.NewPCG(20261221, 53201))
	var values [3][10000]float64
	for i := range 10000 {
		for range 50 {
			p := rng.IntN(50)
			for m := range 3 {
				values[m][i] += d[m][p]
			}
		}
	}
	for i, metric := range []string{"top", "all4", "choice"} {
		var total float64
		for _, n := range d[i] {
			total += n
		}
		slices.Sort(values[i][:])
		fmt.Fprintf(out, "%s,%s,%s,50,%d,%.6f,%.6f,%.6f\n", left, right, metric, len(lhs), total, values[i][249], values[i][9749])
	}
}

type qLang struct {
	n, hit int
	bits   float64
}

func qLanguage(t *testing.T, root, id string, base [][]string) qLang {
	rows := fitCSV(t, root+id+"-language.csv")
	if len(rows) != 95*4 || len(base) != len(rows) {
		t.Fatal(id, len(rows))
	}
	var out qLang
	authors := map[string]bool{}
	for i, row := range rows {
		if len(row) != 8 || row[0] != id || !slices.Equal(row[1:5], base[i][1:5]) || qInt(row[3]) != i/4 || qInt(row[4]) != 1+i%4 || qInt(row[7]) != 128 {
			t.Fatal("window", id, row)
		}
		if row[4] != "4" {
			continue
		}
		authors[row[1]] = true
		out.n += qInt(row[7])
		out.hit += qInt(row[6])
		out.bits += qFloat(row[5])
	}
	if len(authors) != 12 || out.n != 12160 || out.hit < 0 || out.hit > out.n {
		t.Fatal("language", out, len(authors))
	}
	out.bits /= float64(out.n)
	return out
}

func qCheckTrace(t *testing.T, root, id string, dev qStats) {
	plan, _, _ := strings.Cut(id, "-")
	rows := fitCSV(t, root+id+".csv")
	if len(rows) != 33 {
		t.Fatal(id, len(rows))
	}
	prev, n := 0, 0
	for _, r := range rows {
		step := qInt(r[1])
		if len(r) != 9 || r[0] != id || step <= prev || qInt(r[2]) != (step-prev)*4*qBatchGroups(plan) || qFloat(r[3]) < 0 || qInt(r[4]) > qInt(r[2]) {
			t.Fatal(r)
		}
		prev = step
		if r[5] != "" {
			if !slices.Contains([]int{400, 800, 1600, 3200}, step) {
				t.Fatal("unknown checkpoint", r)
			}
			n++
		}
	}
	last := rows[len(rows)-1]
	if n != 4 || prev != qSteps || qInt(last[6]) != dev.correct || qInt(last[7]) != dev.topFour || math.Abs(qFloat(last[5])-dev.bits/float64(dev.n)) > 1e-6 {
		t.Fatal("training/eval mismatch", id, last, dev)
	}
}

func qPct(n, d int) float64 { return 100 * float64(n) / float64(d) }

// Exploratory diagnostics. The 50 pairs share the same 20 names. A
// high pooled score need not imply that each pair or name is handled.
func qBreakdown(t *testing.T, id string, rows []qBundle, clusters qClusters, people, pairs *strings.Builder) {
	type byName struct{ n, correct, chosen, incorrect int }
	names := make(map[string]*byName)
	for _, name := range qNames {
		names[string(name)] = new(byName)
	}
	for i, g := range qData("main") {
		for j, r := range rows[i] {
			gold := names[g.answer(j)]
			gold.n++
			gold.correct += qBool(r.rank == 1)
			if x := names[r.top]; x != nil {
				x.chosen++
				x.incorrect += qBool(r.rank != 1)
			}
		}
	}
	for _, v := range qNames {
		s := names[string(v)]
		if s.n != 40 || s.correct+s.incorrect != s.chosen {
			t.Fatal("person totals", id, v)
		}
		fmt.Fprintf(people, "%s,%c,%d,%d,%d,%d\n", id, v, s.n, s.correct, s.chosen, s.incorrect)
	}
	for i, p := range clusters.pairs {
		fmt.Fprintf(pairs, "%s,%s,%s,16,%.0f,%.0f,%.1f\n", id, p[0], p[1], 16*clusters.top[i], 4*clusters.four[i], 16*clusters.choice[i])
	}
}
func qRow(out *strings.Builder, id, set string, s qStats) {
	fmt.Fprintf(out, "%s,%s,%d,%d,%.6f,%d,%.6f,%d,%d,%.6f,%.1f,%.6f,%d,%d,%d,%d,%d,%d,%.8f", id, set, s.n, s.correct, qPct(s.correct, s.n), s.named, qPct(s.named, s.n), s.bothTop2, s.topFour, qPct(s.topFour, s.n/4), s.choice, 100*s.choice/float64(s.n), s.choiceFour, s.ties, s.sameTop, s.sameChoice, s.switchN, s.bothQuestions, s.bits/float64(s.n))
	for _, pair := range [][2]int{s.order, s.role, s.pos} {
		fmt.Fprintf(out, ",%.6f,%.6f", qPct(pair[0], s.n/2), qPct(pair[1], s.n/2))
	}
	fmt.Fprintln(out)
}

func TestQLoRASummary(t *testing.T) {
	t.Chdir("../..")
	root := qArchive
	if os.Getenv("QL_SUMMARY") == "build" {
		root = qRoot
	}
	var summary, diff, decision, language, overall, people, pairs strings.Builder
	fmt.Fprintln(&people, "arm,name,n,correct,predicted_anywhere,false_positives")
	fmt.Fprintln(&pairs, "arm,first_person,second_person,n,correct,all4,choice")
	fmt.Fprintln(&summary, "arm,set,n,correct,top_pct,named,named_pct,both_top2,all4,all4_pct,choice,choice_pct,choice_all4,ties,same_top,same_choice,non_tied_cue_pairs,both_cues,bits,giver_first_pct,recipient_first_pct,ask_giver_pct,ask_recipient_pct,earlier_pct,later_pct")
	fmt.Fprintln(&decision, "arm,correct,all4,giver_first,recipient_first,ask_giver,ask_recipient,earlier,later,pass")
	fmt.Fprintln(&diff, "left,right,metric,pairs,seeds,delta_pp,lo,hi")
	fmt.Fprintln(&language, "arm,tokens,correct,top_pct,bits,change,worse_over_0.10")
	fmt.Fprintln(&overall, "plan,seeds,top_pct,min_pct,max_pct,named_pct,all4_pct,choice_pct,choice_all4_pct,seen_pct,dev_pct,item_pct,phrase_pct,gap64_pct,delta_bits,passes,meets_goal")
	data := map[string]qClusters{}
	common := fitCSV(t, root+"Base-language.csv")
	var base qLang
	var reference int
	for _, plan := range qPlans {
		ids := qRuns(plan)
		low, high := 800, 0
		var n, named, all, fchoice, passed int
		var choice, loss float64
		totals := map[string]int{}
		for _, id := range ids {
			scores := qRead(t, root+id+"-scores.csv", qSets)
			lang := qLanguage(t, root, id, common)
			if id == "Base" {
				base = lang
			}
			loss += lang.bits - base.bits
			fmt.Fprintf(&language, "%s,%d,%d,%.6f,%.9f,%.9f,%t\n", id, lang.n, lang.hit, qPct(lang.hit, lang.n), lang.bits, lang.bits-base.bits, lang.bits-base.bits > .10)
			for _, set := range qSets {
				s, cluster := qAggregate(t, set, scores[set])
				totals[set] += s.correct
				qRow(&summary, id, set, s)
				if set == "dev" && id != "Base" {
					qCheckTrace(t, root, id, s)
				}
				if set != "main" {
					continue
				}
				data[id] = cluster
				qBreakdown(t, id, scores[set], cluster, &people, &pairs)
				if id == "Base" {
					reference = s.correct
				}
				n += s.correct
				low = min(low, s.correct)
				high = max(high, s.correct)
				named += s.named
				all += s.topFour
				choice += s.choice
				fchoice += s.choiceFour
				passed += qBool(s.pass())
				fmt.Fprintf(&decision, "%s,%d,%d,%d,%d,%d,%d,%d,%d,%t\n", id, s.correct, s.topFour, s.order[0], s.order[1], s.role[0], s.role[1], s.pos[0], s.pos[1], s.pass())
			}
		}
		nr := len(ids)
		fmt.Fprintf(&overall, "%s,%d,%.6f,%.6f,%.6f,%.6f,%.6f,%.6f,%.6f", plan, nr, qPct(n, 800*nr), qPct(low, 800), qPct(high, 800), qPct(named, 800*nr), qPct(all, 200*nr), 100*choice/float64(800*nr), qPct(fchoice, 200*nr))
		for _, set := range []string{"seen", "dev", "item", "phrase", "gap64"} {
			fmt.Fprintf(&overall, ",%.6f", qPct(totals[set], 4*len(qData(set))*nr))
		}
		fmt.Fprintf(&overall, ",%.9f,%d,%t\n", loss/float64(nr), passed, passed >= 2 && n > reference*nr)
	}
	for _, pair := range [][2]string{{"Second", "Base"}, {"Second", "Small"}, {"Second", "Both"}, {"Second", "FFN"}, {"QV", "Base"}, {"QV", "Second"}, {"QV", "Both"}, {"QV", "FFN"}, {"QV", "QVSmall"}, {"QV", "QVBoth"}, {"QVWide", "QV"}, {"QVWide", "Second"}, {"QVWide", "Base"}} {
		qCompare(t, data, pair[0], pair[1], &diff)
	}
	fmt.Print(overall.String())
	if root == qArchive {
		// A separate CPU run decoded only the prompts. Check all 20,000
		// first-token predictions against the archived Metal decisions.
		seen := map[string]bool{}
		for _, line := range fitCSV(t, root+"decoder.csv") {
			id := line[0]
			z, ok := data[id]
			if len(line) != 5 || !ok || seen[id] || qInt(line[1]) != 800 || qInt(line[4]) != 0 {
				t.Fatal("CPU audit", line)
			}
			seen[id] = true
			var n, all float64
			for i := range z.top {
				n += z.top[i] * 16
				all += z.four[i] * 4
			}
			if qInt(line[2]) != int(n) || qInt(line[3]) != int(all) {
				t.Fatal(id, "CPU/Metal totals", n, all)
			}
		}
		if len(seen) != len(data) {
			t.Fatal("incomplete CPU comparison", len(seen))
		}
	}
	for k, b := range map[string]*strings.Builder{"summary": &summary, "diff": &diff, "decision": &decision, "language": &language, "overview": &overall, "people": &people, "pairs": &pairs} {
		path := root + k + ".csv"
		if root == qRoot {
			if err := os.WriteFile(path, []byte(b.String()), 0644); err != nil {
				t.Fatal(err)
			}
		} else if v, e := os.ReadFile(path); e != nil || string(v) != b.String() {
			t.Fatal("replay failed", path, e)
		}
	}
}

func TestQLoRADiagnostics(t *testing.T) {
	list := os.Getenv("QL_DIAG")
	if list == "" {
		t.Skip("QL_DIAG=Base,Second-42,...")
	}
	t.Chdir("../..")
	var out strings.Builder
	for _, id := range strings.Split(list, ",") {
		sets := []string{"dev", "seen"}
		data := qRead(t, qRoot+id+"-dev.csv", sets)
		for _, set := range sets {
			s, _ := qAggregate(t, set, data[set])
			if set == "dev" && id != "Base" && !strings.Contains(id, "@") {
				qCheckTrace(t, qRoot, id, s)
			}
			qRow(&out, id, set, s)
		}
	}
	fmt.Print(out.String())
}

func qToken(c pixelCodec, id int) string {
	if id < 256 {
		return fmt.Sprintf("byte-%02X", id)
	}
	return string(c.letters[id-256])
}

// Run the incremental decoder on the prompt alone and compare the first
// token before rendering. A letter and a byte can render as identical ASCII.
func TestQLoRACPU(t *testing.T) {
	list := os.Getenv("QL_CPU")
	if list == "" {
		t.Skip("QL_CPU=Base,Second-42,...")
	}
	t.Chdir("../..")
	for _, id := range strings.Split(list, ",") {
		path := qRoot + id + "-3200"
		if id == "Base" {
			path = loopRoot + "W2-42-2048"
		}
		m, c, err := loadPixel(path)
		if err != nil {
			t.Fatal(err)
		}
		scores := qRead(t, qRoot+id+"-scores.csv", qSets)
		for _, set := range qSets {
			s, _ := qAggregate(t, set, scores[set])
			if id != "Base" && set == "dev" {
				qCheckTrace(t, qRoot, id, s)
			}
		}
		var correct, four, mismatch int
		for i, g := range qData("main") {
			n := 0
			for j := range 4 {
				d := decoder(m, c)
				var h vec
				for _, v := range c.encode(g.prompt(j)) {
					h = d.push(v)
				}
				x := c.logits(m, &tape{eval: true}, h, absent, 0).x
				got := qToken(c, slices.Index(x, slices.Max(x)))
				if want := scores["main"][i][j].top; got != want {
					t.Log("top mismatch", id, g.id(), j, "Metal", want, "CPU", got)
					mismatch++
				}
				n += qBool(got == g.answer(j))
			}
			correct += n
			four += qBool(n == 4)
		}
		fmt.Printf("%s,%d,%d,%d,%d\n", id, 800, correct, four, mismatch)
		if mismatch > 0 {
			t.Errorf("%s first token mismatch on %d prompts", id, mismatch)
		}
	}
}
