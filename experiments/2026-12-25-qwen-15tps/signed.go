//go:build qwact

package main

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

var weightCap = map[string][]int{}
var maxAll = 255

// Same codes in the on-disk QW41 file, before any read-only panel permutation.
// Only the main panels are candidates for integer dot products on VC4.
func limits(b []byte) {
	var count int
	var caps []int
	slots := map[string][]int{}
	for _, t := range q.Layout() {
		if !strings.Contains(t.Key, ".mlp.") {
			continue
		}
		name := strings.Replace(t.Key, ".up_proj.", ".gate_proj.", 1)
		ng := t.Cols / q.G
		sums := slots[name]
		if sums == nil {
			sums = make([]int, ng)
			slots[name] = sums
		}
		main := t.Rows / 768 * 768
		for row := 0; row < main; row += 16 {
			for g := 0; g < ng; g++ {
				for lane := range 16 {
					at := t.Off + row*t.Cols/2 + g*256 + lane*4
					total := 0
					for w := range 4 {
						for _, val := range b[at+w*64 : at+w*64+4] {
							hi, lo := int(val>>4)-8, int(val&15)-8
							total += max(hi, -hi) + max(lo, -lo)
						}
					}
					sums[g] = max(sums[g], total)
					count++
				}
			}
		}
	}
	var peak int
	for name, cols := range slots {
		weightCap[name] = make([]int, len(cols))
		for j, limit := range cols {
			cap := min(255, 32767/max(1, limit))
			if cap < 127 || limit*cap > 32767 {
				panic("bound")
			}
			maxAll = min(maxAll, cap)
			caps = append(caps, cap)
			peak = max(peak, limit)
			weightCap[name][j] = cap
		}
	}
	if count != q.L*(2*4608*q.D+768*q.F)/q.G || len(caps) != 4320 {
		panic("coverage")
	}
	slices.Sort(caps)
	fmt.Printf("groups=%d columns=%d max_weight_l1=%d global_cap=%d group_cap_p10=%d median=%d p90=%d max=%d\n", count, len(caps), peak, maxAll, caps[len(caps)/10], caps[len(caps)/2], caps[len(caps)*9/10], caps[len(caps)-1])
}

func qSigned(style string, x []float32, high bool, cap int) (z [32]int, scale float32) {
	var peak, sum float32
	var sums [8]float32
	for i, v := range x {
		a := max(v, -v)
		peak = max(peak, a)
		sums[i%8] += a
	}
	for stride := 4; stride > 0; stride /= 2 {
		for j := range stride {
			sums[j] += sums[j+stride]
		}
	}
	sum = sums[0]
	if peak == 0 {
		return
	}
	den, n := peak, float32(127)
	switch style {
	case "plain":
	case "global":
		n = float32(maxAll)
	case "column":
		n = float32(cap)
	case "l1", "low", "bounded":
		if style == "low" && high {
			break
		}
		den, n = sum, 4076
		if high || style == "bounded" {
			den = max(den, 16*peak)
		}
	default:
		panic(style)
	}
	inv := n / den
	scale = den / n
	ttl := 0
	for j, v := range x {
		a := int(math.RoundToEven(float64(v * inv)))
		ttl += max(a, -a)
		if (high && max(a, -a) > 255) || max(a, -a) > 4095 {
			panic("value")
		}
		z[j] = a
	}
	if (style == "l1" || style == "bounded" || style == "low") && ttl > 4095 {
		panic("abs sum")
	}
	return
}

// Each input word is the unsigned magnitude of a signed pair. One
// additional uniform flips just the negative nibbles of eight weights.
func signedTest() {
	rng := rand.New(rand.NewPCG(9223, 19))
	for t := range 100000 {
		var sum uint32 = 0x8000
		var exact [2]int
		var a, b [32]int
		if t < 16 {
			for i := range 32 {
				a[i], b[i] = 127, 127
				if t&1 != 0 {
					a[i] = -127
				}
				if t&2 != 0 {
					b[i] = -127
				}
				if t&4 != 0 {
					b[i] = 0
				}
			}
		} else if t < 32 {
			a[0] = 4095
			for i := range 16 {
				b[i] = 255
			}
			b[16] = 15
			if t&1 != 0 {
				a[0] = -4095
			}
			if t&2 != 0 {
				for i, v := range b {
					b[i] = -v
				}
			}
		} else {
			var x, y [32]float32
			for j := range x {
				x[j] = rng.Float32()*2 - 1
				y[j] = rng.Float32()*2 - 1
			}
			a, _ = qSigned("l1", x[:], false, 127)
			b, _ = qSigned("l1", y[:], true, 127)
		}
		for g := range 4 {
			var mask, codes uint32
			var mag [8]uint32
			for j := range mag {
				i := g*8 + j
				q0 := rng.IntN(16) - 8
				if t < 32 {
					q0 = -8
					if t&8 != 0 {
						q0 = 7
					}
				}
				shift := (j%4)*8 + (j/4)*4
				codes |= uint32(q0+8) << shift
				v := a[i] + 65536*b[i]
				if v < 0 {
					mask |= 15 << shift
					v = -v
					sum += uint32(v)
				}
				if v > 0xffffff {
					panic("signed magnitude overflow")
				}
				mag[j] = uint32(v)
				sum -= mag[j] << 3
				exact[0] += a[i] * q0
				exact[1] += b[i] * q0
			}
			codes ^= mask
			for j, v := range mag {
				sum += v * ((codes >> ((j%4)*8 + j/4*4)) & 15)
			}
		}
		got := [2]int{int(int16(sum ^ 0x8000)), int(int16(sum >> 16))}
		if got != exact {
			panic(fmt.Sprint(got, " vs ", exact))
		}
	}
	fmt.Println("signed_groups=100000 all exact including zero-high, mixed signs and sum=4095")
}

func bounded(mode, key string, v []float32) {
	caps := weightCap[key]
	if len(caps) == 0 {
		panic(key)
	}
	for i := 0; i < len(v); i += 32 {
		x := v[i : i+32]
		j := i / 32
		z, scale := qSigned(mode, x, j/len(caps)%2 == 1, caps[j%len(caps)])
		for k, b := range z {
			x[k] = float32(b) * scale
		}
	}
}
