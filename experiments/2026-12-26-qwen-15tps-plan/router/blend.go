//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
	"strings"
)

// Map every auxiliary mass into the main classifier, including the
// unknown bucket. The two frequency lists need not match.
func correspondence(dst, src []int) ([]int, int) {
	if len(dst) != len(src) || len(dst) < 2 {
		panic("bad draft map")
	}
	last := len(dst) - 1
	where := map[int]int{}
	for i, id := range dst[:last] {
		if _, ok := where[id]; ok {
			panic("duplicate primary ID")
		}
		where[id] = i
	}
	order := make([]int, len(src))
	order[last] = last
	overlap := 0
	unique := map[int]bool{}
	for i, id := range src[:last] {
		if unique[id] {
			panic("duplicate auxiliary ID")
		}
		unique[id] = true
		to, ok := where[id]
		if ok {
			overlap++
		} else {
			to = last
		}
		order[i] = to
	}
	return order, overlap
}

func secondary(s sample, small *draftModel, blob []byte, index []int) []float32 {
	var data draftData
	data.add(blob, []sample{s})
	n := len(data.y)
	raw := make([]float32, n*outD)
	mapped := make([]float32, len(raw))
	if n > 0 {
		reluNet(small, data.x, make([]float32, n*(len(small.W)/inD)), raw, n)
	}
	for t := range n {
		a, b := raw[t*outD:][:outD], mapped[t*outD:][:outD]
		soft(a)
		for i, v := range a {
			b[index[i]] += v
		}
	}
	return mapped
}

func mixIf(main, aux []float32, cut, amount int) bool {
	if cut == 0 || (cut != 100 && slices.Max(main[:len(main)-1]) >= float32(cut)/100) {
		return false
	}
	w := float32(amount) / 100
	for i, x := range main {
		main[i] = (1-w)*x + w*aux[i]
	}
	return true
}

type mixCase struct {
	cut, amount int
	choice      candidateSetting
}

func (m mixCase) kind() string {
	if m.cut == 0 {
		return "base"
	}
	if m.cut == 100 {
		return "always"
	}
	return "conditional"
}
func (m mixCase) key() string { return fmt.Sprintf("mix-%d-%d-%s", m.cut, m.amount, m.choice.name) }
func blendCost(rows []placed, prices [3]costs, choice candidateSetting, used []bool) int {
	if len(rows) != len(used) {
		panic("auxiliary rows")
	}
	calls := 0
	for i := 0; i < len(rows); i++ {
		if !rows[i].legal {
			continue
		}
		if used[i] {
			calls++
		}
		guess, ok := chooseProposal(rows[i], choice, prices[min(2, i/64)])
		if ok && i+1 < len(rows) && guess.id == rows[i].expect {
			i++
		}
	}
	return calls
}

func runBlend(phase, path string, selection []string) {
	fixed := retrieveFixed(phase)
	selected := discountSelection(phase, selection)
	net := unpackDraft()
	small := decodeDraft("draft.bin", 256)
	index, overlap := correspondence(net.Out, small.Out)
	prices := readCosts(path, "D")
	weights, blob := read(trained+"route.bin"), read("build/qwen/boot/model.sfm")
	var samples []sample
	var auxiliary [][]float32
	for _, s := range fixed {
		if !strings.HasSuffix(s.Kind, "-D") {
			continue
		}
		samples = append(samples, s)
		auxiliary = append(auxiliary, secondary(s, &small, blob, index))
	}
	totals := map[string]discountRun{}
	best := map[string]string{}
	var all []mixCase
	for _, cut := range []int{0, 25, 50, 75, 100} {
		for _, w := range []int{0, 25, 50, 75, 100} {
			if (cut == 0) != (w == 0) {
				continue
			}
			var group []mixCase
			for _, opt := range []candidateSetting{{name: "current", cut: .50}, {name: "middle", cut: .35}, {name: "price"}} {
				x := mixCase{cut, w, opt}
				if phase == "dev" || cut == 0 || selected[x.key()] {
					group = append(group, x)
				}
			}
			if len(group) == 0 {
				continue
			}
			for j, s := range samples {
				aux := auxiliary[j]
				used := make([]bool, len(aux)/outD)
				raw := routeRows(&net, nil, blob, s, 3, func(t int, probs []float32) {
					used[t] = mixIf(probs, aux[t*outD:][:outD], cut, w)
				})
				rows := positions(s, raw, weights)
				for _, x := range group {
					r := totals[x.key()]
					y := assess(rows, prices, x.choice)
					r.add(y)
					calls := blendCost(rows, prices, x.choice, used)
					r.checks += calls
					paid := y.ms + .5*float64(calls)
					r.msPaid += paid
					r.individual = append(r.individual, paid)
					totals[x.key()] = r
				}
			}
			for _, x := range group {
				k, method := x.key(), x.kind()
				if phase == "dev" && cut != 0 && (best[method] == "" || totals[k].msPaid < totals[best[method]].msPaid) {
					best[method] = k
				}
			}
			all = append(all, group...)
		}
	}
	if phase == "check1" && len(all) != 5 {
		panic("bad mix selection")
	}
	fmt.Println("opt\tkey\tmethod\tcut\taux_pct\tchoice\tshared\tsteps\tchecks\tproposals\thits\tms_paid\tms_free\tsaving_pct\tfree_pct\tworst_omit_pct\tproxy_tok_s\tselected")
	left, right := totals["mix-0-0-current"], totals["mix-0-0-price"]
	base := min(left.msPaid, right.msPaid)
	for _, x := range all {
		k := x.key()
		r := totals[k]
		worst := math.Inf(1)
		for i, ms := range r.individual {
			den := min(left.msPaid-left.individual[i], right.msPaid-right.individual[i])
			worst = min(worst, 100*(1-(r.msPaid-ms)/den))
		}
		fmt.Printf("D\t%s\t%s\t%d\t%d\t%s\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.5f\t%.5f\t%.5f\t%.5f\t%t\n", k, x.kind(), x.cut, x.amount, x.choice.name, overlap, r.n, r.checks, r.tries, r.hits, r.msPaid, r.ms, 100*(1-r.msPaid/base), 100*(1-r.ms/base), worst, 1000*float64(r.n)/r.msPaid, best[x.kind()] == k || selected[k])
	}
}
