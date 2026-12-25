//go:build ffnalternatives

package main

import "testing"

func TestNonOverlapping(t *testing.T) {
	for n := 0; n < 10; n++ {
		for mask := 0; mask < 1<<n; mask++ {
			valid := make([]bool, n)
			for i := range valid {
				valid[i] = mask>>i&1 == 1
			}
			want := 0
			for m := 0; m < 1<<n; m++ {
				if m&(m<<1) != 0 || m&^mask != 0 || m>>max(0, n-1) != 0 {
					continue
				}
				count := 0
				for p := m; p != 0; p >>= 1 {
					count += p & 1
				}
				want = max(want, count)
			}
			if got := maxPairs(valid); got != want {
				t.Fatalf("%v: got %d want %d", valid, got, want)
			}
		}
	}
}
