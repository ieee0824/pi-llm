package qpu

import (
	"fmt"
	"testing"
)

// Counts include the slowest bundle in each synchronous dispatch. No
// memory stalls, scheduling bubbles, ARM work or DMA latency are priced.
func TestQwenCycleBudget(t *testing.T) {
	type tile struct{ m, k, count int }
	for _, p := range []struct {
		name  string
		width int
	}{{"gemv4qwen", 1}, {"gemv4qwenhi", 1}, {"gemv4qwensum", 1}, {"gemv4qwenhalf", 1}, {"gemv4qwenpair", 2}, {"gemv4qwenquad", 4}} {
		t.Run(p.name, func(t *testing.T) {
			code := program(t, p.name)
			shapes := []tile{{1152, 896, 24}, {896, 896, 24}, {2432, 896, 96}, {896, 4864, 24}, {3840, 896, 39}, {2176, 896, 1}}
			if p.width == 1 {
				shapes[0] = tile{768, 896, 24}
				shapes = append(shapes, tile{384, 896, 24})
			}
			var longest, total, head, coeff int
			for _, shape := range shapes {
				m, k, w := shape.m, shape.k, p.width
				workers := min(12, m/16)
				extra := m / 16 % workers
				for delta := 0; delta < 2; delta++ {
					copies := workers - extra
					if delta == 1 {
						copies = extra
					}
					if copies == 0 {
						continue
					}
					n := m/16/workers + delta
					const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
					u := []uint32{uint32(n), Y, H, H + 1024, X, 4, 4, 1, uint32(4 * k * w), uint32(4 * m * w), uint32(k / 32), 1, 1, uint32(40 * k), uint32(40 * k), 0, 0, uint32(4 * m)}
					mem := map[uint32]uint32{}
					for i, v := range u {
						mem[U+uint32(i)*4] = v
					}
					floats := k * w
					if p.name == "gemv4qwensum" {
						floats += k / 32
					}
					for i := range floats {
						mem[X+uint32(i*4)] = 0
					}
					for i := range n * k / 32 * 5 {
						mem[H+uint32(i*256)] = 0
					}
					s := lane{memory: mem, uniform: U, output: map[uint32]uint32{}}
					steps, _ := s.execute(code)
					if len(s.output) != n*w || s.queued != 0 {
						t.Fatal("invalid bundle")
					}
					cycles := 4 * steps * shape.count
					total += cycles * copies
					if (extra == 0 && delta == 0) || delta == 1 {
						longest += cycles
						if m >= 2176 && m != 2432 {
							head += cycles
						}
					}
					coeff += copies * n * 16 * k * shape.count
					t.Logf("m=%d k=%d busiest=%d workers=%d steps=%d", m, k, n, copies, steps)
				}
			}
			if coeff != 493961216 {
				t.Fatal(fmt.Sprint("wrong Qwen weight count ", coeff))
			}
			t.Logf("width=%d cycles=%d ideal_all_ms=%.3f ideal_critical_ms=%.3f body_ms=%.3f head_ms=%.3f critical_per_position_ms=%.3f", p.width, total, float64(total)/3.6e6, float64(longest)/3e5, float64(longest-head)/3e5, float64(head)/3e5, float64(longest)/3e5/float64(p.width))
		})
	}
}
