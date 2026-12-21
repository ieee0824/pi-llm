package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

var namesPlans = []string{"Base", "QVWide", "Full", "Long"}

type namesStats struct {
	n, first, teacher, full, exact, four, choice, choiceFour, ties int
	hasStop, opposite, hybrid, familiar, repeat                    int
	order, role, position                                          [2]int
	goldMass, otherMass                                            float64
	choiceAndExact                                                 int
}

func namesKnown() map[string]bool {
	out := map[string]bool{}
	for i := range 12 {
		for j := range 8 {
			out[namesGrid(i, j)] = true
		}
	}
	return out
}

func (s *namesStats) add(r qGroup, p [4]namesRow, known map[string]bool) {
	exact, wins := 0, 0
	for j, z := range p {
		a, b := r.answer(j), r.answer(j^1)
		x, y := []rune(a), []rune(b)
		ok := qBool(z.out == a+namesStop)
		exact += ok
		win := qBool(z.margin() > 0)
		wins += win
		s.choiceAndExact += win * ok
		// Candidates have the same length and are distinct. Sum their
		// unnormalised prefix probabilities, even for a shared first token.
		s.goldMass += math.Exp2(-z.gold[0] - z.gold[1])
		s.otherMass += math.Exp2(-z.alt[0] - z.alt[1])
		s.n++
		s.first += qBool(strings.HasPrefix(z.out, string(x[0])))
		s.full += qBool(strings.HasPrefix(z.out, a))
		s.ties += qBool(z.margin() == 0)
		s.opposite += qBool(z.out == b+namesStop)
		s.hasStop += qBool(strings.HasSuffix(z.out, namesStop))
		if len(x) == 2 {
			s.teacher += qBool(z.second == string(x[1]))
			if x[0] != y[0] && x[1] != y[1] {
				s.hybrid += qBool(z.out == string(x[0])+string(y[1])+namesStop || z.out == string(y[0])+string(x[1])+namesStop)
			}
			s.familiar += qBool(strings.HasSuffix(z.out, namesStop) && known[strings.TrimSuffix(z.out, namesStop)])
		}
		if j%2 == 0 {
			s.repeat += qBool(z.out == p[j+1].out)
		}
		reverse := qBool(r.Reverse)
		s.order[reverse] += ok
		s.role[j%2] += ok
		s.position[j%2^reverse] += ok
	}
	s.exact += exact
	s.four += qBool(exact == 4)
	s.choice += wins
	s.choiceFour += qBool(wins == 4)
}

func (s namesStats) pass() bool {
	sub := min(s.role[0], s.role[1], s.position[0], s.position[1], s.order[0], s.order[1])
	return s.n > 0 && 10*s.exact >= 7*s.n && 8*s.four >= s.n && 10*sub >= 3*s.n
}

func namesRead(t *testing.T, root, key, part string, data namesSet) map[string][][4]namesRow {
	t.Helper()
	rows := fitCSV(t, root+key+"-"+part+"-scores.csv")
	scores := map[string][][4]namesRow{}
	for _, kind := range namesKinds {
		for _, g := range data.groups(part, kind) {
			if len(rows) < 4 {
				t.Fatal("missing score", key, g)
			}
			var group [4]namesRow
			for i := range group {
				group[i] = namesReadRow(t, g, i, rows[i])
			}
			scores[kind] = append(scores[kind], group)
			rows = rows[4:]
		}
	}
	if len(rows) > 0 {
		t.Fatal("extra scores", key)
	}
	return scores
}

func namesCount(groups []qGroup, scores [][4]namesRow) namesStats {
	var s namesStats
	known := namesKnown()
	for i, g := range groups {
		s.add(g, scores[i], known)
	}
	return s
}

