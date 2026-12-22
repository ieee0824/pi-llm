//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// The supplied slice includes the very last, held-out decision. Replace
// YXXX with XYXX. Both queries still end in the identical last 2p-1 inputs.
func rnSwap(c pixelCodec, seq []symbol, period int) ([]symbol, bool) {
	p := max(2, period)
	i := len(seq) - 4*p
	if i < 0 {
		return nil, false
	}
	x := slices.Clone(seq)
	for j := range p {
		x[i+j], x[i+p+j] = x[i+p+j], x[i+j]
	}
	q, _ := pgPeriod([]rune(pgText(c, x)))
	return x, q == 0 && !slices.Equal(seq, x)
}

func rnBeforeLast(m *model, c pixelCodec, x []symbol) (*pixelDecoder, []float32, []float32) {
	d := decoder(m, c)
	for _, z := range x[:len(x)-2] {
		d.push(z)
	}
	a := make([]float32, rnSize)
	l := rnPush(rnFork(d), x[len(x)-2], a, nil)
	return d, a, l[256:]
}

func TestRepNeuronSwap(t *testing.T) {
	c := codec("A", "雪の山道二人か霧雨を降る夜朝花鳥")
	for _, p := range []struct {
		a, b string
		n    int
	}{
		{"雪の山道山道山道", "山道雪の山道山道", 2},
		{"花鳥雪の山道雪の山道雪の山道雪の山道", "花鳥雪の山道雪の山道雪の山道雪の山道", 4},
	} {
		src := c.encode(p.a)
		x, ok := rnSwap(c, src, p.n)
		if ok != (p.a != p.b) || pgText(c, x) != p.b || pgText(c, src) != p.a {
			t.Fatal(p, pgText(c, x), ok)
		}
	}
}

func TestRepNeuronPatch(t *testing.T) {
	for _, arm := range rnArms(t, "NEURON_PATCH") {
		start := time.Now()
		m, c, l := pgChecked(t, arm)
		var r rnSaved
		pgJSON(rnRoot+arm+"-trace.json", &r)
		if r.Weight != l.WeightHash || r.Name != arm {
			t.Fatal("model mismatch")
		}
		inputs := rnInputs(t, c, "patch")
		tests := rnTreatments(r.Sites, 1)
		for i, v := range r.Sites[1] {
			tests = append(tests, rnCondition{fmt.Sprintf("rank%d", i+1), []int{v}})
		}
		counts := make([]rnStats, rnK)
		effects := make([]rnEffect, len(tests))
		var rows strings.Builder
		fmt.Fprintln(&rows, "source,index,period,decision,base_bits,control_bits,mask,abs_activation,control_abs,delta_bits,top_changed")
		observed, n := 0, 0
		var controlLossDelta float64
		for idx, s := range inputs {
			v := rnGenerate(m, c, s, false, nil)
			if v.end < 0 {
				continue
			}
			observed++
			x := v.generated[:rnPrefix+v.end+1]
			alt, ok := rnSwap(c, x, v.period)
			if !ok {
				continue
			}
			n++
			d, a, base := rnBeforeLast(m, c, x)
			_, b, control := rnBeforeLast(m, c, alt)
			id := x[len(x)-1][0] - 256
			if namesTop(base) != id {
				t.Fatal("actual decision", idx)
			}
			bits, other := namesLoss(base, id), namesLoss(control, id)
			controlLossDelta += other - bits
			z := x[len(x)-2]
			if z != alt[len(x)-2] {
				t.Fatal("unaligned", idx)
			}
			for j, test := range tests {
				mask := rnSuppressed(test.sites)
				if n == 1 {
					same := rnPushPatched(rnFork(d), z, nil, &mask, a)
					if !slices.Equal(same[256:], base) {
						t.Fatal("self patch", test.id)
					}
				}
				y := rnPushPatched(rnFork(d), z, nil, &mask, b)[256:]
				diff := namesLoss(y, id) - bits
				changed := qBool(namesTop(y) != id)
				e := &effects[j]
				e.n++
				e.changed += changed
				e.raised += qBool(diff > 0)
				e.sum += diff
				e.sq += diff * diff
				pair := ","
				if len(test.sites) == 1 {
					u := test.sites[0]
					hi, lo := math.Abs(float64(a[u])), math.Abs(float64(b[u]))
					score := &counts[j-4]
					score.High += hi
					score.Low += lo
					score.Diff += hi - lo
					score.Square += (hi - lo) * (hi - lo)
					score.Win += qBool(hi > lo)
					score.N++
					pair = fmt.Sprintf("%.10g,%.10g", hi, lo)
				}
				fmt.Fprintf(&rows, "%s,%d,%d,%d,%.9f,%.9f,%s,%s,%.10f,%d\n", pgDocs[idx/128], idx%128, v.period, v.end, bits, other, test.id, pair, diff, changed)
			}
		}
		if n < 2 {
			t.Fatal("too few controls")
		}
		var out strings.Builder
		fmt.Fprintln(&out, "model,mask,pass,layer,channel,prompts,observed,eligible,control_minus_base_bits,higher_response,d,activation_criterion,patch_delta_bits,less_likely,changed,patch_criterion")
		for j, test := range tests {
			site := "-1,-1,-1"
			activity := ",,"
			if len(test.sites) == 1 {
				p, l, u := rnIndex(test.sites[0])
				site = fmt.Sprintf("%d,%d,%d", p, l, u)
				v := counts[j-4]
				activity = fmt.Sprintf("%d,%.7f,%t", v.Win, v.effect(), v.passes())
			}
			e := effects[j]
			if e.n != n {
				t.Fatal("missing effect")
			}
			avg := e.sum / float64(n)
			fmt.Fprintf(&out, "%s,%s,%s,%d,%d,%d,%.9f,%s,%.9f,%d,%d,%t\n", arm, test.id, site, len(inputs), observed, n, controlLossDelta/float64(n), activity, avg, e.raised, e.changed, avg >= .01 && e.raised*5 >= 3*n)
		}
		mustWiki(os.WriteFile(rnRoot+arm+"-patch.csv", []byte(out.String()), 0644))
		mustWiki(os.WriteFile(rnRoot+arm+"-patch-detail.csv", []byte(rows.String()), 0644))
		fmt.Print(out.String())
		fmt.Println("finished", arm, time.Since(start).Round(time.Second))
	}
}
