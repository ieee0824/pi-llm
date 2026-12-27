//go:build qwenstudy

package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
	"strings"
)

// Use only the class costs and historical frequencies measured in the
// instrumented run. Never provide the future token to chooseProposal.
func valueOfStep(file, c string, prices [3]costs) (v [4]float64) {
	var t float64
	n := 0
	for _, line := range strings.Split(string(read(file)), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || f[0] != c {
			continue
		}
		i := slices.Index([]string{"1-64", "65-128", "129+"}, f[1])
		if i < 0 {
			continue
		}
		a := integers(f[4:7])
		steps := a[0] + a[1] + 2*a[2]
		elapsed := prices[i].s*float64(a[0]) + prices[i].m*float64(a[1]) + prices[i].p*float64(a[2])
		if steps <= 0 {
			panic("bad counts")
		}
		v[i] = elapsed / float64(steps)
		n += steps
		t += elapsed
	}
	if n == 0 {
		panic("empty prices")
	}
	v[3] = t / float64(n)
	return
}

func runValue(phase, path string, calib bool) {
	net := unpackDraft()
	fixed := read(trained + "gate-6144.bin")
	hot := map[int]bool{}
	for _, id := range decodeTokens(fixed[:4*6144]) {
		hot[id] = true
	}
	if len(hot) != 6144 {
		panic("hot rows")
	}
	weights, blob := read(trained+"route.bin"), read("build/qwen/boot/model.sfm")
	set := retrieveFixed(phase)
	if calib {
		fmt.Println("opt\tfrom_pct\tcandidates\texpected_pct\tmatched_pct")
	} else {
		fmt.Println("opt\tstrategy\texcept\tsteps\tproposed\thits\tmisses\tcold\test_ms\tproxy_tok_s\tvs_price_save_pct")
	}
	for _, c := range []string{"A", "D"} {
		price := readCosts(path, c)
		value := valueOfStep(path, c, price)
		var predictions probabilityBins
		type observation struct {
			result
			cold int
		}
		strategies := []string{"current", "price", "value", "local", "hot"}
		totals := make([][]observation, len(strategies))
		for _, s := range set {
			if !strings.HasSuffix(s.Kind, "-"+c) {
				continue
			}
			rows := events(s, &net, blob, weights)
			prompt := s.IDs[:len(s.IDs)-s.Tail]
			for i, x := range rows {
				// All legal starts, including those which a preceding hit may skip.
				p, ok := chooseProposal(x, candidateSetting{cut: 1e-10}, price[min(i/64, 2)])
				if ok {
					predictions.add(p.logit, i+1 < len(rows) && p.id == x.expect)
				}
			}
			for z, key := range strategies {
				r := observation{}
				r.n = len(rows)
				for i := 0; i < len(rows); i++ {
					x := rows[i]
					bucket := min(i/64, 2)
					cp := price[bucket]
					cfg := candidateSetting{}
					switch key {
					case "current":
						cfg.cut = .5
					case "local":
						cfg.cut = (cp.m - cp.s) / (cp.m - cp.p + value[bucket])
					case "value":
						cfg.cut = (cp.m - cp.s) / (cp.m - cp.p + value[3])
					}
					p, ok := chooseProposal(x, cfg, cp)
					cold := ok && !hot[p.id] && !slices.Contains(prompt, p.id) && !slices.Contains(x.prefix, p.id)
					if key == "hot" && cold && p.logit <= 0 {
						ok = false
					}
					if !ok {
						r.ms += cp.s
						continue
					}
					if cold {
						r.cold++
					}
					r.tries++
					if i+1 < len(rows) && p.id == x.expect {
						r.hits++
						r.ms += cp.p
						i++
					} else {
						r.ms += cp.m
					}
				}
				totals[z] = append(totals[z], r)
			}
		}
		if calib {
			predictions.print(c)
			continue
		}
		for omit := 0; omit <= len(totals[0]); omit++ {
			var ref float64
			for i, x := range totals[1] {
				if i+1 != omit {
					ref += x.ms
				}
			}
			for z, rows := range totals {
				var g observation
				for i, x := range rows {
					if i+1 != omit {
						g.add(x.result)
						g.cold += x.cold
					}
				}
				fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.6f\t%.5f\n", c, strategies[z], omit, g.n, g.tries, g.hits, g.tries-g.hits, g.cold, g.ms, 1000*float64(g.n)/g.ms, 100*(ref-g.ms)/ref)
			}
		}
	}
}

type probabilityBins [10]struct {
	n, hit int
	prob   float64
}

func (b *probabilityBins) add(score float32, ok bool) {
	p := 1 / (1 + math.Exp(-float64(score)))
	i := min(9, int(10*p))
	b[i].n++
	b[i].prob += p
	if ok {
		b[i].hit++
	}
}
func (b probabilityBins) print(c string) {
	for i, g := range b {
		if g.n > 0 {
			fmt.Printf("%s\t%d\t%d\t%.4f\t%.4f\n", c, i*10, g.n, g.prob*100/float64(g.n), float64(g.hit)*100/float64(g.n))
		}
	}
}
func decodeTokens(b []byte) []int {
	out := make([]int, len(b)/4)
	for i := range out {
		out[i] = int(binary.LittleEndian.Uint32(b[4*i:]))
	}
	return out
}
