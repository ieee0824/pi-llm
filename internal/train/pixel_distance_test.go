package train

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// Count occurrences directly in a copy of the string extended with
// each candidate. Includes overlapping matches and the 256-token cut.
func TestDistanceDiscount(t *testing.T) {
	check := func(ids []int) {
		t.Helper()
		var h outputHistory
		for _, id := range ids {
			h.push(id)
		}
		for _, far := range []bool{false, true} {
			got := []float64{.375, .125, .25, .1875, .0625}
			want := slices.Clone(got)
			for id := range want {
				seq := append(slices.Clone(ids[max(0, len(ids)-256):]), id)
				n := len(seq)
				count, length, gap := 0, 0, 0
				for size := 4; size <= 7 && size < n; size++ {
					for start := 0; start+size < n; start++ {
						if slices.Equal(seq[start:start+size], seq[n-size:]) {
							length = size
							if size == 4 {
								count++
								gap = n - size - start
							}
						}
					}
				}
				if count == 0 || count == 1 && length < 7 && far == (gap >= 17) {
					continue
				}
				want[id] /= [...]float64{2, 4, 16, 256}[length-4]
			}
			sum := 0.
			for _, x := range want {
				sum += x
			}
			for i := range want {
				want[i] /= sum
			}
			h.discountByDistance(got, far)
			for i := range want {
				if math.Abs(got[i]-want[i]) > 1e-14 {
					t.Fatalf("far=%t history=%v got=%v want=%v", far, ids, got, want)
				}
			}
		}
	}
	for n := 0; n <= 12; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			ids := make([]int, n)
			for j := range n {
				ids[j] = mask >> j & 1
			}
			check(ids)
		}
	}
	for _, lag := range []int{15, 16, 17, 18, 32, 160, 253, 254, 255, 256, 257, 258} {
		for l := 3; l <= 6; l++ {
			prefix := []int{0, 1, 2, 0, 1, 2}[:l]
			ids := slices.Concat(prefix, []int{3}, slices.Repeat([]int{4}, lag-l-1), prefix)
			check(ids)
			check(slices.Concat(ids, []int{3}, prefix))
		}
	}
	rng := rand.New(rand.NewPCG(20261222, 258))
	for range 700 {
		v := make([]int, 17+rng.IntN(300))
		for i := range v {
			v[i] = rng.IntN(4)
		}
		check(v)
	}
}

func TestDistanceFirstRepeat(t *testing.T) {
	for _, lag := range []int{16, 17} {
		var h outputHistory
		for _, v := range slices.Concat([]int{0, 1, 2, 3}, slices.Repeat([]int{4}, lag-4), []int{0, 1, 2}) {
			h.push(v)
		}
		for _, far := range []bool{false, true} {
			p := []float64{.2, .2, .2, .2, .2}
			h.discountByDistance(p, far)
			if (p[3] == p[4]) != (far == (lag == 17)) {
				t.Fatalf("lag=%d far=%t p=%v", lag, far, p)
			}
		}
	}
}
