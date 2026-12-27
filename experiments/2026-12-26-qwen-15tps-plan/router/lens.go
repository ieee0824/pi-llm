//go:build qwenstudy

package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Each possible decision is observed on the first position only.
// At decision i, prefix ends in Top[i], Runner[i] is already available,
// and the projection of the next token consumes Top[i] as its input.
type lensEvidence struct {
	id, rank   int
	score, gap float32
}

type lensRow struct {
	placed
	probe [6]lensEvidence
}

func lensRank(id int, vocab []int, score func(int) float32) lensEvidence {
	e := lensEvidence{id: id, score: score(id), rank: 1}
	unique := map[int]bool{id: true}
	for _, j := range vocab {
		if unique[j] {
			continue
		}
		unique[j] = true
		v := score(j)
		if v > e.score || v == e.score && j < id {
			e.rank++
		}
		e.gap = max(e.gap, v-e.score)
	}
	return e
}

func lensRows(m q.Model, s sample, raw []placed, first []int) []lensRow {
	if len(raw)+1 != s.Tail || len(first) != 64 {
		panic("projection alignment")
	}
	out := make([]lensRow, len(raw))
	for i, r := range raw {
		out[i].placed = r
	}
	penalty := strings.HasSuffix(s.Kind, "-D")
	seen := 0
	model := reference{m: m, layerObserver: func(layer int, residual []float32) {
		if layer == q.L {
			if !slices.Equal(norm(residual, m[q.Final]), s.Hidden) {
				panic("stale projected states")
			}
		}
		if layer < 6 || layer > 21 || layer%3 != 0 {
			return
		}
		seen++
		z := norm(residual, m[q.Final])
		for i, r := range raw {
			// A superset of all proposals. The cut varies, the maximum does not.
			best, ok := chooseProposal(r, candidateSetting{cut: .15}, costs{})
			if !ok {
				continue
			}
			x := z[(i+1)*d:][:d]
			vocab := make([]int, 0, 73)
			vocab = append(vocab, first...)
			vocab = append(vocab, r.prefix[max(0, len(r.prefix)-8):]...)
			vocab = append(vocab, s.Runner[i])
			out[i].probe[(layer-6)/3] = lensRank(best.id, vocab, func(id int) float32 {
				w := m[q.Emb][id*d:][:d]
				var v float32
				for j, a := range x {
					v += w[j] * a
				}
				if penalty && repeated(r.prefix, id) {
					if v >= 0 {
						return v / 1.2
					}
					return v * 1.2
				}
				return v
			})
		}
	}}
	_ = model.forward(s.IDs[:len(s.IDs)-1], s.Tail)
	if seen != 6 {
		panic("missing layer")
	}
	return out
}

type lensPolicy struct {
	proposal     candidateSetting
	family       string
	layer, limit int
}

func (p lensPolicy) key() string {
	return fmt.Sprintf("%s-%s-%d-%d", p.family, p.proposal.name, p.layer, p.limit)
}
func (p lensPolicy) rejects(e lensEvidence) bool {
	switch p.family {
	case "score":
		return e.score < float32(p.limit)
	case "gap":
		return e.gap > float32(p.limit)
	case "rank":
		return e.rank > p.limit
	default:
		panic("bad early stop")
	}
}
func lensMenu() []lensPolicy {
	var menu []lensPolicy
	for _, c := range []candidateSetting{{name: "current", cut: .5}, {name: "price"}, {name: "low", cut: .15}} {
		menu = append(menu, lensPolicy{c, "none", 0, 0})
		for depth := 6; depth <= 21; depth += 3 {
			menu = append(menu, lensPolicy{c, "oracle", depth, 0})
			for _, family := range []struct {
				name   string
				levels []int
			}{
				{"score", []int{-4, 0, 4, 8, 12, 16, 20, 24}},
				{"gap", []int{0, 2, 4, 6, 8, 10, 14}},
				{"rank", []int{2, 4, 8, 16}},
			} {
				for _, threshold := range family.levels {
					menu = append(menu, lensPolicy{c, family.name, depth, threshold})
				}
			}
		}
	}
	return menu
}

type lensTotal struct {
	steps, proposals, checks, stops, wrong, hits int
	ms, taxes                                    float64
}

func (x *lensTotal) add(y lensTotal) {
	x.steps += y.steps
	x.proposals += y.proposals
	x.checks += y.checks
	x.stops += y.stops
	x.wrong += y.wrong
	x.hits += y.hits
	x.ms += y.ms
	x.taxes += y.taxes
}

