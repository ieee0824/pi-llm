package qpu

import (
	"fmt"
	"hash/crc32"
	"math"
	"math/rand/v2"
	"os"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The emulator checks instruction ordering, memory addresses and arithmetic
// using Go FP32. Actual VC4 rounding and cache behavior require a board.
func centeredInput(x []float32) []float32 {
	out := make([]float32, 0, len(x)+len(x)/32)
	for g := 0; g < len(x); g += 32 {
		var v [32]float32
		copy(v[:], x[g:g+32])
		out = append(out, v[:]...)
		for n := 16; n > 0; n /= 2 {
			for i := range n {
				v[i] += v[i+n]
			}
		}
		out = append(out, 8*v[0])
	}
	return out
}

// One row per strip and arbitrary code/scales. Source addresses absent
// from the map make unexpected reads (including a sixth fetch) fail.
func qwenRows(t *testing.T, code []instruction, center bool, laneID, strips int, x []float32, nibble func(r, j int) byte, scale func(r, g int) float32) []float32 {
	t.Helper()
	const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
	k := len(x)
	m := uint32(strips * 64)
	base := H + uint32(laneID/16*64)
	uniforms := []uint32{uint32(strips), Y + uint32(laneID/16*64), base, base + 1024, X, 4, 4, 1, uint32(4 * k), 4 * m, uint32(k / 32), 1, 1, uint32(40 * k), uint32(40 * k), 0, 0, 4 * m}
	mem := map[uint32]uint32{}
	for j, v := range uniforms {
		mem[U+uint32(j*4)] = v
	}
	input := x
	if center {
		input = centeredInput(x)
	}
	for j, v := range input {
		mem[X+uint32(j*4)] = math.Float32bits(v)
	}
	for row := range strips {
		for g := range k / 32 {
			addr := H + uint32((row*k/32+g)*1280+laneID*4)
			for j := range 32 {
				mem[addr+uint32(j/8*256)] |= uint32(nibble(row, g*32+j)) << (j%4*8 + j/4%2*4)
			}
			mem[addr+1024] = math.Float32bits(scale(row, g))
		}
	}
	s := lane{uniform: U, id: uint32(laneID % 16), memory: mem, output: map[uint32]uint32{}}
	s.execute(code)
	if s.uniform != X+uint32(len(input)*4) || len(s.requests) != 5*strips*k/32 || len(s.output) != strips {
		t.Fatalf("unexpected input or result size %x %d %d", s.uniform, len(s.requests), len(s.output))
	}
	y := make([]float32, strips)
	for i := range strips {
		b, ok := s.output[Y+uint32(laneID*4+i*256)]
		if !ok {
			t.Fatalf("output %d missing", i)
		}
		y[i] = math.Float32frombits(b)
	}
	return y
}

func TestQwenSingleProjections(t *testing.T) {
	base, hi, sum := program(t, "gemv4qwen"), program(t, "gemv4qwenhi"), program(t, "gemv4qwensum")
	for _, p := range []struct {
		code   []instruction
		name   string
		center bool
	}{{hi, "hi", false}, {sum, "sum", true}} {
		t.Run(p.name, func(t *testing.T) {
			scale := func(_, g int) float32 {
				if g == 0 {
					return 1
				}
				return -1
			}
			x := make([]float32, 64)
			for j := range x {
				x[j] = 1
				for lane := range 64 {
					nib := func(r, c int) byte { row := lane + 64*r; return byte((row + row/16*3 + 7*c + c/32) & 15) }
					y := qwenRows(t, p.code, p.center, lane, 2, x, nib, scale)
					for r, v := range y {
						if want := float32(int(nib(r, j))-8) * scale(r, j/32); v != want {
							t.Fatalf("lane=%d strip=%d j=%d want=%g got=%g", lane, r, j, want, v)
						}
					}
				}
				x[j] = 0
			}
		})
	}
	for _, k := range []int{64, 896, 4864} {
		t.Run(fmt.Sprint(k), func(t *testing.T) {
			gen := rand.New(rand.NewPCG(42, uint64(k)))
			var worst float32
			var diff, count int
			for lane := range 64 {
				n := 1 + lane%7
				x := make([]float32, k)
				w := make([]byte, k*n)
				v := make([]float32, k*n/32)
				for i := range x {
					x[i] = 2*gen.Float32() - 1
				}
				for i := range w {
					w[i] = byte(gen.Uint32() & 15)
				}
				for i := range v {
					v[i] = (gen.Float32() - .5) / 64
				}
				nib := func(r, j int) byte { return w[r*k+j] }
				scale := func(r, g int) float32 { return v[r*(k/32)+g] }
				a := qwenRows(t, base, false, lane, n, x, nib, scale)
				b := qwenRows(t, hi, false, lane, n, x, nib, scale)
				c := qwenRows(t, sum, true, lane, n, x, nib, scale)
				for i := range a {
					if math.Float32bits(a[i]) != math.Float32bits(b[i]) {
						t.Fatalf("high nibble changed output %g %g", a[i], b[i])
					}
					if a[i] != c[i] {
						diff++
					}
					count++
					rel := float32(math.Abs(float64(a[i]-c[i])) / (1 + math.Abs(float64(a[i]))))
					if !(rel <= 0.0002) {
						t.Fatalf("out of tolerance, %g %g", a[i], c[i])
					}
					worst = max(worst, rel)
				}
			}
			t.Logf("k=%d random_rows=%d hi_bitmatch=%d centered_changed=%d worst_rel=%.8g", k, count, count, diff, worst)
		})
	}
}

// Real QW41 projections used for the single-input GPU startup check.
// Dense prefill still selects the original pair and quad binaries.
func TestQwenProbeModel(t *testing.T) {
	path := os.Getenv("QWEN_VERIFY_MODEL")
	if path == "" {
		t.Skip("requires QWEN_VERIFY_MODEL")
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) != q.Size || crc32.ChecksumIEEE(b) != 0xbe34a60c {
		t.Fatalf("not QW41 C: %v", err)
	}
	all := map[string]q.Tensor{}
	for _, m := range q.Layout() {
		all[m.Key] = m
	}
	query := all[q.Layer(0, "self_attn.q_proj.weight")]
	down := all[q.Layer(0, "mlp.down_proj.weight")]
	head := all[q.Emb]
	base, hi, sum := program(t, "gemv4qwen"), program(t, "gemv4qwenhi"), program(t, "gemv4qwensum")
	for _, shape := range []struct {
		m            q.Tensor
		offset, rows int
	}{{query, 0, q.D + 2*q.KV}, {down, 0, q.D}, {head, 0, 3840}, {head, q.V - 2176, 2176}} {
		m, k := shape.m, shape.m.Cols
		x := make([]float32, k)
		for i := range x {
			x[i] = float32((i*71+i/13+31)%251)/128 - .9375
		}
		var worst, original float64
		checked, changed := 0, 0
		rows := func() []int {
			var a []int
			r := 0
			for worker := range 12 {
				bundles := shape.rows / 16 / 12
				if worker < shape.rows/16%12 {
					bundles++
				}
				first := r
				for range bundles {
					a = append(a, r+r/16%16)
					r += 16
				}
				a = append(a, first, r-1)
			}
			return a
		}()
		for _, r := range rows {
			index := shape.offset + r
			nib := func(_, j int) byte {
				pos := m.Off + index/16*k*8 + j/8*64 + index%16*4 + j%4
				return (b[pos] >> (j / 4 % 2 * 4)) & 15
			}
			scale := func(_, g int) float32 { return math.Float32frombits(q.LE.Uint32(b[m.Scales+4*(index*(k/32)+g):])) }
			var ref float64
			for i, xj := range x {
				ref += float64(float32(int(nib(0, i))-8)*scale(0, i/32)) * float64(xj)
			}
			want := float64(float32(ref))
			a := qwenRows(t, base, false, r%64, 1, x, nib, scale)[0]
			h := qwenRows(t, hi, false, r%64, 1, x, nib, scale)[0]
			c := qwenRows(t, sum, true, r%64, 1, x, nib, scale)[0]
			if math.Float32bits(a) != math.Float32bits(h) {
				t.Fatal("hi changed a projection")
			}
			if a != c {
				changed++
			}
			checked++
			rel := func(v float32) float64 { return math.Abs(float64(v)-want) / (1 + math.Abs(want)) }
			worst = max(worst, rel(c))
			original = max(original, rel(a))
			if !(worst <= .0002 && original <= .0002) {
				t.Fatalf("row %d got=%g want=%g", index, c, want)
			}
		}
		t.Logf("m=%d k=%d rows=%d hi_bitmatch=%d centered_changed=%d ref_worst=%.9g centered_worst=%.9g", shape.rows, k, checked, checked, changed, original, worst)
	}
}