// All B/E prompts use the same characters, roles, objects and word order.
// If a rule always completes a familiar name it may keep the B answer on E.
func namesPaired(t *testing.T, key string, data namesSet, scores map[string][][4]namesRow) string {
	t.Helper()
	var n, bOnly, eOnly, both, same, reused int
	b, e := data.groups("test", "B"), data.groups("test", "E")
	for i, r := range b {
		w := e[i]
		if r.Item != w.Item || r.Reverse != w.Reverse {
			t.Fatal("unpaired", i)
		}
		for j := range 4 {
			p, q := scores["B"][i][j].out, scores["E"][i][j].out
			a := r.answer(j) + namesStop
			u, v := p == a, q == w.answer(j)+namesStop
			n++
			both += qBool(u && v)
			bOnly += qBool(u && !v)
			eOnly += qBool(v && !u)
			same += qBool(p == q)
			reused += qBool(q == a)
		}
	}
	return fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%d", key, n, both, bOnly, eOnly, n-both-bOnly-eOnly, same, reused)
}

// A few frequent names could hide a large coverage gap. Count each
// unordered pair only once, and report the range across the people.
func namesCoverage(t *testing.T, key, kind string, groups []qGroup, scores [][4]namesRow) string {
	t.Helper()
	pairHits := map[qPair]int{}
	perName := map[string]int{}
	perNameN := map[string]int{}
	for i, r := range groups {
		for j, z := range scores[i] {
			a := r.answer(j)
			hit := qBool(z.out == a+namesStop)
			pairHits[namesKey(r.Names)] += hit
			perName[a] += hit
			perNameN[a]++
		}
	}
	var all, none, high, n, atLeastOne int
	low := len(groups) * 4
	if len(pairHits)*4 != len(groups) {
		t.Fatal("unbalanced pairs")
	}
	for _, v := range pairHits {
		all += qBool(v == 16)
		none += qBool(v == 0)
	}
	for name, v := range perName {
		n = perNameN[name]
		if n*len(perName) != len(groups)*4 {
			t.Fatal("unbalanced people")
		}
		atLeastOne += qBool(v > 0)
		low = min(low, v)
		high = max(high, v)
	}
	return fmt.Sprintf("%s,%s,%d,%d,%d,%d,%d,%d,%d,%d", key, kind, len(pairHits), all, none, len(perName), atLeastOne, n, low, high)
}

func namesStatsLine(key, part, kind string, s namesStats) string {
	var line strings.Builder
	fmt.Fprintf(&line, "%s,%s,%s", key, part, kind)
	for _, n := range []int{s.n, s.first, s.teacher, s.full, s.exact, s.four, s.choice, s.choiceFour, s.ties, s.hasStop, s.opposite, s.hybrid, s.familiar, s.repeat, s.order[0], s.order[1], s.role[0], s.role[1], s.position[0], s.position[1]} {
		fmt.Fprintf(&line, ",%d", n)
	}
	fmt.Fprintf(&line, ",%t", s.pass())
	return line.String()
}

func (s namesStats) supportLine(key, part, kind string) string {
	d := float64(s.n)
	return fmt.Sprintf("%s,%s,%s,%d,%.9f,%.9f,%.9f,%d,%d,%d,%d,%d,%d",
		key, part, kind, s.n, s.goldMass/d, s.otherMass/d, (s.goldMass+s.otherMass)/d,
		s.choiceAndExact, s.choice-s.choiceAndExact, s.exact-s.choiceAndExact,
		s.n-s.first, s.first-s.full, s.full-s.exact)
}

