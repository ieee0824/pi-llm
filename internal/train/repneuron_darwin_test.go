//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const rnSize = 3200
const rnLength = 48
const rnPrefix = 16
const rnK = 8

// Channel numbers and locations in machine-readable data are zero based.
type rnMask [2][5][]int

func rnIndex(site int) (int, int, int) { return site / 1600, site / 320 % 5, site % 320 }
func rnSuppressed(sites []int) rnMask {
	var m rnMask
	for _, n := range sites {
		pass, l, j := rnIndex(n)
		m[pass][l] = append(m[pass][l], j)
	}
	return m
}

// Instrument the last live alternating sweep in each pass, right before
// Wdown. Preserve the first sweep and its cache exactly. No weight changes.
func rnPush(d *pixelDecoder, z symbol, activity []float32, mask *rnMask) []float32 {
	return rnPushPatched(d, z, activity, mask, nil)
}

func rnPushPatched(d *pixelDecoder, z symbol, activity []float32, mask *rnMask, from []float32) []float32 {
	c, m, pos := d.c, d.m, d.pos
	if c.Loop != "W2" || m.f != 320 || m.query != queryValue {
		panic("expected W2 QV width 320")
	}
	t := &tape{eval: true}
	x := c.input(m, t, z)
	for pass := range d.cache {
		cache := &d.cache[pass]
		pair := m.pool(t, [5]vec{x, x, x, x, x}, pos, pass)
		var y vec
		for turn := range 4 {
			if turn%2 == pos%2 {
				h := x
				var states [5]vec
				for l, b := range m.blocks {
					states[l] = h
					q := t.rotate(m.projectQuery(t, h, l, pass), m.h, pos)
					past := cache[turn][l%2]
					if turn < 2 {
						h = m.layer(t, b, h, q, past)
						continue
					}
					h = t.add(h, t.linear(b.out, t.attention(q, past, m.h, m.shift)))
					a := t.norm(b.ff, h)
					u := t.swiglu(t.linear(b.gate, a), t.linear(b.up, a))
					if activity != nil {
						copy(activity[(pass*5+l)*m.f:], u.x)
					}
					if mask != nil {
						for _, j := range mask[pass][l] {
							u.x[j] = 0
							if from != nil {
								u.x[j] = from[(pass*5+l)*m.f+j]
							}
						}
					}
					h = t.add(h, t.linear(b.down, u))
				}
				y = h
				if turn < 3 {
					next := m.pool(t, states, pos, pass)
					for k := range 2 {
						cache[turn][k] = append(cache[turn][k], pair[k])
					}
					pair = next
					continue
				}
			}
			for k := range 2 {
				cache[turn][k] = append(cache[turn][k], pair[k])
			}
		}
		x = y
	}
	d.pos++
	return t.linear(m.emb, t.norm(m.final, x)).x
}

// Counterfactual for exactly one prediction. The cache prefix is read-only.
// Do not share spare append capacity with the factual trajectory.
func rnFork(d *pixelDecoder) *pixelDecoder {
	x := *d
	x.cache = slices.Clone(d.cache)
	for p := range x.cache {
		for turn := range x.cache[p] {
			for k := range 2 {
				x.cache[p][turn][k] = slices.Clip(x.cache[p][turn][k])
			}
		}
	}
	return &x
}

type rnCase struct {
	original                     []symbol
	generated                    []symbol
	trace                        []float32
	end, onset, previous, period int
}

func rnBegin(m *model, c pixelCodec, s []symbol) *pixelDecoder {
	d := decoder(m, c)
	for _, z := range s[:rnPrefix-1] {
		d.push(z)
	}
	return d
}

func rnEvent(v []rune) (end, onset, previous, p int) {
	for i := 5; i < len(v); i++ {
		p, _ = pgPeriod(v[:i+1])
		if p == 0 {
			continue
		}
		start := i + 1 - max(6, 3*p)
		prev := i - max(4, 2*p)
		return i, start + p, prev, p
	}
	return -1, -1, -1, 0
}

func rnGreedy(y []float32) symbol {
	return symbol{256 + namesTop(y[256:]), -1, -1, -1}
}

