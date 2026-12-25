//go:build ffnalternatives

package main

import (
	"slices"
	"testing"
)

func TestTiers(t *testing.T) {
	x := []float32{1, 2, 3, 4, 5, 6, 7, 8, 9, 0, 0, 0, 0, 0, 0, 0}
	for _, test := range []struct {
		p    tier
		want []int
	}{
		{tier{"all", 1, 2, 4, 1}, []int{4, 0, 2, 2, 2, 4, 4, 4}},
		{tier{"all", 1, 0, 6, 2}, []int{4, 0, 0, 4, 4, 4, 4, 4}},
		{tier{"all", 2, 3, 4, 0}, []int{4, 3, 3, 4}},
	} {
		got := test.p.route(x, 8)
		if !slices.Equal(got, test.want) {
			t.Fatal(got, test.want)
		}
	}
	var weights [16]float64
	weights[0] = 1
	weights[1] = 3
	weights[8] = 2
	weights[10] = 6
	u := centers(weights[:], 2)
	if u[0] != -7.25 || u[2] != 1.5 || u[1] != 0 || u[3] != 0 {
		t.Fatal(u)
	}
}