func TestRailNamesDiagnostics(t *testing.T) {
	list := os.Getenv("RN_DIAG")
	if list == "" {
		t.Skip("RN_DIAG=Full-42@3072")
	}
	t.Chdir("../..")
	data := namesPairs()
	part := os.Getenv("RN_PART")
	if part == "" {
		part = "dev"
	}
	if !slices.Contains([]string{"dev", "test", "reserve"}, part) {
		t.Fatal("invalid diagnostics split")
	}
	for _, key := range strings.Split(list, ",") {
		scores := namesRead(t, namesRoot, key, part, data)
		arm, suffix, step := strings.Cut(key, "@")
		if step && part != "dev" {
			t.Fatal("intermediate steps are only scored on dev")
		}
		for _, kind := range namesKinds {
			groups := data.groups(part, kind)
			s := namesCount(groups, scores[kind])
			if step {
				matched := false
				for _, row := range fitCSV(t, namesRoot+arm+"-dev.csv") {
					if row[1] != suffix || row[2] != kind {
						continue
					}
					if row[0] != arm || qInt(row[3]) != s.n || qInt(row[4]) != s.first || qInt(row[5]) != s.teacher || qInt(row[6]) != s.full || qInt(row[7]) != s.exact || qInt(row[8]) != s.four {
						t.Fatal("dev generation mismatch", key, kind, row, s)
					}
					matched = true
				}
				if !matched {
					t.Fatal("no development trace", key)
				}
			}
			fmt.Println(namesStatsLine(key, part, kind, s))
			if kind == "A" || kind == "E" {
				var strata strings.Builder
				namesBreakdown(&strata, key, part, kind, groups, scores[kind])
				fmt.Print(strata.String())
			}
		}
	}
}

func namesMean(plan, part, kind string, stats []namesStats) string {
	var n, ok, passed int
	var rates []float64
	var values [10]int
	for _, s := range stats {
		n += s.n
		ok += s.exact
		passed += qBool(s.pass())
		rates = append(rates, 100*float64(s.exact)/float64(s.n))
		for j, v := range []int{s.first, s.teacher, s.full, 4 * s.four, s.choice, 4 * s.choiceFour, s.opposite, s.hybrid, s.familiar, 2 * s.repeat} {
			values[j] += v
		}
	}
	avg := float64(ok) * 100 / float64(n)
	var sum float64
	for _, v := range rates {
		sum += (v - avg) * (v - avg)
	}
	sd := math.Sqrt(sum / float64(max(1, len(stats)-1)))
	var line strings.Builder
	fmt.Fprintf(&line, "%s,%s,%s,%d,%d,%d,%.4f,%.4f,%.4f,%.4f", plan, part, kind, len(stats), n, ok, avg, slices.Min(rates), slices.Max(rates), sd)
	for _, v := range values {
		fmt.Fprintf(&line, ",%.4f", float64(v)*100/float64(n))
	}
	fmt.Fprintf(&line, ",%d", passed)
	return line.String()
}

func namesCheckTrace(t *testing.T, root, key string) {
	t.Helper()
	tr := fitCSV(t, root+key+"-train.csv")
	offset := namesSteps * qBool(strings.HasPrefix(key, "Long-"))
	prev := offset
	for _, r := range tr {
		step := qInt(r[1])
		n := (step - prev) * 16
		if r[0] != key || step <= prev || qInt(r[2]) != n || qInt(r[3]) != 44*(step-prev) || qFloat(r[4]) <= 0 || qInt(r[5]) > n || qInt(r[5]) < qInt(r[6]) || qInt(r[6]) < qInt(r[7]) || qInt(r[7]) < 4*qInt(r[8]) {
			t.Fatal("training", key, r)
		}
		prev = step
	}
	if prev != namesSteps+offset {
		t.Fatal("incomplete", key)
	}
	dev := fitCSV(t, root+key+"-dev.csv")
	steps := []int{512, 1024, 2048, 3072, 6144, 9216, 12288}
	if len(dev) != 5*len(steps) {
		t.Fatal("dev length", key)
	}
	for i, r := range dev {
		n := 768
		if i%5 == 0 {
			n = 320
		}
		if r[0] != key || qInt(r[1]) != steps[i/5]+offset || r[2] != namesKinds[i%5] || qInt(r[3]) != n || qInt(r[4]) > n || qInt(r[4]) < qInt(r[6]) || qInt(r[6]) < qInt(r[7]) || qInt(r[7]) < 4*qInt(r[8]) || qFloat(r[9]) <= 0 {
			t.Fatal("dev", key, r)
		}
	}
}