func rnGenerate(m *model, c pixelCodec, s []symbol, record bool, mask *rnMask) rnCase {
	var obs rnCase
	obs.original = s
	d := rnBegin(m, c, s)
	obs.generated = slices.Clone(s[:rnPrefix])
	if record {
		obs.trace = make([]float32, rnSize*rnLength)
	}
	out := make([]rune, rnLength)
	for j := range rnLength {
		var a []float32
		if record {
			a = obs.trace[rnSize*j : rnSize*(j+1)]
		}
		logits := rnPush(d, obs.generated[rnPrefix-1+j], a, mask)
		z := rnGreedy(logits)
		obs.generated = append(obs.generated, z)
		out[j] = c.letters[z[0]-256]
	}
	obs.end, obs.onset, obs.previous, obs.period = rnEvent(out)
	if obs.end >= 0 {
		for _, delta := range []int{-1, 0} {
			if obs.generated[rnPrefix+obs.end+delta] != obs.generated[rnPrefix+obs.previous+delta] {
				panic("unmatched repeated characters")
			}
		}
	}
	return obs
}

func TestRepNeuronAlignment(t *testing.T) {
	for _, r := range []struct {
		v          string
		e, o, b, p int
	}{
		{"雨の降る夜、", -1, -1, -1, 0},
		{"。。。。。。", 5, 1, 1, 1},
		{"猫は猫は猫は猫", 5, 2, 1, 2},
		{"以下の町の町の町の", 7, 4, 3, 2},
		{"その後、その後、その後、", 11, 4, 3, 4},
	} {
		i, j, k, p := rnEvent([]rune(r.v))
		if i != r.e || j != r.o || k != r.b || p != r.p {
			t.Fatal(r.v, i, j, k, p)
		}
	}
	if os.Getenv("NEURON_ALIGN") != "1" {
		return
	}
	t.Chdir("../..")
	m, c, l := pgChecked(t, "PruneGrow-42")
	for _, p := range pgPrompts[:2] {
		seq := c.encode(p)
		a, b := decoder(m, c), decoder(m, c)
		z := seq[0]
		var hits int
		for i := range 65 {
			if i < len(seq) {
				z = seq[i]
			}
			target := namesLogits(a, z)
			mask := rnSuppressed([]int{0, 860, 1782, 3199})
			one := rnPush(rnFork(b), z, nil, &mask)
			if !slices.Equal(one, target) {
				hits++
			}
			act := make([]float32, rnSize)
			y := rnPush(b, z, act, nil)
			if !slices.Equal(y, target) {
				t.Fatal("unmodified logits", p, i)
			}
			for row := range slices.Chunk(act, 320) {
				if slices.Max(row) == 0 && slices.Min(row) == 0 {
					t.Fatal("missing layer", i)
				}
			}
			z = rnGreedy(target)
		}
		if hits == 0 {
			t.Fatal("inactive intervention")
		}
		fmt.Printf("matched 65 positions x 4352 logits, four-site intervention changed %d positions\n", hits)
	}
	if pgHash(t, pgRoot+l.Name+".safetensors") != l.WeightHash {
		t.Fatal("changed checkpoint")
	}
}

func rnInputs(t *testing.T, c pixelCodec, split string) [][]symbol {
	checksum := map[string]string{
		"find":    "0ae1ed0c9afd51bf0912c2b76688ea5bcdc1d0de851058d735a7e6120af78b33",
		"confirm": "7462fdb36ae380b87d417734d351c8d56096086cf7127cbd6c1e56027d35eb29",
		"patch":   "2b523957f3eb6632f1265460504bc5b97476ba215234b78083fab28b247c51bb",
	}
	path := rnRoot + split + ".jsonl"
	if pgHash(t, path) != checksum[split] {
		t.Fatal("wrong inference split")
	}
	var seq [][]symbol
	rnRead(path, func(x namesExcerpt) {
		s := c.encode(x.Text)
		if len(s) != 65 {
			t.Fatal("prefix")
		}
		seq = append(seq, s)
	})
	if len(seq) != 256 {
		t.Fatal("split", split)
	}
	return seq
}

type rnPair struct{ i, a, j, b int }

