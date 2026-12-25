package main

import "testing"

func TestSupportTable(t *testing.T) {
	var p = plan{freq: map[mask]entry{}}
	var g group
	for j := range g {
		g[j] = 8
	}
	for _, w := range []int{8, 16, 32} {
		if m := p.test([]group{g}, w, 0); m.ops != 0 || m.stored != 0 {
			t.Fatal(m)
		}
	}
	g[0], g[31] = 0, 0
	if m := p.test([]group{g}, 32, 1); m.ops != 2 || m.stored != 8 || m.nonzero != 2 {
		t.Fatal(m)
	}
	for j := range g {
		g[j] = 15
	}
	for _, w := range []int{8, 16, 32} {
		m := p.test([]group{g, g}, w, 2)
		n := int64(32 / w)
		if m.classes != 2 || m.unique != n || m.refs != 2*n || m.saved != 32-n || m.ops != 32+n || m.stored != 8+2*(32+3*n) {
			t.Errorf("width=%d %+v", w, m)
		}
	}
}
