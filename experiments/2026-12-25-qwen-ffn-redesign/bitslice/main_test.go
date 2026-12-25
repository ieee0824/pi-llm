package main

import (
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math/bits"
	"testing"
)

func TestSignedRoundTrip(t *testing.T) {
	b := make([]byte, 64*32/2)
	for r := 0; r < 64; r++ {
		for c := 0; c < 32; c++ {
			v := byte((c + r*5 + c/16) % 16)
			off := r/16*256 + c/8*64 + r%16*4 + c%4
			b[off] |= v << (4 * (c / 4 % 2))
		}
	}
	for base := 0; base < 32; base += 16 {
		m := read(b, q.Tensor{Rows: 64, Cols: 32}, 0, base)
		var p plan
		p.init(m)
		var prior int64 = 1 << 60
		for limit := 0; limit <= capTable; limit++ {
			p.grow(limit)
			s := p.inspect()
			if s.adds+s.materialize > prior {
				t.Fatal("nonmonotonic")
			}
			prior = s.adds + s.materialize
			for r := range 64 {
				var x [symbols]int64
				var want, got int64
				for i := range 16 {
					x[i] = int64(i*i - 31)
					c := base + i
					want += x[i] * int64((c+r*5+c/16)%16-8)
				}
				for i := range p.n {
					e := p.recipe[i]
					x[cols+i] = x[bits.TrailingZeros64(e)] + x[bits.Len64(e)-1]
				}
				for i := range cols + p.n {
					for plane, scale := range []int64{1, 2, 4, -8} {
						if p.live[i][plane]&(1<<r) != 0 {
							got += x[i] * scale
						}
					}
				}
				if got != want {
					t.Fatalf("n=%d row=%d got=%d want=%d", p.n, r, got, want)
				}
			}
		}
	}
}
func TestWindowAndEscapes(t *testing.T) {
	var b [cols]bitmap
	for j := 0; j < 4; j++ {
		b[j][0] = 3
	}
	var p plan
	p.init(b)
	if p.e != 5 {
		t.Fatal("expected 01 02 12 13 23")
	}
	p.grow(1)
	if p.recipe[0] != 3 {
		t.Fatal("unstable tie breaking")
	}
	p.grow(32)
	if p.n != 3 || p.inspect().operands != 2 {
		t.Fatal("nested pair")
	}
	var h [symbols]int64
	if account(1|1<<9, &h) != 2 || h[0] != 1 || h[8] != 1 {
		t.Fatal("gap coding")
	}
	p.init([cols]bitmap{})
	p.grow(32)
	if p.n != 0 || p.inspect().operands != 0 {
		t.Fatal("zero")
	}
}

func TestSignedDictionary(t *testing.T) {
	var m [cols]bitmap
	// Same term pair, even rows add and odd rows subtract, reversed
	// orientations across planes. Reuse must retain each relative sign.
	m[0] = bitmap{0xaaa, 0x555, 0xaaa, 0x555}
	m[1] = bitmap{0x555, 0xaaa, 0xaaa, 0x555}
	for i := 2; i < cols; i++ {
		for j := range planes {
			m[i][j] = uint64(0x191cf5281c97f23f) * uint64(i*7+j)
		}
	}
	a, b := recode(m)
	var p plan
	p.reset(a, b, true)
	for j := range capTable {
		p.grow(j + 1)
		p.inspect()
	}
	if !p.signed || p.n < 2 {
		t.Fatal("no reuse")
	}
	p.init(m)
	p.grow(32)
	p.inspect()
}
