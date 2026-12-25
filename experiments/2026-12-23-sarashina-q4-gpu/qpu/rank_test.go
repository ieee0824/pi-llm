package qpu

import (
	"fmt"
	"math"
	"testing"
)

// Compare the reduction with the same unmodified Q4 calculation.
// Include all-negative logits, all ties, non-finite data in a losing
// position, and the exact 149760-row launch including its last stripe.
func TestQwenRank(t *testing.T) {
	const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
	for _, k := range []uint32{896, 128} {
		for _, width := range []uint32{1, 2} {
			base := program(t, fmt.Sprint("gemv4qwenflow", width))
			code := program(t, fmt.Sprint("gemv4qwenrank", width))
			for _, tc := range []struct {
				name       string
				id, blocks uint32
			}{
				{"random", 0, 3}, {"ties", 7, 2}, {"negative", 31, 3}, {"nan", 64, 2}, {"end", 191, 195},
			} {
				t.Run(fmt.Sprint(k, "/", width, "/", tc.name), func(t *testing.T) {
					id := tc.id
					first := id / 16 * 64
					mem := map[uint32]uint32{}
					for i, z := range []uint32{tc.blocks, Y + first, H + first, X, k / 32, 4 * tc.blocks * 768} {
						mem[U+uint32(i)*4] = z
					}
					for i := range k * width {
						v := float32(int(i*13%113)-55) / 64
						if tc.name != "random" {
							v = 1
						}
						mem[X+4*i] = math.Float32bits(v)
					}
					stripes := tc.blocks * 4
					for i := range stripes {
						for g := range uint32(k / 32) {
							a := H + 4*((i/4*(k/32)+g)*5*768+i%4*192+id)
							for j := range uint32(4) {
								w := uint32(0x99999999)
								if tc.name == "random" {
									w = (i*2791 + g*155 + j*31) * 0x71177531
								}
								mem[a+j*4*768] = w
							}
							scale := float32(1. / 64)
							switch tc.name {
							case "negative":
								scale = -float32(i+1) / 64
							case "nan":
								if i == 5 && g == (k/32)*3/4 {
									scale = float32(math.NaN())
								}
							case "end":
								scale = float32(i+1) / 2048
							}
							mem[a+16*768] = math.Float32bits(scale)
						}
					}
					run := func(kernel []instruction) map[uint32]uint32 {
						s := lane{deep: true, uniform: U, id: id % 16, memory: mem, output: map[uint32]uint32{}}
						s.execute(kernel)
						if len(s.requests) != int(stripes*(k/32)*5) {
							t.Fatal("request count")
						}
						return s.output
					}
					got := run(code)
					field := func(i uint32) uint32 {
						v, ok := got[Y+4*(id+192*i)]
						if !ok {
							t.Fatalf("missing field %d", i)
						}
						return v
					}
					if len(got) != int(4*width+1) || (field(4*width) != 0) != (tc.name == "nan") {
						t.Fatalf("bad reduction %x", got)
					}
					if tc.name == "nan" {
						return
					}
					want := run(base)
					for c := range width {
						var high, second uint32
						a, b := float32(math.Inf(-1)), float32(math.Inf(-1))
						for i := range stripes {
							raw, ok := want[Y+4*(id+(c*stripes+i)*192)]
							if !ok {
								t.Fatal("baseline output")
							}
							v := math.Float32frombits(raw)
							if v > a {
								a, b, high, second = v, a, i, high
							} else if v > b {
								b, second = v, i
							}
						}
						for i, x := range []uint32{math.Float32bits(a), high, math.Float32bits(b), second} {
							if g := field(c*4 + uint32(i)); g != x {
								t.Fatalf("column %d field %d got %x want %x", c, i, g, x)
							}
						}
					}
				})
			}
		}
	}
}