func TestRailNamesSummary(t *testing.T) {
	t.Chdir("../..")
	root := namesArchive
	if os.Getenv("RN_SUMMARY") == "build" {
		root = namesRoot
	}
	namesSummarize(t, root, namesPlans, []string{"seen", "test"})
}

// The two studies share question scoring; their splits and archived source
// files differ. Never include the extra prose runs in the original decision.
func namesScoreRoot(root, plan, part string) string {
	if root == namesTextRoot {
		return namesRoot
	}
	if root == namesTextArchive && part == "test" && (plan == "Full" || plan == "Long") {
		return namesArchive
	}
	return root
}

func namesSaveTable(t *testing.T, root, name, data string) {
	t.Helper()
	path := root + name + ".csv"
	if root == namesRoot || root == namesTextRoot {
		mustWiki(os.WriteFile(path, []byte(data), 0644))
	} else {
		b, e := os.ReadFile(path)
		if e != nil || string(b) != data {
			t.Fatal("summary mismatch", path, e)
		}
	}
}

func namesSummarize(t *testing.T, root string, plans, parts []string) {
	t.Helper()
	data := namesPairs()
	var summary, overview, paired, coverage, support, quality strings.Builder
	fmt.Fprintln(&quality, "arm,part,kind,stratum,n,first,full_name,exact,choice,known_name,hybrid")
	fmt.Fprintln(&support, "arm,part,kind,n,mean_gold_prefix_prob,mean_other_prefix_prob,mean_either_prefix_prob,choice_and_exact,choice_only,exact_only,wrong_first,wrong_second,wrong_stop")
	fmt.Fprintln(&summary, "arm,part,kind,n,first,second_given_first,full_name,exact,all_four,choice,choice_four,ties,period,opposite,hybrid,familiar_two,same_on_question_flip,normal,inverted,sender,recipient,earlier,later,pass")
	fmt.Fprintln(&overview, "arm,part,kind,runs,n,exact,exact_pct,min_pct,max_pct,sd_pp,first_pct,second_given_first_pct,full_name_pct,all_four_pct,choice_pct,choice_four_pct,opposite_pct,hybrid_pct,familiar_two_pct,same_on_question_flip_pct,passes")
	fmt.Fprintln(&paired, "arm,n,both,b_only,e_only,neither,same_output,e_gives_b_gold")
	fmt.Fprintln(&coverage, "arm,kind,pairs,perfect_16,zero_16,people,people_with_hit,questions_per_person,min_hits,max_hits")
	for _, plan := range plans {
		for _, part := range parts {
			stats := map[string][]namesStats{}
			for _, key := range qRuns(plan) {
				src := namesScoreRoot(root, plan, part)
				if (plan == "Full" || plan == "Long") && part == "test" {
					namesCheckTrace(t, src, key)
				}
				results := namesRead(t, src, key, part, data)
				if part == "test" {
					fmt.Fprintln(&paired, namesPaired(t, key, data, results))
				}
				for _, kind := range namesKinds {
					if part == "seen" && kind == "E" {
						continue
					}
					groups := data.groups(part, kind)
					s := namesCount(groups, results[kind])
					if kind == "A" || kind == "B" || kind == "E" {
						namesBreakdown(&quality, key, part, kind, groups, results[kind])
					}
					if mass := s.goldMass + s.otherMass; !finite(mass) || mass > float64(s.n)*(1+1e-8) {
						t.Fatal("invalid name probability", key, part, kind, mass)
					}
					fmt.Fprintln(&support, s.supportLine(key, part, kind))
					if part == "test" {
						fmt.Fprintln(&coverage, namesCoverage(t, key, kind, groups, results[kind]))
					}
					stats[kind] = append(stats[kind], s)
					fmt.Fprintln(&summary, namesStatsLine(key, part, kind, s))
				}
			}
			for _, kind := range namesKinds {
				if len(stats[kind]) != 0 {
					fmt.Fprintln(&overview, namesMean(plan, part, kind, stats[kind]))
				}
			}
		}
	}
	for name, s := range map[string]string{"summary": summary.String(), "overview": overview.String(), "paired": paired.String(), "coverage": coverage.String(), "support": support.String(), "strata": quality.String()} {
		namesSaveTable(t, root, name, s)
	}
	fmt.Print(overview.String())
}

