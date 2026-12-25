package main

import (
	"slices"
	"testing"
)

func TestByteRoundtrip(t *testing.T) {
	all := make([]byte, 256)
	for i := range all {
		all[i] = byte(i)
	}
	for _, data := range [][]byte{all, {0xff}, {0, 0, 1, 2, 0, 0, 0, 0}, slices.Concat(make([]byte, 8191), all)} {
		var h [256]int
		for _, v := range data {
			h[v]++
		}
		c := makeCodec(h)
		coded := c.encode(data, nil)
		for i, want := range data {
			if got := c.read(&coded); got != want {
				t.Fatal(i, want, got)
			}
		}
		if coded.state != norm || len(coded.stream) != 0 {
			t.Fatal(coded)
		}
	}
}
func TestStreamCost(t *testing.T) {
	const rows, cols = 16, 896
	data := make([]byte, rows*cols/2)
	for i := range data {
		data[i] = byte(137 * i)
	}
	table := measure(data, rows, cols)
	if table.kept != 0 || table.hybrid != table.raw || table.aligned < table.packed {
		t.Fatal(table)
	}
	// Include a strongly biased matrix large enough to cover the table.
	z := measure(make([]byte, 192*cols/2), 192, cols)
	if z.kept == 0 || z.aligned != z.packed {
		t.Fatal(z)
	}
}
