//go:build ffnalternatives

// Fixed QW41 high planes and conditional reconstructions. All dense
// products are for sensitivity assessment, never a speed measurement.
package main

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const q4Bits = 4

type tier struct {
	scope                   string
	block, bits, full, omit int
}

type traffic struct{ complete, reduced, zero, bits, total, calls int64 }

var tierRun struct {
	approx q.Model
	tier
	traffic
	prompt int
}

func centers(indices []float64, bits int) [8]float32 {
	var v [8]float32
	step := 1 << (4 - bits)
	for i := 0; i < 16; i += step {
		var sum, weight float64
		for j := i; j < i+step; j++ {
			sum += indices[j] * float64(j-8)
			weight += indices[j]
		}
		if weight > 0 {
			v[i/step] = float32(sum / weight)
		}
	}
	return v
}

// Infer one representative value per high code in each matrix. For
// the diagnostic Mac reference only, materialize one precision at a time.
func reconstruct(b []byte, m, approx q.Model, bits int) {
	count := 0
	for _, t := range q.Layout() {
		if !strings.Contains(t.Key, "mlp.") {
			continue
		}
		var mass [16]float64
		orig := m[t.Key]
		mid := approx[t.Key]
		if len(mid) == 0 {
			mid = make([]float32, len(orig))
			approx[t.Key] = mid
		}
		var repr [8]float32
		for pass := range 2 {
			if pass == 1 {
				repr = centers(mass[:], bits)
			}
			for i := 0; i < len(orig); i += 32 {
				scale := math.Float32frombits(q.LE.Uint32(b[t.Scales+4*(i/32):]))
				base := t.Off + (i/t.Cols/16)*8*t.Cols + (i%t.Cols)*8 + (i/t.Cols%16)*4
				for j := range 32 {
					z := int((b[base+(j/8)*64+j%4] >> (j & 4)) & 15)
					if pass == 0 {
						mass[z] += float64(scale) * float64(scale)
						if math.Float32bits(scale*float32(z-8)) != math.Float32bits(orig[i+j]) {
							panic("Q4 mismatch")
						}
						count++
					} else {
						mid[i+j] = scale * repr[z>>(4-bits)]
					}
				}
			}
		}
	}
	if len(approx) != 3*q.L || count != 3*q.L*q.F*q.D {
		panic("FFN weight count")
	}
	fmt.Fprintf(os.Stderr, "Q4 checked=%d bits=%d\n", count, bits)
}

// Returns 4 for the original codes, 2/3 for high bits and 0 for omitted
// columns. A pair always has ONE decision for the two input columns.
func (p tier) route(x []float32, k int) []int {
	if k%p.block != 0 || len(x)%k != 0 || len(x)/k < 1 || len(x)/k > 2 {
		panic("tier shape")
	}
	n := k / p.block
	scores := make([]float64, n)
	order := make([]int, n)
	for i, v := range x {
		scores[(i%k)/p.block] += float64(v) * float64(v)
	}
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(i, j int) int {
		if scores[i] > scores[j] {
			return -1
		}
		if scores[i] < scores[j] {
			return 1
		}
		return i - j
	})
	zero := n * p.omit / 8
	full := n * p.full / 8
	if p.bits == 0 {
		full = n - zero
	}
	use := make([]int, n)
	for i, j := range order {
		if i < full {
			use[j] = 4
		} else if i < n-zero {
			use[j] = p.bits
		}
	}
	return use
}

