//go:build ffnalternatives

// STeP-inspired draft saliency on existing Q4 groups. Reference-only;
// the upper envelope includes users of the target, not a speed claim.
package main

import (
	"cmp"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
)

const (
	group    = 32
	blocks   = q.F / group
	examples = 512
)

var collected [q.L][]float32
var order [q.L][blocks]int
var keep, collect, prompt int

func selectBlock(l int, h []float32) {
	if collect > 0 {
		collected[l] = append(collected[l], h[len(h)-collect*q.F:]...)
		return
	}
	for i := prompt * q.F; i < len(h); i += q.F {
		for _, j := range order[l][keep:] {
			clear(h[i+j*group:][:group])
		}
	}
}
func saliency(m q.Model) {
	x := make([]float32, examples*group)
	w := make([]float32, d*group)
	delta := make([]float32, examples*d)
	for l := range q.L {
		z := collected[l]
		if len(z) != examples*q.F {
			panic("calibration")
		}
		down := m[q.Layer(l, "mlp.down_proj.weight")]
		var score [blocks]float64
		for block := range blocks {
			order[l][block] = block
			for i := range examples {
				copy(x[i*group:][:group], z[i*q.F+block*group:][:group])
			}
			for i := range d {
				copy(w[i*group:][:group], down[i*q.F+block*group:][:group])
			}
			product(x, w, delta, examples, d, group)
			for _, v := range delta {
				score[block] += float64(v) * float64(v)
			}
			if !(score[block] > 0) {
				panic("block norm")
			}
		}
		slices.SortFunc(order[l][:], func(a, b int) int {
			if z := cmp.Compare(score[b], score[a]); z != 0 {
				return z
			}
			return a - b
		})
		collected[l] = nil
	}
}

// Maximum disjoint correct proposals under a perfect confidence test.
// A correct token alone cannot extend a pair at the end of an answer.
func maxPairs(correct []bool) int {
	left, right := 0, 0
	for j := 1; j < len(correct); j++ {
		value := right
		if correct[j-1] {
			value = max(value, 1+left)
		}
		left, right = right, value
	}
	return right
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
	_ = calibrate(m, dev)
	collect = 0
	saliency(m)
	fmt.Fprintln(os.Stderr, "ranked all 24 x 152 blocks")
	fmt.Println("blocks\tkeep\tn\tcorrect\tmax_pairs\tmin_verify_calls\tdraft_MB\tidle_draft_ms\tcombined_FFN_GB\ttraffic_only_s\tvs_179_calls")
	for _, k := range []int{blocks, 8, 19, 38, 76, 114, 133, 144, 151} {
		keep = k
		num, matches, pairs := 0, 0, 0
		for _, tr := range dev {
			prompt = len(tr.input)
			got := run(m, nil, tr, method{name: "dense"}, new(metrics))
			right := make([]bool, len(got))
			for j, p := range got {
				num++
				right[j] = p.id == tr.output[j+1]
				if right[j] {
					matches++
				}
			}
			pairs += maxPairs(right)
		}
		if num != 263 || (k == blocks && (matches != num || pairs != 129)) {
			panic("coverage")
		}
		frac := float64(k) / blocks
		const full = 196116480
		size := frac * full / 1e6
		combined := (float64(num-pairs)*full/1e6 + size*float64(pairs)) / 1000
		fmt.Printf("%d\t%.6f\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\t%.6f\n", k, frac, num, matches, pairs, num-pairs, size, size/3.6, combined, combined/3.6, combined/(179.*full/1e9))
	}
}
