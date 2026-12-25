//go:build qwact

package main

import (
	"fmt"
	"math"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The immutable target file supplies all 4-bit codes and all original
// scales. Use a temporary copy for the decode-only, 768-row panels.
func factors(file []byte, full q.Model) {
	count := 0
	rms, peak := 0., 0.
	for _, tensor := range q.Layout() {
		if !strings.Contains(tensor.Key, ".mlp.") {
			continue
		}
		n := tensor.Rows / 768 * 768 * tensor.Cols / q.G
		for i := range n {
			p := file[tensor.Scales+4*i:]
			u := q.LE.Uint32(p)
			// Same tie policy as split_scale. Explicit normal-numbers
			// precondition: half decoder does not support denormals.
			b := (u + 4096) &^ 8191
			if exp := b >> 23 & 255; exp < 113 || exp > 142 {
				panic("fp16 range")
			}
			err := math.Abs(float64(math.Float32frombits(b))/float64(math.Float32frombits(u)) - 1)
			peak = max(peak, err)
			rms += err * err
			count++
			q.LE.PutUint32(p, b)
		}
	}
	if count != 8994816 {
		panic("main panel count")
	}
	fmt.Printf("groups=%d extra_bytes=%d relative_error_max=%.7g rms=%.7g\n", count, 2*count, peak, math.Sqrt(rms/float64(count)))
	changed, err := q.Expand(file)
	if err != nil {
		panic(err)
	}
	names := []string{"base", "front", "down", "both"}
	scores := make([]result, len(names))
	models := make([]q.Model, len(names))
	for i := range names {
		view := make(q.Model)
		for k, w := range full {
			view[k] = w
			if !strings.Contains(k, ".mlp.") {
				continue
			}
			bit := 1
			if strings.Contains(k, "down_proj") {
				bit = 2
			}
			if i&bit != 0 {
				view[k] = changed[k]
			}
		}
		models[i] = view
	}
	for _, path := range []string{base + "trio-pair.log", base + "trio-prior.log", base + "trio-long.log", old + "trio-cross.log"} {
		local := make([]result, len(names))
		for _, tr := range traces(path) {
			n := len(tr.output) - 1
			ref := make([]row, n)
			prefix := reference{m: full}
			prefix.forward(tr.input, 1)
			for m, mat := range models {
				// Cache lines of the prefix are shared read-only; force
				// append to allocate for this branch.
				step := prefix
				step.m = mat
				for i, c := range step.cache {
					for j, v := range c {
						step.cache[i][j] = v[:len(v):len(v)]
					}
				}
				y := step.forward(tr.output[:n], n)
				for i := range n {
					x := stats(y[i*q.V:][:ntext], tr.output[i+1])
					if m == 0 {
						ref[i] = x
					}
					scores[m].add(ref[i], x, tr.output[i+1])
					local[m].add(ref[i], x, tr.output[i+1])
				}
			}
		}
		fmt.Println(path)
		show(names, local)
	}
	if scores[0].n != 1082 {
		panic("size")
	}
	fmt.Println("combined")
	show(names, scores)
}
