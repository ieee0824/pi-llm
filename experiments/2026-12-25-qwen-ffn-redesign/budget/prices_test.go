package main

import (
	"strings"
	"testing"
)

func TestPriceBounds(t *testing.T) {
	const part = "STATS tokens=6 proposed=2 verified=1 one_us=180000 miss_us=110000 pair_us=130000 decode_us=420000\n"
	c, n := priceTrace(strings.NewReader(part + part))
	if n != 2 || c.slots != 4 || c.n() != 10 || c.singles != 4 || c.failed != 2 || c.passed != 2 {
		t.Fatal(c, n)
	}
	var b strings.Builder
	c.estimates(&b)
	if !strings.Contains(b.String(), "measured\t4\t2\t2\t10\t90.000000\t110.000000\t130.000000\t0.840000\t11.904762\t5\t0.285714") ||
		!strings.Contains(b.String(), "perfect_all_possible\t2\t0\t4\t10\t90.000000\t110.000000\t130.000000\t0.700000\t14.285714") {
		t.Fatal(b.String())
	}
}
func TestPriceClock(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("accepted missing time")
		}
	}()
	priceTrace(strings.NewReader("STATS tokens=6 proposed=2 verified=1 one_us=180000 miss_us=110000 pair_us=130000 decode_us=420001\n"))
}