func rnMatch(x []rnCase, early bool) []rnPair {
	var out []rnPair
	used := make([]bool, len(x))
	for i, v := range x {
		if v.end < 0 {
			continue
		}
		if !early {
			out = append(out, rnPair{i, v.end, i, v.previous})
			continue
		}
		pos := v.onset
		// Exact last input glyph and parity, same source, no repetition
		// through three subsequent predictions. One control per generation.
		found := false
		for _, dist := range []int{0, -2, 2, -4, 4} {
			b := pos + dist
			if b < 0 || b+3 >= rnLength {
				continue
			}
			for offset := 1; offset < 128; offset++ {
				j := i/128*128 + (i+offset)%128
				other := x[j]
				if used[j] || other.end >= 0 && other.end <= b+3 {
					continue
				}
				if other.generated[rnPrefix-1+b] == v.generated[rnPrefix-1+pos] {
					out = append(out, rnPair{i, pos, j, b})
					used[j], found = true, true
					break
				}
			}
			if found {
				break
			}
		}
	}
	return out
}

type rnStats struct {
	N, Win                  int
	High, Low, Diff, Square float64
}

func (a rnStats) effect() float64 {
	if a.N < 2 {
		return 0
	}
	n := float64(a.N)
	sd := math.Sqrt(max(0, (a.Square-a.Diff*a.Diff/n)/(n-1)))
	if sd < 1e-10 {
		return 0
	}
	return a.Diff / n / sd
}
func (a rnStats) passes() bool {
	return a.N >= 64 && a.effect() >= .25 && a.Win*5 >= a.N*3
}
func rnCompare(x []rnCase, pairs []rnPair) []rnStats {
	r := make([]rnStats, rnSize)
	for _, v := range pairs {
		hi := x[v.i].trace[v.a*rnSize:][:rnSize]
		lo := x[v.j].trace[v.b*rnSize:][:rnSize]
		for u := range r {
			a, b := math.Abs(float64(hi[u])), math.Abs(float64(lo[u]))
			d := a - b
			r[u].N++
			r[u].High += a
			r[u].Low += b
			r[u].Diff += d
			r[u].Square += d * d
			if d > 0 {
				r[u].Win++
			}
		}
	}
	return r
}
func rnRank(v []rnStats) []int {
	keys := make([]int, rnSize)
	for j := range keys {
		keys[j] = j
	}
	slices.SortStableFunc(keys, func(i, j int) int {
		a, b := v[i].effect(), v[j].effect()
		if a > b {
			return -1
		}
		if a < b {
			return 1
		}
		return 0
	})
	out := make([]int, 0, rnK)
	seen := map[int]bool{}
	for _, x := range keys {
		if seen[x%1600] {
			continue
		}
		seen[x%1600] = true
		out = append(out, x)
		if len(out) == rnK {
			return out
		}
	}
	panic("not enough sites")
}

var rnTypes = [2]string{"onset", "cycle"}

func rnObserve(t *testing.T, m *model, c pixelCodec, arm, split string, top *[2][]int) ([]rnCase, [2][]rnPair, [2][]rnStats) {
	start := time.Now()
	inputs := rnInputs(t, c, split)
	obs := make([]rnCase, len(inputs))
	var events strings.Builder
	fmt.Fprintln(&events, "source,index,end,onset,earlier,period")
	for i, s := range inputs {
		v := rnGenerate(m, c, s, true, nil)
		obs[i] = v
		fmt.Fprintf(&events, "%s,%d,%d,%d,%d,%d\n", pgDocs[i/128], i%128, v.end, v.onset, v.previous, v.period)
		if (i+1)%64 == 0 {
			fmt.Println(arm, split, "traced", i+1, time.Since(start).Round(time.Second))
		}
	}
	var pairs [2][]rnPair
	var values [2][]rnStats
	var scores, matches strings.Builder
	fmt.Fprintln(&scores, "group,pass,layer,channel,n,mean_abs_repeat,mean_abs_control,increased,standardized_delta")
	fmt.Fprintln(&matches, "group,factual_row,decision,control_row,control_decision")
	for k, group := range rnTypes {
		pairs[k] = rnMatch(obs, k == 0)
		for _, x := range pairs[k] {
			fmt.Fprintf(&matches, "%s,%d,%d,%d,%d\n", group, x.i, x.a, x.j, x.b)
		}
		values[k] = rnCompare(obs, pairs[k])
		if len(pairs[k]) < 2 {
			t.Fatal("too few cases")
		}
		for id, v := range values[k] {
			p, l, j := rnIndex(id)
			fmt.Fprintf(&scores, "%s,%d,%d,%d,%d,%.10g,%.10g,%d,%.9f\n", group, p, l, j, v.N, v.High/float64(v.N), v.Low/float64(v.N), v.Win, v.effect())
		}
		if split == "find" {
			top[k] = rnRank(values[k])
		}
		fmt.Printf("%s %s %s n=%d top=%v effect=%.4f\n", arm, split, group, len(pairs[k]), top[k], values[k][top[k][0]].effect())
	}
	base := rnRoot + arm + "-" + split + "-"
	mustWiki(os.WriteFile(base+"features.csv", []byte(scores.String()), 0644))
	mustWiki(os.WriteFile(base+"pairs.csv", []byte(matches.String()), 0644))
	mustWiki(os.WriteFile(base+"events.csv", []byte(events.String()), 0644))
	return obs, pairs, values
}