func TestRailNamesSupport(t *testing.T) {
	r := namesPairs().groups("test", "C")[0]
	var group [4]namesRow
	// P(common first)=1/2. The continuations have conditional
	// probabilities 1/4 and 1/8. Total P(either prefix) is 3/16.
	for j, out := range []string{r.answer(0) + namesStop, "？", r.answer(2), r.answer(2) + namesStop} {
		group[j] = namesRow{out: out, gold: [2]float64{1, 2}, alt: [2]float64{1, 3}}
	}
	var s namesStats
	s.add(r, group, namesKnown())
	want := "check,test,C,4,0.125000000,0.062500000,0.187500000,1,3,0,1,1,1"
	if got := s.supportLine("check", "test", "C"); got != want {
		t.Fatalf("support %s, want %s", got, want)
	}
}

func TestRailNamesScoring(t *testing.T) {
	data := namesPairs()
	for _, k := range namesKinds {
		groups := data.groups("test", k)
		if k != "E" {
			seen := data.groups("seen", k)
			if len(seen) != len(groups) {
				t.Fatal("seen size")
			}
			counts := map[string]int{}
			for _, g := range seen {
				for _, name := range g.Names {
					counts[name]++
				}
			}
			for _, g := range groups {
				for _, name := range g.Names {
					counts[name]--
				}
			}
			for _, v := range counts {
				if v != 0 {
					t.Fatal("unbalanced seen", k)
				}
			}
		}
		for _, rule := range []string{"gold", "first-person", "unfinished", "other", "recombine"} {
			rows := make([][4]namesRow, len(groups))
			for i, r := range groups {
				for j := range 4 {
					a, b := r.answer(j), r.answer(j^1)
					out := a + namesStop
					switch rule {
					case "first-person":
						out = r.Names[(j/2)^qBool(r.Reverse)] + namesStop
					case "unfinished":
						out = a + "吉"
					case "other":
						out = b + namesStop
					case "recombine":
						if utf8.RuneCountInString(a) == 2 {
							out = string([]rune(a)[0]) + string([]rune(b)[1]) + namesStop
						}
					}
					rows[i][j] = namesRow{out: out}
				}
			}
			s := namesCount(groups, rows)
			if s.ties != s.n || s.choice != 0 || s.choiceFour != 0 {
				t.Fatal("tie")
			}
			switch rule {
			case "gold":
				if !s.pass() || s.exact != s.n || s.four*4 != s.n || s.repeat != 0 {
					t.Fatal(s)
				}
			case "first-person":
				if s.pass() || s.position[0]*2 != s.n || s.position[1] != 0 || 2*s.repeat != s.n || s.exact*2 != s.n || s.four != 0 {
					t.Fatal(s)
				}
			case "unfinished":
				if s.full != s.n || s.exact != 0 || s.hasStop != 0 || s.pass() {
					t.Fatal(s)
				}
			case "other":
				if s.opposite != s.n || s.exact != 0 || s.first != qBool(k == "C")*s.n {
					t.Fatal(k, s)
				}
			case "recombine":
				if s.first != s.n || s.hybrid != qBool(k == "B" || k == "E")*s.n || k == "E" && s.familiar != s.n {
					t.Fatal(k, s)
				}
			}
		}
	}
}
