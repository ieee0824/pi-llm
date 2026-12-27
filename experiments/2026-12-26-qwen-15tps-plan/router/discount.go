//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// A single-threaded study, never used in the target model. The last
// logit denotes all IDs outside the draft vocabulary. It has no token ID.
type discountRule struct {
	method string
	value  int
}

var draftRule discountRule

func applyDraftPenalty(rule discountRule, kind string, generated, ids []int, logits []float32) {
	if rule.method == "" || rule.method == "base" || !strings.HasSuffix(kind, "-D") || len(generated) < 4 {
		return
	}
	if len(ids) != len(logits) {
		panic("vocabulary shape")
	}
	n := len(generated)
	marks := map[int]bool{}
	for i := 3; i < n; i++ {
		if slices.Equal(generated[i-3:i], generated[n-3:]) {
			marks[generated[i]] = true
		}
	}
	if len(marks) == 0 {
		return
	}
	factor := float32(rule.value) / 100
	for i, id := range ids[:len(ids)-1] {
		if !marks[id] {
			continue
		}
		if rule.method == "subtract" {
			logits[i] -= factor
		} else if rule.method == "signed" {
			if logits[i] < 0 {
				logits[i] *= factor
			} else {
				logits[i] /= factor
			}
		} else {
			panic("unsupported rule")
		}
	}
}

type discountSetting struct {
	discountRule
	choice candidateSetting
}

func (s discountSetting) key() string {
	return fmt.Sprintf("%s-%d-%s", s.method, s.value, s.choice.name)
}
func discountMenu() []discountSetting {
	rules := []discountRule{{"base", 0}}
	for _, v := range []int{105, 110, 115, 120, 130, 150} {
		rules = append(rules, discountRule{"signed", v})
	}
	for _, v := range []int{25, 50, 100, 200, 300, 400} {
		rules = append(rules, discountRule{"subtract", v})
	}
	var menu []discountSetting
	for _, r := range rules {
		for _, p := range []candidateSetting{{name: "current", cut: .5}, {name: "middle", cut: .35}, {name: "price"}} {
			menu = append(menu, discountSetting{r, p})
		}
	}
	return menu
}

type discountRun struct {
	result
	checks     int
	msPaid     float64
	individual []float64
}

func (r *discountRun) include(rows []placed, price [3]costs, s discountSetting) {
	y := assess(rows, price, s.choice)
	r.add(y)
	paid := y.ms
	if s.method != "base" {
		for i := 0; i < len(rows); i++ {
			if !rows[i].legal {
				continue
			}
			r.checks++
			paid += .05
			guess, ok := chooseProposal(rows[i], s.choice, price[min(2, i/64)])
			if ok && i+1 < len(rows) && guess.id == rows[i].expect {
				i++
			}
		}
	}
	r.msPaid += paid
	r.individual = append(r.individual, paid)
}
func discountSelection(phase string, files []string) map[string]bool {
	out := map[string]bool{}
	if phase == "dev" && len(files) == 0 {
		return out
	}
	if phase != "check1" || len(files) != 1 {
		panic("pass discount-dev.tsv for check1")
	}
	for _, line := range strings.Split(string(read(files[0])), "\n") {
		f := strings.Fields(line)
		if len(f) > 2 && f[0] == "D" && f[len(f)-1] == "true" {
			out[f[1]] = true
		}
	}
	if len(out) != 2 {
		panic("expected two chosen candidates")
	}
	return out
}
func runDiscount(phase, path string, selection []string) {
	fixed := retrieveFixed(phase)
	selected := discountSelection(phase, selection)
	net := unpackDraft()
	weights := read(trained + "route.bin")
	blob := read("build/qwen/boot/model.sfm")
	price := readCosts(path, "D")
	totals := map[string]discountRun{}
	best := map[string]string{}
	var menu []discountSetting
	var history [][]placed
	defer func() { draftRule = discountRule{} }()
	for _, p := range discountMenu() {
		k := p.key()
		if phase == "check1" && p.method != "base" && !selected[k] {
			continue
		}
		menu = append(menu, p)
		if draftRule != p.discountRule {
			draftRule = p.discountRule
			history = nil
			for _, s := range fixed {
				if strings.HasSuffix(s.Kind, "-D") {
					history = append(history, events(s, &net, blob, weights))
				}
			}
		}
		var r discountRun
		for _, rows := range history {
			r.include(rows, price, p)
		}
		totals[k] = r
		if phase == "dev" && p.method != "base" {
			if old := best[p.method]; old == "" || totals[old].msPaid > r.msPaid {
				best[p.method] = k
			}
		}
	}
	if phase == "check1" && len(menu) != 5 {
		panic("bad selection")
	}
	fmt.Println("opt\tkey\tmethod\tx100\tchoice\tsteps\tchecks\tproposals\thits\tmarked\tmarked_hits\tms_paid\tms_free\tsaving_pct\tfree_pct\tworst_omit_pct\tproxy_tok_s\tselected")
	left, right := totals["base-0-current"], totals["base-0-price"]
	baseline := min(left.msPaid, right.msPaid)
	for _, p := range menu {
		k := p.key()
		r := totals[k]
		worst := math.Inf(1)
		for i, cost := range r.individual {
			base := min(left.msPaid-left.individual[i], right.msPaid-right.individual[i])
			worst = min(worst, 100*(1-(r.msPaid-cost)/base))
		}
		fmt.Printf("D\t%s\t%s\t%d\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.5f\t%.5f\t%.5f\t%.5f\t%t\n",
			k, p.method, p.value, p.choice.name, r.n, r.checks, r.tries, r.hits, r.flagged, r.flaghits, r.msPaid, r.ms, 100*(1-r.msPaid/baseline), 100*(1-r.ms/baseline), worst, 1000*float64(r.n)/r.msPaid, best[p.method] == k || selected[k])
	}
}