// Avoid the complete set of candidate physical channels in both passes.
func rnControl(assigned [2][]int, kind, rep int) []int {
	used := map[int]bool{}
	for _, v := range assigned {
		for _, j := range v {
			used[j%1600] = true
		}
	}
	rng := rand.New(rand.NewPCG(20261221, uint64(419+kind*10+rep)))
	out := make([]int, 0, rnK)
	for _, j := range assigned[kind] {
		for {
			id := j/320*320 + rng.IntN(320)
			if !used[id%1600] {
				out = append(out, id)
				used[id%1600] = true
				break
			}
		}
	}
	return out
}

type rnSaved struct {
	Name, Weight string
	Sites        [2][]int
	Pairs        [2][][4]int
	Outputs      [][]int
}

func rnArms(t *testing.T, env string) []string {
	x := os.Getenv(env)
	if x == "" {
		t.Skip(env + "=42,77,123")
	}
	t.Chdir("../..")
	var names []string
	for _, k := range strings.Split(x, ",") {
		seed := qInt(k)
		if !slices.Contains(pgSeeds, seed) {
			t.Fatal(seed)
		}
		names = append(names, pgName("PruneGrow", seed))
	}
	return names
}

func TestRepNeuronTrace(t *testing.T) {
	for _, arm := range rnArms(t, "NEURON_TRACE") {
		m, c, l := pgChecked(t, arm)
		r := rnSaved{Name: arm, Weight: l.WeightHash}
		_, _, find := rnObserve(t, m, c, arm, "find", &r.Sites)
		// The candidate locations are fixed before any confirmation scores.
		mustWiki(saveJSON(rnRoot+arm+"-selected.json", r.Sites))
		obs, pairs, confirm := rnObserve(t, m, c, arm, "confirm", &r.Sites)
		var out strings.Builder
		fmt.Fprintln(&out, "group,rank,pass,layer,channel,find_n,find_d,confirm_n,mean_abs_active,mean_abs_reference,increased,confirm_d,reproduced")
		for k, g := range rnTypes {
			n := 0
			for rank, id := range r.Sites[k] {
				p, l, j := rnIndex(id)
				a, b := find[k][id], confirm[k][id]
				fmt.Fprintf(&out, "%s,%d,%d,%d,%d,%d,%.7f,%d,%.9f,%.9f,%d,%.7f,%t\n", g, rank+1, p, l, j, a.N, a.effect(), b.N, b.High/float64(b.N), b.Low/float64(b.N), b.Win, b.effect(), b.passes())
				n += qBool(b.passes())
			}
			for _, v := range pairs[k] {
				r.Pairs[k] = append(r.Pairs[k], [4]int{v.i, v.a, v.j, v.b})
			}
			fmt.Println(arm, g, n, "/ 8 replicated")
		}
		for _, v := range obs {
			var y []int
			for _, z := range v.generated[rnPrefix:] {
				y = append(y, z[0])
			}
			r.Outputs = append(r.Outputs, y)
		}
		mustWiki(os.WriteFile(rnRoot+arm+"-selected.csv", []byte(out.String()), 0644))
		mustWiki(saveJSON(rnRoot+arm+"-trace.json", r))
	}
}