func tierProduct(key string, x, w, y []float32, n, m, k int) {
	if !strings.Contains(key, "mlp.") || tierRun.scope == "dense" {
		product(x, w, y, n, m, k)
		return
	}
	t := &tierRun
	down := strings.Contains(key, ".down_proj.")
	targeted := t.scope == "all" || (t.scope == "down" && down) || (t.scope == "gate_up" && !down)
	if t.prompt >= n || k%32 != 0 {
		panic("tier prompt")
	}
	groups := int64((n - t.prompt + 1) / 2)
	t.calls += groups
	t.total += groups * int64(k*m*5)
	if !targeted {
		t.complete += groups * int64(k*m)
		t.traffic.bits += groups * int64(k*m*5)
		product(x, w, y, n, m, k)
		return
	}
	a := slices.Clone(x)
	z := make([]float32, len(x))
	for pos := t.prompt; pos < n; pos += 2 {
		stop := min(pos+2, n)
		use := t.route(x[pos*k:stop*k], k)
		for base := 0; base < k; base += 32 {
			used := false
			for j := base; j < base+32; j++ {
				bits := use[j/t.block]
				t.traffic.bits += int64(m * bits)
				if bits > 0 {
					used = true
				}
				switch bits {
				case 4:
					t.complete += int64(m)
					continue
				case 0:
					t.zero += int64(m)
				case 2, 3:
					t.reduced += int64(m)
				default:
					panic("unexpected bits")
				}
				for row := pos; row < stop; row++ {
					ix := row*k + j
					if bits > 0 {
						z[ix] = a[ix]
					}
					a[ix] = 0
				}
			}
			if used {
				t.traffic.bits += int64(m * 32)
			}
		}
	}
	product(a, w, y, n, m, k)
	if t.tier.bits > 0 {
		other := make([]float32, len(y))
		product(z, t.approx[key], other, n, m, k)
		for i := t.prompt * m; i < len(y); i++ {
			y[i] += other[i]
		}
	}
}

func main() {
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	m, e := q.Expand(b)
	if e != nil {
		panic(e)
	}
	path := "experiments/2026-12-25-qwen-15tps/read2-"
	dev := slices.Concat(traces(path+"pair.log"), traces(path+"prior.log"))
	if len(dev) != 5 {
		panic("development")
	}
	ref := make([][]pred, len(dev))
	approx := q.Model{}
	fmt.Println("matrices\tblock\tbits_mid\tfull_eighths\tomit_eighths\tn\ttop1\ttop2_id\tpi\tunchanged\tdelta_nll\tfull_share\tapprox_share\tzero_share\tread_saving\tfirst_change")
	trial := func(p tier) {
		tierRun.tier = p
		tierRun.approx = approx
		tierRun.traffic = traffic{}
		var v metrics
		for i, tr := range dev {
			tierRun.prompt = len(tr.input)
			got := run(m, nil, tr, method{name: "dense"}, &v)
			if p.scope == "dense" {
				ref[i] = got
			}
			first := "-"
			for j, z := range got {
				a := ref[i][j]
				v.tokens++
				if a.id == z.id {
					v.same++
				} else if first == "-" {
					first = fmt.Sprint(j + 2)
				}
				if a.next == z.next {
					v.second++
				}
				if tr.output[j+1] == z.id {
					v.samePi++
				}
				v.nll += z.nll - a.nll
			}
			if first == "-" {
				v.unchanged++
			}
			v.change = append(v.change, first)
		}
		if v.tokens != 263 {
			panic("positions")
		}
		t := tierRun.traffic
		if p.scope == "dense" {
			if v.samePi != v.tokens {
				panic("Pi mismatch")
			}
			t = traffic{complete: 1, bits: 5, total: 5}
		} else if t.calls != int64(263-pairs)*3*q.L || t.total != t.calls*q.F*q.D*5 || (t.complete+t.reduced+t.zero)*5 != t.total {
			panic("bytes")
		}
		if p.full == 8 && (v.same != 263 || v.second != 263 || v.nll != 0 || t.bits != t.total) {
			panic("full reference")
		}
		s := float64(t.total / 5)
		fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%+.8f\t%.8f\t%.8f\t%.8f\t%.8f\t%s\n", p.scope, p.block, p.bits, p.full, p.omit, v.tokens, v.same, v.second, v.samePi, v.unchanged, v.nll/float64(v.tokens), float64(t.complete)/s, float64(t.reduced)/s, float64(t.zero)/s, 1-float64(t.bits)/float64(t.total), strings.Join(v.change, ","))
	}
	trial(tier{"dense", 1, 0, 8, 0})
	trial(tier{"all", 32, 0, 8, 0})
	for _, bits := range []int{0, 2, 3} {
		if bits != 0 {
			reconstruct(b, m, approx, bits)
		}
		for _, scope := range []string{"gate_up", "down", "all"} {
			for _, block := range []int{1, 32} {
				if bits == 0 {
					trial(tier{scope, block, 0, 6, 2})
					continue
				}
				for _, f := range [][2]int{{7, 0}, {4, 0}, {4, 1}} {
					trial(tier{scope, block, bits, f[0], f[1]})
				}
			}
		}
	}
}
