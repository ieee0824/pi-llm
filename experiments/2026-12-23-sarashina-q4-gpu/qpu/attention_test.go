package qpu

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"
)

// The four-stage reduction rotates across the entire SIMD vector, so a
// lane-local model alone would miss a dropped group or a wrong operand.
// All branches and all access to the mutex must be uniform here.
func runAttention(code []instruction, mem map[uint32]uint32, u uint32) map[uint32]uint32 {
	var p [16]lane
	out := map[uint32]uint32{}
	for i := range p {
		p[i] = lane{uniform: u, id: uint32(i), memory: mem, output: out}
	}
	pc, branch, target, stop := 0, -1, 0, -1
	for step := 0; step < 1000000; step++ {
		if pc == stop {
			for i := range p {
				if p[i].locked || p[i].queued != 0 || p[i].written != 0 {
					panic("unfinished attention")
				}
			}
			return out
		}
		if pc == branch {
			pc, branch = target, -1
		}
		op := code[pc]
		l, h := op.lo, op.hi
		pc++
		sig := h >> 28
		if sig == 15 {
			cond := (h >> 20) & 15
			if (cond != 3 && cond != 2 && cond != 6 && cond != 15) || h&(3<<18) != 2<<18 || l%8 != 0 || branch != -1 {
				panic("unexpected branch")
			}
			for i := range p {
				if (cond == 2 || cond == 3) && p[0].zero != p[i].zero || cond == 6 && p[0].negative != p[i].negative {
					panic("nonuniform control")
				}
			}
			if cond == 15 || cond == 6 && p[0].negative || cond == 2 && p[0].zero || cond == 3 && !p[0].zero {
				branch = pc + 3
				target = branch + int(int32(l))/8
			}
			continue
		}
		var saved [16][6]uint32
		stepR := 0
		if n := l >> 12 & 63; sig == 13 && n >= 48 {
			stepR = int(n) - 48
			if stepR == 0 || l&7 > 3 || l>>3&7 > 3 {
				panic("indirect rotate")
			}
			for i := range p {
				saved[i] = p[i].r
			}
		}
		for i := range p {
			s := &p[i]
			var r *[6]uint32
			if stepR != 0 {
				r = &saved[(i+16-stepR)%16]
			}
			s.issue(l, h, r)
			switch sig {
			case 1, 13, 14:
			case 10:
				if s.queued == 0 {
					panic("empty TMU")
				}
				s.r[4] = s.fifo[0]
				copy(s.fifo[:], s.fifo[1:])
				s.queued--
			case 3:
				stop = pc + 2
			default:
				panic("unexpected signal")
			}
		}
	}
	panic("attention timeout")
}

func TestOnlineAttention(t *testing.T) {
	for _, name := range []string{"qwenattn", "qwenattnpipe", "qwenattnpart", "qwenattnlag0", "qwenattnlag8"} {
		t.Run(name, func(t *testing.T) { testOnlineAttention(t, program(t, name), name == "qwenattnpart") })
	}
}
func testOnlineAttention(t *testing.T, code []instruction, partial bool) {
	const U, Q, K, V, Y uint32 = 0x41000000, 0x42000000, 0x43000000, 0x44000000, 0x45000000
	for _, n := range []int{1, 2, 19, 127, 128, 513, 4096} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			mem := map[uint32]uint32{U: 3}
			expected := map[uint32]float64{}
			for job := range 3 {
				pos := max(1, n-job)
				delta := uint32(job) * 0x100000
				for j, x := range []uint32{uint32(pos), Q + delta, K + delta, V + delta, Y + delta} {
					mem[U+4*uint32(1+job*5+j)] = x
				}
				var query [64]float64
				for i := range query {
					val := float32((29*i+13*job)%57-28) / 16
					if job == 2 {
						val *= 12
					}
					mem[Q+delta+uint32(4*i)] = math.Float32bits(val)
					query[i] = float64(val)
				}
				scores := make([]float64, pos)
				peak := math.Inf(-1)
				for row := range pos {
					for j := range 64 {
						k := float32((row*29+11*j+19*job+row*j)%101-50) / 32
						v := float32((row*79+7*j+13*job+row*j)%119-59) / 32
						w := delta + uint32(row*128+j/2*4)
						mem[K+w] |= math.Float32bits(k) >> 16 << (j % 2 * 16)
						mem[V+w] |= math.Float32bits(v) >> 16 << (j % 2 * 16)
						scores[row] += query[j] * float64(k) / 8
					}
					peak = max(peak, scores[row])
				}
				total := 0.
				for j, v := range scores {
					scores[j] = math.Exp(v - peak)
					total += scores[j]
				}
				if partial {
					for k := uint32(0); k < 16; k++ {
						expected[Y+delta+(64+k)*4] = peak * math.Log2E
						expected[Y+delta+(80+k)*4] = total
					}
				}
				for row, p := range scores {
					for j := range 64 {
						dst := Y + delta + uint32(4*((j%2)*16+j/32*32+j%32/2))
						v := float64((row*79+7*j+13*job+row*j)%119-59) / 32
						expected[dst] += p / total * v
					}
				}
			}
			out := runAttention(code, mem, U)
			if len(out) != len(expected) {
				t.Fatal("length", len(out))
			}
			worst := 0.
			for pos, v := range expected {
				got, ok := out[pos]
				z := math.Float32frombits(got)
				err := math.Abs(float64(z) - v)
				tol := .0001
				if partial && (pos-Y)%0x100000 >= 64*4 {
					tol *= max(1, math.Abs(v))
				}
				if !ok || !(err <= tol) {
					t.Fatalf("addr=%x value=%g want=%g", pos, z, v)
				}
				worst = max(worst, err)
			}
			t.Logf("maximum absolute difference %.8g", worst)
		})
	}
}

