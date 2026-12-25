package qpu

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// Generate only the addressable memory of one physical lane. There
// are two blocks to exercise both the slot increment and the wrap.
func TestQwenPlane(t *testing.T) {
	for _, mode := range []struct {
		name    string
		width   uint32
		prefill bool
	}{
		{"plane1", 1, false}, {"plane2", 2, false}, {"planepair", 2, true}, {"planequad", 4, true}, {"sixloop", 2, false}, {"six1", 1, false}, {"six2", 2, false}, {"sixpair", 2, true}, {"sixquad", 4, true}, {"flow1", 1, false}, {"flow3", 3, false}, {"flow2", 2, false}, {"fast1", 1, false}, {"fast2", 2, false}, {"four1", 1, false}, {"four2", 2, false},
		{"duo01", 1, false}, {"duo02", 2, false}, {"duo11", 1, false}, {"duo12", 2, false}, {"duo21", 1, false}, {"duo22", 2, false},
		{"stream1", 1, false}, {"stream2", 2, false},
		{"twin1", 1, false}, {"twin2", 2, false},
		{"eight1", 1, false}, {"eight2", 2, false},
		{"issue1", 1, false}, {"issue2", 2, false}, {"spread2", 2, false},
		{"carry2", 2, false}, {"scatter2", 2, false},
		{"channel1", 1, false}, {"channel2", 2, false}, {"zip2", 2, false},
		{"factor1", 1, false}, {"factor2", 2, false},
		{"three1", 1, false}, {"three2", 2, false}, {"threepair", 2, true}, {"threequad", 4, true},
	} {
		code := program(t, "gemv4qwen"+mode.name)
		limit := 0
		folded := strings.HasPrefix(mode.name, "factor")
		const extra uint32 = 0x4d000000
		if strings.HasPrefix(mode.name, "channel") || folded || mode.name == "zip2" {
			limit = 4
		}
		if mode.name[0] == 'd' {
			limit = 2 + int(mode.name[3]-'0')
		}
		raw := mode.prefill || mode.name[0] != 'p'
		for _, k := range []uint32{64, 896, 4864} {
			t.Run(fmt.Sprint(mode.name, "/", k), func(t *testing.T) {
				const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
				blocks := uint32(2)
				adjacent := strings.HasPrefix(mode.name, "eight")
				if adjacent {
					if k != 896 {
						return
					}
					blocks = 3
				}
				twin := strings.HasPrefix(mode.name, "twin")
				slots := uint32(4)
				if twin || adjacent {
					slots = 8
				} else if strings.HasPrefix(mode.name, "six") {
					slots = 6
				} else if strings.HasPrefix(mode.name, "three") {
					slots = 3
				}
				pitch := 192 * slots
				m := blocks * pitch
				if twin || adjacent {
					pitch /= 2
				}
				width := mode.width
				n := width
				if mode.prefill {
					n *= 2
				}
				input := func(a, j uint32) float32 { return float32(int((5*a+j*17+j/31)%67)-33) / 64 }
				weight := func(r, j uint32) uint32 { return (r*5 + j*3 + j/9 + r/23) & 15 }
				scale := func(r, g uint32) float32 { return float32(int((r*11+g*3)%27)-13) / 32 }
				for _, id := range []uint32{0, 7, 54, 111, 191} {
					mem, out := map[uint32]uint32{}, map[uint32]uint32{}
					groups := k / 32
					want := map[uint32]float32{}
					for a := range n {
						for g := range groups {
							var sum float32
							for j := range uint32(32) {
								x := input(a, g*32+j)
								if raw {
									mem[X+4*((a/width*k+32*g+j)*width+a%width)] = math.Float32bits(x)
								} else {
									sum += 8 * x
									if j%8 >= 4 {
										x /= 16
									}
									mem[X+4*((33*g+j)*width+a)] = math.Float32bits(x)
								}
							}
							if !raw {
								mem[X+4*((33*g+32)*width+a)] = math.Float32bits(sum)
							}
						}
						for slot := range slots * blocks {
							r := slot*192 + id
							for g := range groups {
								var dot [4]float32
								base := H + ((slot/slots*groups+g)*5*pitch+slot%slots*192+id)*4
								if adjacent {
									base = H + ((slot/4*groups+g)*5*pitch+slot%4*192+id)*4
								} else if twin {
									// Interleaved output, separate weights for each 4-slot half.
									base = H + slot%8/4*0x01000000 + ((slot/8*groups+g)*5*pitch+slot%4*192+id)*4
								}
								for j := range uint32(32) {
									i := 32*g + j
									w := weight(r, i)
									mem[base+4*pitch*(j/8)] |= w << ((j%4)*8 + (j/4%2)*4)
									dot[j%4] += (float32(w) - 8) * input(a, i)
								}
								if folded {
									at := extra + ((slot/4*groups+g)*384+(slot%4/2)*192+id)*4
									mem[at] |= floatAsHalf(scale(r, g)) << (16 * (slot % 2))
								} else {
									mem[base+16*pitch] = math.Float32bits(scale(r, g))
								}
								ix := r + a*m
								if mode.name == "zip2" {
									ix = r/768*1536 + a*768 + r%768
								}
								want[Y+4*ix] += ((dot[0] + dot[1]) + (dot[2] + dot[3])) * scale(r, g)
							}
						}
					}
					first := id / 16 * 64
					uniforms := []uint32{blocks, Y + first, H + first, X, groups, 4 * m}
					if adjacent {
						uniforms = append(uniforms, H+first+pitch*k*5/8)
					} else if twin {
						uniforms = append(uniforms, H+first+0x01000000)
					}
					if folded {
						uniforms = append(uniforms, extra+first)
					}
					if mode.prefill {
						uniforms = []uint32{slots * blocks, Y + first, H + first, H + first + 16*pitch, X, 4, k*(120*slots) - 768*(slots-1), n / width, width * k * 4, width * m * 4, groups, 1, 1, 768, 768, 0, 0, 4 * m}
					}
					for i, v := range uniforms {
						mem[U+uint32(i)*4] = v
					}
					s := lane{deep: limit > 0 || mode.name[0] == 'f' || slots >= 6 || strings.HasPrefix(mode.name, "issue") || mode.name == "spread2" || mode.name == "carry2" || mode.name == "scatter2", limit: limit, uniform: U, id: id % 16, memory: mem, output: out}
					s.execute(code)
					if strings.HasPrefix(mode.name, "channel") || folded {
						seen := map[uint32]bool{}
						for _, a := range s.requests {
							if seen[a] {
								t.Fatalf("duplicate word at %08x", a)
							}
							seen[a] = true
						}
					}
					reads := blocks * k / 32 * slots * 5 * n / width
					if folded {
						reads = blocks * k / 32 * 18
					}
					if len(out) != len(want) || len(s.requests) != int(reads) {
						t.Fatal("wrong transaction count")
					}
					for i, ref := range want {
						v, ok := out[i]
						tol := 0.
						if !mode.prefill {
							tol = 0.0002 * (1 + math.Abs(float64(ref)))
						}
						if !ok || !(math.Abs(float64(math.Float32frombits(v)-ref)) <= tol) {
							t.Fatalf("index %x: %g vs %g", i, math.Float32frombits(v), ref)
						}
					}
				}
			})
		}
	}
}
