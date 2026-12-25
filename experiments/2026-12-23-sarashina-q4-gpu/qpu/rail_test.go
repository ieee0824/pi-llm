package qpu

import (
	"math"
	"slices"
	"testing"
)

// Verify the packed and ordinary three-position programs on identical
// signed activations, including extreme sums and nonempty final groups.
func TestQwenRail(t *testing.T) {
	rail := program(t, "gemv4qwenrail3")
	flow := program(t, "gemv4qwenflow3")
	const U, H, X, Y, T uint32 = 0x41000000, 0x42000000, 0x43000000, 0x44000000, 0x45000000
	var oldSteps, newSteps uint64
	for _, shape := range [][2]uint32{{768, 32}, {768, 64}, {4608, 896}, {768, 4864}} {
		m, k := shape[0], shape[1]
		groups := k / 32
		sample := func(g, j, a uint32) int {
			if g < 2 {
				if j != 3*a {
					return 0
				}
				if (g+a)%2 == 1 {
					return -4095
				}
				return 4095
			}
			z := int((g*17+j*43+j*g/7+31*a*j+17*a)%255) - 127
			return z
		}
		var count [2]int
		for id := range uint32(192) {
			mem := map[uint32]uint32{}
			start := id / 16 * 64
			for i, z := range []uint32{m / 768, Y + start, H + start, X, groups, m * 4} {
				mem[U+4*uint32(i)] = z
			}
			for g := range groups {
				x := X + 4*69*g
				p0, q0 := uint32(32768), uint32(32768)
				for j := range uint32(32) {
					a, b, c := sample(g, j, 0), sample(g, j, 1), sample(g, j, 2)
					v := 128 - (b & 63)
					u := v + (b >> 6) + 2
					p, q := uint32(a+(u<<16)), uint32(c+(v<<16))
					mem[x+8*j] = p
					mem[x+8*j+4] = q
					p0 -= 8 * p
					q0 -= 8 * q
					for z := range uint32(3) {
						mem[T+((g*32+j)*3+z)*4] = math.Float32bits(float32(sample(g, j, z)) * float32(z+1) / 128)
					}
				}
				mem[x+256] = p0
				mem[x+260] = q0
				for z := range uint32(3) {
					mem[x+264+4*z] = math.Float32bits(float32(z+1) / 128)
				}
			}
			want := make(map[uint32]float32)
			for slot := range m / 192 {
				r := slot*192 + id
				for g := range groups {
					base := H + ((slot/4*groups+g)*5*768+slot%4*192+id)*4
					var dot [3]int
					for j := range uint32(32) {
						code := (r*23 + g*7 + j*11 + r*j/19 + g*j/3) % 16
						if g < 2 {
							code = slot % 2 * 15
						}
						mem[base+j/8*3072] |= code << ((j%4)*8 + (j/4%2)*4)
						for a := range uint32(3) {
							dot[a] += (int(code) - 8) * sample(g, j, a)
						}
					}
					scale := float32(int((r+g)%7)-3) / 256
					mem[base+4*3072] = math.Float32bits(scale)
					for a := range uint32(3) {
						want[Y+4*(r+a*m)] += float32(dot[a]) * float32(a+1) / 128 * scale
					}
				}
			}
			run := func(code []instruction, addr uint32, exact bool) (int, []uint32) {
				mem[U+12] = addr
				l := lane{id: id % 16, uniform: U, deep: true, memory: mem, output: map[uint32]uint32{}}
				steps, _ := l.execute(code)
				if len(l.output) != len(want) || len(l.requests) != int(m/192*5*groups) || l.queued != 0 {
					t.Fatal("transactions")
				}
				for ptr, ref := range want {
					v, ok := l.output[ptr]
					value := math.Float32frombits(v)
					tol := 0.0
					if !exact {
						tol = .0002 * (1 + math.Abs(float64(ref)))
					}
					if !ok || !(math.Abs(float64(ref-value)) <= tol) {
						t.Fatalf("exact=%v m=%d k=%d id=%d addr=%x got=%g want=%g", exact, m, k, id, ptr, value, ref)
					}
				}
				return steps, l.requests
			}
			a, one := run(rail, X, true)
			b, two := run(flow, T, false)
			if !slices.Equal(one, two) {
				t.Fatal("TMU request order changed")
			}
			if id == 0 {
				count = [2]int{b, a}
			} else if count != [2]int{b, a} {
				t.Fatal("non-uniform branch")
			}
		}
		t.Logf("m=%d k=%d flow3=%d rail3=%d", m, k, count[0], count[1])
		if k >= 896 {
			n := uint64(24)
			if k == 896 {
				n *= 2
			}
			oldSteps += n * uint64(count[0])
			newSteps += n * uint64(count[1])
		}
	}
	// Four cycles per issued SIMD16 instruction on each of 12 workers.
	t.Logf("24 layers main panels: flow3=%d rail3=%d %.3f%% saved, issue-only at 300MHz %.3f -> %.3f ms", oldSteps, newSteps, 100*(1-float64(newSteps)/float64(oldSteps)), float64(oldSteps)/75000, float64(newSteps)/75000)
	if newSteps >= oldSteps {
		t.Fatal("issue cost")
	}
}
