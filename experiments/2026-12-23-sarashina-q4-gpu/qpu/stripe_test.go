package qpu

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Four adjacent workers own 64 rows and share five interleaved streams.
// Every lane's typed memory map omits any inaccessible source word.
func TestQwenStriped(t *testing.T) {
	for _, p := range []struct {
		name  string
		width uint32
	}{{"gemv4qwen", 1}, {"gemv4qwenhi", 1}, {"gemv4qwencross1", 1}, {"gemv4qwencross2", 2}, {"gemv4qwencross3", 3}, {"gemv4qwenburst3", 3}, {"gemv4qwenpair", 2}, {"gemv4qwenburstpair", 2}, {"gemv4qwenburstquad", 4}, {"gemv4qwentwo", 2}, {"gemv4qwenquad", 4}, {"gemv4qwenhalf", 1}, {"gemv4qwenhalfpair", 2}, {"gemv4qwenhalfquad", 4}} {
		code := program(t, p.name)
		cross := strings.Contains(p.name, "cross")
		half := strings.Contains(p.name, "half")
		folded := p.name == "gemv4qwentwo"
		for _, k := range []uint32{64, 896, 4864} {
			cases := []uint32{128}
			if p.width == 1 {
				cases = []uint32{64, 128, 192, 256, 320, 384, 448, 512}
				if k == 896 {
					// The 3840-row output tile spans three equal worker groups.
					cases = append(cases, 3840/3)
				}
			}
			if cross {
				if k != 896 {
					continue
				}
				cases = []uint32{128, 192}
			}
			for _, m := range cases {
				t.Run(fmt.Sprint(p.name, "/", k, "/", m), func(t *testing.T) {
					const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000

					groups := k / 32
					n := p.width * 2
					if folded {
						n = 2
					}
					if cross {
						n = p.width
					}
					if p.width == 1 {
						n = 1
					}
					weight := func(r, j uint32) uint32 { return (r*5 + j*3 + j/9 + r/23) & 15 }
					x := func(a, j uint32) float32 { return float32(int((a*5+j*17+j/31)%67)-33) / 64 }
					scale := func(r, g uint32) float32 { return float32(int((r*11+g*3)%27)-13) / 32 }
					out := map[uint32]uint32{}
					for id := range uint32(64) {
						first := H + id/16*64
						u := []uint32{m / 64, Y + id/16*64, first, first + 1024, X, 4, 4, n / p.width, 4 * k * p.width, 4 * m * p.width, groups, 1, 1, k * 40, k * 40, 0, 0, 4 * m}
						if cross {
							// Test both the middle group and the two ordinary groups.
							u[6] = 0
							if m == 192 && id%2 == 0 {
								u[6] = 4608 * k * 5 / 8
							}
						}
						mem := map[uint32]uint32{}
						for i, v := range u {
							mem[U+uint32(i)*4] = v
						}
						for a := range n {
							for j := range k {
								if folded {
									v := x(a, j)
									if j%8 >= 4 {
										v /= 16
									}
									mem[X+4*((j+j/32)*2+a)] = math.Float32bits(v)
									addr := X + 4*((j/32*33+32)*2+a)
									mem[addr] = math.Float32bits(math.Float32frombits(mem[addr]) + 8*x(a, j))
								} else {
									mem[X+4*((a/p.width)*k*p.width+j*p.width+a%p.width)] = math.Float32bits(x(a, j))
								}
							}
						}
						for r := id; r < m; r += 64 {
							base := H
							if cross && r >= 64 {
								base += u[6]
							}
							for j := range k {
								pos := base + 1280*(r/64*groups+j/32) + 256*(j/8%4) + 4*(r%64)
								mem[pos] |= weight(r, j) << ((j%4)*8 + j%8/4*4)
							}
							for g := range groups {
								if half {
									mem[H+1280*(r/64*groups+(g&^1))+1024+4*(r%64)] |= floatAsHalf(scale(r, g)) << (g % 2 * 16)
								} else {
									mem[base+1280*(r/64*groups+g)+1024+4*(r%64)] = math.Float32bits(scale(r, g))
								}
							}
						}
						s := lane{uniform: U, id: id % 16, memory: mem, output: out}
						s.execute(code)
						wantReads := m / 64 * groups * 5 * n / p.width
						if half && p.width == 1 {
							wantReads = wantReads * 9 / 10
						}
						if len(s.requests) != int(wantReads) {
							t.Fatal("unexpected TMU reads")
						}
					}
					if len(out) != int(n*m) {
						t.Fatal("missing output")
					}
					for a := range n {
						for r := range m {
							var want float32
							for g := range groups {
								var sums [4]float32
								for j := g * 32; j < (g+1)*32; j++ {
									sums[j%4] += float32(int(weight(r, j))-8) * x(a, j)
								}
								want += ((sums[0] + sums[1]) + (sums[2] + sums[3])) * scale(r, g)
							}
							got, ok := out[Y+4*(a*m+r)]
							tol := 0.0
							if folded {
								tol = 0.0002 * (1 + math.Abs(float64(want)))
							}
							if !ok || !(math.Abs(float64(math.Float32frombits(got)-want)) <= tol) {
								t.Fatalf("a=%d r=%d got=%g want=%g", a, r, math.Float32frombits(got), want)
							}
						}
					}
				})
			}
		}
	}
}