// One active Q/K channel gives scores immediately either side of the
// base-2 limit. Values in every dimension differ by position. Cover a
// tie, a lagged maximum followed by another increase, a large downward
// step, and a new record both just before and at the end of the loop.
func TestLagThreshold(t *testing.T) {
	const U, Q, K, V, Y uint32 = 0x41000000, 0x42000000, 0x43000000, 0x44000000, 0x45000000
	for _, tag := range []string{"qwenattnlag0", "qwenattnlag8"} {
		code := program(t, tag)
		for _, keys := range [][]float32{{0, 0, 5.53125, 5.5625, -50, 0}, {0, 1, 2, 4, 5.5, 6, 7, 100, 100}, {-100, 100, 101}, {5, 4, 3, 2, 1, 0}, {0, -1, 0, 0, 9}} {
			mem := map[uint32]uint32{U: 1, U + 4: uint32(len(keys)), U + 8: Q, U + 12: K, U + 16: V, U + 20: Y}
			for i := range uint32(64) {
				mem[Q+4*i] = 0
			}
			mem[Q] = math.Float32bits(8)
			peak := slices.Max(keys)
			var denom float64
			var want [64]float64
			for i, key := range keys {
				offset := uint32(i) * 128
				if math.Float32bits(key)&65535 != 0 {
					t.Fatal("non-BF16 input")
				}
				a := math.Exp(float64(key - peak))
				denom += a
				for j := range 64 {
					p := offset + uint32(j/2)*4
					if j == 0 {
						mem[K+p] = math.Float32bits(key) >> 16
					} else {
						mem[K+p] |= 0
					}
					v := float32((7*j+i*13)%31-15) / 8
					mem[V+p] |= math.Float32bits(v) >> 16 << uint(16*(j%2))
					want[j] += a * float64(v)
				}
			}
			out := runAttention(code, mem, U)
			if len(out) != 64 {
				t.Fatalf("%s wrote %d", tag, len(out))
			}
			for j, x := range want {
				got := float64(math.Float32frombits(out[Y+uint32(4*((j%2)*16+j/32*32+j%32/2))]))
				if !(math.Abs(got-x/denom) < .0001) {
					t.Fatalf("%s keys=%v dim=%d got=%v want=%v", tag, keys, j, got, x/denom)
				}
			}
		}
	}
}

// A paired dispatch may end with an independent head from a different
// row. Its K/V pointers and length must be reloaded, even for one entry.
func TestAttentionDuo(t *testing.T) {
	pair, plain := program(t, "qwenattnduo"), program(t, "qwenattnpipe")
	triple := program(t, "qwenattntrio")
	const U, Q, K, V, Y uint32 = 0x41000000, 0x42000000, 0x43000000, 0x44000000, 0x45000000
	for _, n := range []int{1, 2, 3, 67, 129, 513, 4095} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			mem := make(map[uint32]uint32)
			for i := range uint32(3 * 64) {
				mem[Q+i*4] = math.Float32bits(float32(int(i*59%89)-44) / 16)
			}
			for g := range uint32(2) {
				for i := range uint32((n + int(g)) * 64) {
					off := g*0x100000 + 4*(i/2)
					shift := 16 * (i % 2)
					// Exactly representable BF16 values.
					mem[K+off] |= (math.Float32bits(float32(int((i*319+i/11+g*23)%151)-75)/8) >> 16) << shift
					mem[V+off] |= (math.Float32bits(float32(int((i*113+i/31+g*47)%97)-48)/16) >> 16) << shift
				}
			}
			job := func(i uint32) []uint32 {
				g := i / 2
				return []uint32{uint32(n) + g, Q + 256*i, K + g*0x100000, V + g*0x100000, Y + 256*i}
			}
			run := func(code []instruction, wire []uint32) map[uint32]uint32 {
				for j := range uint32(32) {
					delete(mem, U+4*j)
				}
				for j, u := range wire {
					mem[U+uint32(j)*4] = u
				}
				return runAttention(code, mem, U)
			}
			for _, length := range []int{n, n + 1} {
				job3 := func(i uint32) []uint32 {
					return []uint32{uint32(length), Q + i*256, K + 0x100000, V + 0x100000, Y + i*256}
				}
				req := append([]uint32{1}, job3(0)...)
				want := []uint32{3}
				for i := range uint32(3) {
					want = append(want, job3(i)...)
				}
				z, gold := run(triple, req), run(plain, want)
				if len(z) != 192 || !maps.Equal(z, gold) {
					t.Fatalf("triple mismatch length=%d got=%d expected=%d", length, len(z), len(gold))
				}
			}
			for kind := range 3 {
				var a, b []uint32
				switch kind {
				case 0:
					a = append([]uint32{0, 1}, job(2)...)
					b = a[1:]
				case 1:
					a = append(append([]uint32{1}, job(0)...), 0)
					b = append(append([]uint32{2}, job(0)...), job(1)...)
				case 2:
					a = append(append(append([]uint32{1}, job(0)...), 1, 1), job(2)...)
					b = append(append(append([]uint32{3}, job(0)...), job(1)...), job(2)...)
				}
				got, want := run(pair, a), run(plain, b)
				if !maps.Equal(run(triple, append([]uint32{0}, a...)), want) {
					t.Fatalf("embedded pair path %d", kind)
				}
				if len(got) != len(want) || len(got) != 64*(kind+1) {
					t.Fatalf("size %d / %d", len(got), len(want))
				}
				for addr, v := range want {
					if z, ok := got[addr]; !ok || z != v {
						t.Fatalf("path %d addr=%08x got=%08x want=%08x", kind, addr, z, v)
					}
				}
			}
		})
	}
}
