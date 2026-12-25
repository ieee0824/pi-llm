package qpu

import (
	"fmt"
	"math"
	"testing"
)

// Execute both physical strips and the uneven K intervals. No
// other sample is mapped, even the next valid element in the same row.
func TestQwenSplitK(t *testing.T) {
	t.Run("six", func(t *testing.T) { splitK(t, "split", 6) })
	t.Run("three", func(t *testing.T) { splitK(t, "short", 3) })
}

func splitK(t *testing.T, name string, parts uint32) {
	workers := 6 / parts
	rows := 128 * parts
	const u, h, x, y uint32 = 0x40000000, 0x41000000, 0x42000000, 0x43000000
	for _, n := range []uint32{1, 2} {
		code := program(t, fmt.Sprintf("gemv4qwen%s%d", name, n))
		for _, k := range []uint32{896, 4864} {
			groups := k / 32
			out, want := map[uint32]uint32{}, map[uint32]float32{}
			for id := range uint32(16) {
				var g0 uint32
				for p := range parts {
					g1 := g0 + groups/parts
					if p < groups%parts {
						g1++
					}
					for side := range uint32(2) {
						for half := range workers {
							ma := map[uint32]uint32{}
							offs := y + 4*(p*128+side*64)
							base := h + 1280*(groups*side+g0)
							un := []uint32{1, offs + half*64, base + half*64, x + g0*32*n*4, g1 - g0, rows * 4}
							for j, b := range un {
								ma[u+uint32(j)*4] = b
							}
							for g := g0; g < g1; g++ {
								for j := half; j < 4; j += workers {
									r := side*64 + j*16 + id
									addr := base + 1280*(g-g0) + 4*(j*16+id)
									scale := float32(int((r+g*7)%29)-14) / 64
									ma[addr+1024] = math.Float32bits(scale)
									for i := range uint32(32) {
										w := (r*17 + g*5 + i*9 + r/11 + i/5) & 15
										ma[addr+i/8*256] |= w << (8*(i%4) + i/4%2*4)
										for a := range n {
											f := float32(int((g*37+i*11+a*7)%101)-50) / 128
											ma[x+4*((g*32+i)*n+a)] = math.Float32bits(f)
											want[offs+4*(a*rows+j*16+id)] += (float32(w) - 8) * scale * f
										}
									}
								}
							}
							s := lane{deep: true, uniform: u, id: id, memory: ma, output: out}
							s.execute(code)
							if len(s.requests) != int((g1-g0)*20/workers) {
								t.Fatal("unexpected weight traffic")
							}
						}
					}
					g0 = g1
				}
				if g0 != groups {
					t.Fatal("incomplete inner dimension")
				}
			}
			if len(out) != int(rows*n) || len(want) != len(out) {
				t.Fatal("incomplete partial sums")
			}
			for i, v := range want {
				b, ok := out[i]
				if !ok || !(math.Abs(float64(v-math.Float32frombits(b))) < 0.0002*(1+math.Abs(float64(v)))) {
					t.Fatalf("n=%d k=%d at %x got %g want %g", n, k, i, math.Float32frombits(b), v)
				}
			}
		}
	}
}
