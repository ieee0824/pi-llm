//go:build ignore

package main

import "testing"

func TestPick(t *testing.T) {
	time := func(a, b int) pickTime { return pickTime{1000, a + b - 1000, [2]int{a, b}} }
	base := time(50000, 50000)
	// H3e: thresholds are strict, the time tolerance is inclusive.
	for _, tc := range []struct {
		a, b pickTime
		want int
	}{
		{time(49900, 49900), base, 0},
		{time(49900, 49899), base, 1},
		{time(50000, 49000), time(49000, 50000), 0},
		{time(49700, 49700), time(49650, 49650), 1},
		{time(49700, 49700), time(49650, 49649), 2},
		{pickTime{1051, 1, [2]int{48000, 48000}}, time(49700, 49700), 2},
		{pickTime{1050, base.work, [2]int{48000, 48000}}, base, 0},
		{pickTime{1050, base.work - 1, [2]int{48000, 48000}}, base, 1},
	} {
		if got, _ := choice([]pickTime{base, tc.a, tc.b}, true); got != tc.want {
			t.Errorf("%+v got %d", tc, got)
		}
	}
	// H3d: fastest control never wins, two near-ties cannot be chained.
	got, eligible := choice([]pickTime{base, time(41000, 41000), time(48000, 48000), time(47960, 47960), time(47925, 47925)}, false)
	if got != 3 || eligible[1] {
		t.Fatal(got, eligible)
	}
}