func lensReplay(rows []lensRow, prices [3]costs, p lensPolicy) lensTotal {
	r := lensTotal{steps: len(rows)}
	for i := 0; i < len(rows); i++ {
		x := rows[i]
		c := prices[min(i/64, 2)]
		unit, ok := chooseProposal(x.placed, p.proposal, c)
		if !ok {
			r.ms += c.s
			continue
		}
		r.proposals++
		stop := false
		if p.family != "none" && p.family != "oracle" {
			e := x.probe[(p.layer-6)/3]
			if e.id != unit.id || e.rank < 1 {
				panic("different draft ID")
			}
			r.checks++
			if p.family == "score" {
				r.taxes += .25
			} else {
				r.taxes++
			}
			stop = p.rejects(e)
		}
		// Only the oracle and post-decision accounting can see the future.
		matches := i+1 < len(rows) && unit.id == x.expect
		if p.family == "oracle" {
			stop = !matches
		}
		if stop {
			r.stops++
			if matches {
				r.wrong++
			}
			r.ms += c.s + float64(p.layer)/q.L*(c.m-c.s)
		} else if matches {
			r.ms += c.p
			r.hits++
			i++
		} else {
			r.ms += c.m
		}
	}
	r.ms += r.taxes
	return r
}

func lensChosen(phase string, files []string) map[string]bool {
	keys := map[string]bool{}
	if phase == "dev" && len(files) == 0 {
		return keys
	}
	if phase != "check1" || len(files) != 1 {
		panic("need development selection only for check1")
	}
	for _, line := range strings.Split(string(read(files[0])), "\n") {
		f := strings.Fields(line)
		if len(f) > 2 && f[0] == "D" && f[len(f)-1] == "true" {
			keys[f[1]] = true
		}
	}
	if len(keys) != 3 {
		panic("expected exactly three screen winners")
	}
	return keys
}

func runLens(phase, path string, selection []string) {
	set := retrieveFixed(phase)
	keys := lensChosen(phase, selection)
	net := unpackDraft()
	blob, weights := read("build/qwen/boot/model.sfm"), read(trained+"route.bin")
	m := model()
	fmt.Println("opt\tkey\tfamily\tproposal\tlayer\tthreshold\tsteps\tproposals\tchecks\taborts\tfalse_aborts\thits\tpaid_ms\tfree_ms\tpaid_saving_pct\tfree_saving_pct\tworst_omit_pct\tproxy_tok_s\tselected_D")
	for _, opt := range []string{"A", "D"} {
		costs := readCosts(path, opt)
		var questions [][]lensRow
		for _, s := range set {
			if strings.HasSuffix(s.Kind, "-"+opt) {
				questions = append(questions, lensRows(m, s, events(s, &net, blob, weights), net.Out[:64]))
			}
		}
		var menu []lensPolicy
		totals := map[string]lensTotal{}
		separate := map[string][]float64{}
		best := map[string]string{}
		for _, p := range lensMenu() {
			k := p.key()
			if phase != "dev" && p.family != "none" && p.family != "oracle" && !keys[k] {
				continue
			}
			var r lensTotal
			for _, rows := range questions {
				y := lensReplay(rows, costs, p)
				r.add(y)
				separate[k] = append(separate[k], y.ms)
			}
			totals[k] = r
			menu = append(menu, p)
			if phase == "dev" && opt == "D" && p.family != "none" && p.family != "oracle" {
				if old := best[p.family]; old == "" || totals[old].ms > r.ms {
					best[p.family] = k
				}
			}
		}
		if phase == "check1" && len(menu) != 24 {
			panic("unexpected selection")
		}
		const b0 = "none-current-0-0"
		const b1 = "none-price-0-0"
		ref := min(totals[b0].ms, totals[b1].ms)
		for _, p := range menu {
			k := p.key()
			t := totals[k]
			worst := math.Inf(1)
			for i, cost := range separate[k] {
				base := min(totals[b0].ms-separate[b0][i], totals[b1].ms-separate[b1][i])
				worst = min(worst, 100*(1-(t.ms-cost)/base))
			}
			fmt.Printf("%s\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.5f\t%.5f\t%.5f\t%.5f\t%t\n",
				opt, k, p.family, p.proposal.name, p.layer, p.limit, t.steps, t.proposals, t.checks, t.stops, t.wrong, t.hits, t.ms, t.ms-t.taxes, 100*(1-t.ms/ref), 100*(1-(t.ms-t.taxes)/ref), worst, 1000*float64(t.steps)/t.ms, best[p.family] == k || keys[k])
		}
	}
}
