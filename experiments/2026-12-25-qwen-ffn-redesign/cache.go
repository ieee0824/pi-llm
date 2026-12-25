//go:build ffnalternatives

package main

import "math"

// Same-layer memoization only. Entries are immutable slices from dense
// evaluation, not references to another cached result. An actual target
// implementation would copy input and delta into fixed-size FIFO slots.
func similar(x, y []float32, exact bool) float64 {
	var xx, xy, yy float64
	for i, f := range x {
		g := y[i]
		if exact {
			if math.Float32bits(f) != math.Float32bits(g) {
				return -1
			}
		} else {
			a, b := float64(f), float64(g)
			xx += a * a
			xy += a * b
			yy += b * b
		}
	}
	if exact {
		return 1
	}
	if xx == 0 || yy == 0 {
		return -1
	}
	return xy / math.Sqrt(xx*yy)
}

// Inputs and deltas are row-major [prompt + decode, width]. Match both
// positions against the same pre-pair state. Hits neither update the FIFO
// nor become new approximate sources. Return hits and joint hits.
func reuseRows(a, delta []float32, width, prompt, capacity int, threshold float64) (int, int) {
	if len(a) != len(delta) || width <= 0 || len(a)%width != 0 || capacity < 1 || prompt < 0 || prompt > len(a)/width {
		panic("memoization shape")
	}
	rows := len(a) / width
	row := func(x []float32, i int) []float32 { return x[i*width:][:width] }
	fifo := make([]int, 0, capacity)
	next := 0
	push := func(i int) {
		if len(fifo) < capacity {
			fifo = append(fifo, i)
			return
		}
		fifo[next] = i
		next = (next + 1) % capacity
	}
	for i := max(0, prompt-capacity); i < prompt; i++ {
		push(i)
	}
	hits, both := 0, 0
	for i := prompt; i < rows; i += 2 {
		stop := min(i+2, rows)
		pair := [2]int{-1, -1}
		for j := i; j < stop; j++ {
			best := -2.0
			for _, index := range fifo {
				if index >= i {
					panic("lookahead")
				}
				score := similar(row(a, j), row(a, index), threshold == 1)
				if score >= threshold && score > best {
					best = score
					pair[j-i] = index
				}
			}
		}
		if pair[0] >= 0 && pair[1] >= 0 {
			both++
		}
		for j := i; j < stop; j++ {
			if idx := pair[j-i]; idx >= 0 {
				copy(row(delta, j), row(delta, idx))
				hits++
			} else {
				push(j)
			}
		}
	}
	return hits, both
}
