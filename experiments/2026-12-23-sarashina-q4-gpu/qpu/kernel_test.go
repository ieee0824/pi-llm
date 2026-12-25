// Instruction-level regression for gemv4.inc. Execute just the VC4 subset
// in this kernel on one lane at a time. Its branches are uniform. This is
// not a model of VC4 timing, caching, DMA synchronisation, denormals or
// hardware rounding. The board also checks its results against gemv.inc.
package qpu

import (
	"bufio"
	"fmt"
	"math"
	"math/bits"
	"os"
	"testing"
)

type instruction struct{ lo, hi uint32 }

func program(t *testing.T, name string) []instruction {
	t.Helper()
	f, e := os.Open("../../../ja/sarashina/" + name + ".inc")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	var code []instruction
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var ins instruction
		if n, e := fmt.Sscanf(sc.Text(), "0x%x, 0x%x", &ins.lo, &ins.hi); e != nil || n != 2 {
			t.Fatalf("instruction %d: %v", len(code), e)
		}
		code = append(code, ins)
	}
	if e := sc.Err(); e != nil {
		t.Fatal(e)
	}
	return code
}

type lane struct {
	r                                      [6]uint32
	a, b                                   [32]uint32
	fifo                                   [4]uint32
	deep                                   bool
	second                                 [4]uint32
	pending, limit                         int
	requests                               []uint32
	queued                                 int
	locked, zero, negative                 bool
	vpm                                    [16]uint32 // 8 groups x 2 positions in the largest FFN DMA, one mutex owner
	written, rows, start, gap, id, uniform uint32
	memory, output                         map[uint32]uint32
}

func (s *lane) load(p uint32) uint32 {
	v, ok := s.memory[p]
	if !ok {
		panic(fmt.Sprintf("out of range read %08x", p))
	}
	return v
}

func (s *lane) read(n uint32, b bool) uint32 {
	if n < 32 {
		if b {
			return s.b[n]
		}
		return s.a[n]
	}
	switch n {
	case 32:
		s.uniform += 4
		return s.load(s.uniform - 4)
	case 38:
		if !b {
			return s.id
		}
	case 39, 50:
		return 0
	case 51:
		if s.locked {
			panic("mutex acquired twice")
		}
		s.locked = true
		return 0
	}
	panic(fmt.Sprintf("unsupported read r%d, file b=%v", n, b))
}
func (s *lane) store(n, v uint32, b bool) {
	if n < 32 {
		if b {
			s.b[n] = v
		} else {
			s.a[n] = v
		}
		return
	}
	switch n {
	case 32, 33, 34, 35:
		s.r[n-32] = v
	case 37: // r5rep receives a constant literal or a uniform stride
		if !b || (v != 0x417f0001 && v != 0x3d800000 && v != 0xf0f0f0f0 && v != 0x0f0f0f0f && (v == 0 || v%64 != 0 || v > 768)) {
			panic("unsupported r5 broadcast")
		}
		s.r[5] = v
	case 39:
	case 40:
		s.uniform = v
	case 48:
		if !s.locked || s.written >= uint32(len(s.vpm)) {
			panic("unlocked or overflowing VPM")
		}
		s.vpm[s.written] = v
		s.written++
	case 49:
		if !s.locked {
			panic("unlocked DMA setup")
		}
		switch v >> 30 {
		case 0:
			if v != 0x1a00 || s.written != 0 {
				panic("unexpected horizontal VPM setup")
			}
		case 2:
			s.rows = v >> 23 & 127
			s.start = v >> 7 & 127
			if v&0x007fc07f != 0x104000 || s.rows < 1 || s.start+s.rows > uint32(len(s.vpm)) {
				panic("unexpected DMA store")
			}
		case 3:
			// Aligned 16-row strips, or the gap from one row of a
			// two-position output to the next. No horizontal pitch flag.
			if v&0xffff003f != 0xc0000000 || v&0xffff > 15360*4-64 {
				panic("unexpected DMA stride")
			}
			s.gap = v & 0xffff
		default:
			panic("unexpected DMA mode")
		}
	case 50:
		if !s.locked || s.rows == 0 || s.written != s.start+s.rows {
			panic("invalid VPM span")
		}
		for i := uint32(0); i < s.rows; i++ {
			off := v + s.id*4 + (64+s.gap)*i
			if _, ok := s.output[off]; ok {
				panic("duplicate store")
			}
			s.output[off] = s.vpm[s.start+i]
		}
		s.written = 0
		s.rows = 0
	case 51:
		if !s.locked {
			panic("mutex not held")
		}
		s.locked = false
	case 52: // Reciprocal and base-2 exponential, checked for delay by vc4asm.
		s.r[4] = math.Float32bits(1 / math.Float32frombits(v))
	case 54:
		s.r[4] = math.Float32bits(float32(math.Exp2(float64(math.Float32frombits(v)))))
	case 60:
		if s.pending >= s.limit {
			panic("too many TMU1 requests")
		}
		s.requests = append(s.requests, v)
		s.second[s.pending] = s.load(v)
		s.pending++
	case 56:
		if s.limit > 0 && s.queued >= s.limit {
			panic("too many TMU0 requests")
		}
		if s.queued >= len(s.fifo) || !s.deep && s.queued >= 3 {
			panic("too many TMU requests")
		}
		s.requests = append(s.requests, v)
		s.fifo[s.queued] = s.load(v)
		s.queued++
	default:
		panic(fmt.Sprintf("unsupported store %d", n))
	}
}
func (s *lane) cond(c uint32) bool {
	switch c {
	case 0:
		return false
	case 1:
		return true
	case 2:
		return s.zero
	case 3:
		return !s.zero
	case 4:
		return s.negative
	case 5:
		return !s.negative
	}
	panic("unsupported write condition")
}
func aluAdd(op, x, y uint32) uint32 {
	switch op {
	case 0:
		return 0
	case 1:
		return math.Float32bits(math.Float32frombits(x) + math.Float32frombits(y))
	case 2:
		return math.Float32bits(math.Float32frombits(x) - math.Float32frombits(y))
	case 3:
		return math.Float32bits(min(math.Float32frombits(x), math.Float32frombits(y)))
	case 4:
		return math.Float32bits(max(math.Float32frombits(x), math.Float32frombits(y)))
	case 17:
		return x << (y & 31)
	case 8:
		return math.Float32bits(float32(int32(y)))
	case 12:
		return x + y
	case 13:
		return x - y
	case 14:
		return x >> (y & 31)
	case 16:
		return bits.RotateLeft32(x, -int(y&31))
	case 20:
		return x & y
	case 21:
		return x | y
	case 22:
		return x ^ y
	}
	panic(fmt.Sprintf("unsupported add ALU op %d", op))
}
func aluMul(op, x, y uint32) uint32 {
	switch op {
	case 0:
		return 0
	case 1:
		return math.Float32bits(math.Float32frombits(x) * math.Float32frombits(y))
	case 2:
		return (x & 0xffffff) * (y & 0xffffff)
	case 4:
		if x == y {
			return x
		} // v8min x,x encodes a move
	case 7: // v8subs, saturated subtraction on four unsigned bytes
		var out uint32
		for shift := 0; shift < 32; shift += 8 {
			a, b := (x>>shift)&255, (y>>shift)&255
			if a > b {
				out |= (a - b) << shift
			}
		}
		return out
	}
	panic(fmt.Sprintf("unsupported mul ALU op %d", op))
}

// Count issued 64-bit words, including delay slots. Dual-issue words
// count once. The second count isolates Q4 subtract and integer-to-float.
func (s *lane) execute(code []instruction) (int, int) {
	pc, branch, destination, stop := 0, -1, 0, -1
	conversions := 0
	for step := 0; step < 8000000; step++ {
		if pc == stop {
			if s.locked || s.queued != 0 || s.pending != 0 || s.written != 0 {
				panic("unfinished transaction")
			}
			return step, conversions
		}
		if pc == branch {
			pc, branch = destination, -1
		}
		l, h := code[pc].lo, code[pc].hi
		if (l>>24&31 == 13 && h>>25&7 >= 4 && (l>>12&63) == 8) || (l>>24&31 == 8 && h>>28 == 1) {
			conversions++
		}
		pc++
		sig := h >> 28
		if sig == 15 {
			cond := (h >> 20) & 15
			if (cond != 3 && cond != 2 && cond != 15) || h&(3<<18) != 2<<18 || l%8 != 0 || branch != -1 {
				panic("expected relative branch")
			}
			if cond == 15 || s.cond(cond) {
				branch = pc + 3
				destination = branch + int(int32(l))/8
			}
			continue
		}
		s.issue(l, h, nil)
		switch sig {
		case 1, 13, 14:
		case 10:
			if s.queued == 0 {
				panic("empty TMU")
			}
			s.r[4] = s.fifo[0]
			copy(s.fifo[:], s.fifo[1:])
			s.queued--
		case 11:
			if s.pending == 0 {
				panic("empty TMU1")
			}
			s.r[4] = s.second[0]
			copy(s.second[:], s.second[1:])
			s.pending--
		case 3:
			stop = pc + 2
		default:
			panic(fmt.Sprintf("unexpected signal %d", sig))
		}
	}
	panic("kernel did not end")
}

func (s *lane) issue(l, h uint32, rot *[6]uint32) {
	sig := h >> 28
	swap := h&(1<<12) != 0
	var sum, product uint32
	if sig == 14 {
		if h>>25&7 != 0 {
			panic("expected simple load")
		}
		sum, product = l, l
	} else {
		a := s.read((l>>18)&63, false)
		b := (l >> 12) & 63
		if sig == 13 {
			if b == 32 {
				b = math.Float32bits(1)
			} else if b == 33 {
				b = math.Float32bits(2.0)
			} else if b >= 48 && rot != nil {
				b = 0
			} else if b >= 16 {
				panic("unexpected immediate")
			}
		} else {
			b = s.read(b, true)
		}
		if unpack := h >> 25 & 7; unpack != 0 {
			if unpack == 1 || unpack == 2 {
				half := a >> (16 * (unpack - 1)) & 65535
				switch {
				case h&(1<<24) != 0:
					panic("expected A halfword")
				case l>>24&31 == 8 && (l>>6)&7 == 6:
					a = uint32(int32(int16(half)))
				case l>>29 == 1 && l&7 == 6:
					a = halfAsFloat(half)
				default:
					panic("expected itof or fmul")
				}
			} else {
				if unpack < 4 || h&(1<<24) != 0 {
					panic("unsupported unpack")
				}
				a = a >> (8 * (unpack - 4)) & 255
				if (l>>29 == 1 && ((l>>3)&7 == 6 || l&7 == 6)) || ((l>>24&31 == 1 || l>>24&31 == 2) && ((l>>9)&7 == 6 || (l>>6)&7 == 6)) {

					// Three byte replicas. For n=0..15 this gives the
					// same products with 0x437f0001 as the board sweep.
					a = math.Float32bits(float32(a) * 0x1.0101p-8)
				}
			}
		}
		src := [8]uint32{s.r[0], s.r[1], s.r[2], s.r[3], s.r[4], s.r[5], a, b}
		sum = aluAdd(l>>24&31, src[l>>9&7], src[l>>6&7])
		if rot != nil {
			copy(src[:4], rot[:4])
		}
		product = aluMul(l>>29, src[l>>3&7], src[l&7])
	}
	if h>>20&15 != 0 {
		panic("unexpected packing")
	}
	if s.cond(h >> 17 & 7) {
		s.store(h>>6&63, sum, swap)
	}
	if s.cond(h >> 14 & 7) {
		s.store(h&63, product, !swap)
	}
	if h&(1<<13) != 0 {
		s.zero = sum == 0
		s.negative = int32(sum) < 0
	}
}

func TestQPU4(t *testing.T) {
	for _, p := range []struct {
		name  string
		width uint32
	}{
		{"gemv4", 1}, {"gemv4dual", 1}, {"gemv4pair", 2},
		{"gemv4look", 1}, {"gemv4lookpair", 2}, {"gemv4quad", 4},
		{"gemv4slot", 1}, {"gemv4fold", 1},
	} {
		t.Run(p.name, func(t *testing.T) {
			testProgram(t, program(t, p.name), p.width, p.name)
		})
	}
}

func testProgram(t *testing.T, code []instruction, width uint32, name string) {
	type config struct{ rows, k, group, batch, split uint32 }
	cases := []config{
		{48, 32, 32, 1, 0}, {48, 384, 512, 3, 16}, {48, 1280, 768, 3, 32},
		{48, 4096, 512, 1, 48}, {32, 1280, 32, 16, 16}, {48, 4096, 320, 1, 16},
	}
	if width > 1 {
		for n := uint32(2); n <= 16; n++ {
			cases = append(cases, config{48, 160, 64, n, n % 4 * 16})
		}
	}
	for _, tc := range cases {
		t.Run(fmt.Sprintf("%dx%d_g%d_n%d_cut%d", tc.rows, tc.k, tc.group, tc.batch, tc.split), func(t *testing.T) {
			m, k, g, n, cut := tc.rows, tc.k, tc.group, tc.batch, tc.split
			stride := (k + g - 1) / g
			const uniform, head, tail, scales, x, y uint32 = 0x41000000, 0x45000000, 0x58000000, 0x42400000, 0x42800000, 0x42c00000
			// Test data are exactly representable binary fractions. Build
			// from scalar coordinates, then compute a separate reference.
			weight := func(i, j uint32) uint32 { return (i*3 + j*7 + j/31 + i/13 + 11) & 15 }
			factor := func(i, b uint32) float32 { return float32(1+(i*11+b*3)%47) / 64 }
			input := func(at, j uint32) float32 { return float32(int((at*17+j*21+j/9)%67)-33) / 32 }
			mem, out := map[uint32]uint32{}, map[uint32]uint32{}
			first, jump, delta := head, uint32(0), uint32(0)
			if cut == 0 {
				first = tail
			} else if cut < m {
				jump = (m - cut) / 16
				delta = tail - head - cut*k/2
			}
			u := []uint32{m / 16, y, first, scales, x, 4, 4 * stride, n, 4 * k, 4 * m, stride, g / 32, (k - (stride-1)*g) / 32, k * 8, 64 * stride, jump, delta}
			live := n
			if width > 1 {
				n = (n + width - 1) / width * width
				u[7], u[8], u[9] = n/width, 4*width*k, 4*width*m
				u = append(u, 4*m)
			}
			for i, v := range u {
				mem[uniform+4*uint32(i)] = v
			}
			for i := range m {
				off := head + i/16*k*8
				if i >= cut {
					off = tail + (i-cut)/16*k*8
				}
				for j := range k {
					ptr := off + 4*(i%16) + 64*(j/8)
					mem[ptr] |= weight(i, j) << ((j%4)*8 + (j%8)/4*4)
				}
				for b := range stride {
					mem[scales+4*(i*stride+b)] = math.Float32bits(factor(i, b))
				}
			}
			for a := range n {
				for j := range k {
					pos := a*k + j
					if width > 1 {
						pos = (a/width)*(width*k) + width*j + a%width
					}
					mem[x+4*pos] = math.Float32bits(input(min(a, live-1), j))
				}
			}
			for id := range uint32(16) {
				s := lane{uniform: uniform, id: id, memory: mem, output: out}
				steps, conversions := s.execute(code)
				// Independent of the nested branch analysis in the Y timing
				// study. Use the actual lane trace, including partial groups.
				var expected uint32
				switch name {
				case "gemv4look":
					expected = 27 + u[0]*(10+u[7]*(18+23*stride+126*(k/32)))
					if conversions != int(2*u[0]*u[7]*k) {
						t.Fatalf("Q4 conversion instructions = %d, expected %d", conversions, 2*u[0]*u[7]*k)
					}
				case "gemv4lookpair":
					expected = 28 + u[0]*(10+u[7]*(25+34*stride+158*(k/32)))
				case "gemv4quad":
					expected = 28 + u[0]*(10+u[7]*(44+56*stride+222*(k/32)))
				}
				if expected != 0 && steps != int(expected) {
					t.Fatalf("issued %d, expected %d", steps, expected)
				}
				// Matching outputs alone can miss accidental read-ahead
				// across a group, the low/high split, or the final bundle.
				var j int
				checkRead := func(addr uint32) {
					t.Helper()
					if j >= len(s.requests) || s.requests[j] != addr {
						t.Fatalf("lane %d request %d/%d expected %08x", id, j, len(s.requests), addr)
					}
					j++
				}
				for row := id; row < m; row += 16 {
					base := head + row/16*k*8
					if row >= cut {
						base = tail + (row-cut)/16*k*8
					}
					for range u[7] {
						for group := range stride {
							for col := group * g; col < min(k, (group+1)*g); col += 8 {
								checkRead(base + 4*id + 64*(col/8))
							}
							checkRead(scales + 4*(row*stride+group))
						}
					}
				}
				if j != len(s.requests) {
					t.Fatalf("extra TMU requests: got %d expected %d", len(s.requests), j)
				}
			}
			if len(out) != int(n*m) {
				t.Fatalf("only %d writes", len(out))
			}
			for a := range n {
				for i := range m {
					var value float32
					for b := range stride {
						var acc [4]float32
						for j := b * g; j < min((b+1)*g, k); j++ {
							acc[j%4] += float32(int(weight(i, j))-8) * input(min(a, live-1), j)
						}
						value += ((acc[0] + acc[1]) + (acc[2] + acc[3])) * factor(i, b)
					}
					got, ok := out[y+4*(a*m+i)]
					if !ok || math.Float32bits(value) != got {
						t.Fatalf("batch %d row %d expected %v got %v", a, i, value, math.Float32frombits(got))
					}
				}
			}
		})
	}
}

// QW41 C uses finite normal scale factors. Tests include zero.
func halfAsFloat(h uint32) uint32 {
	exp := h >> 10 & 31
	if h&0x7fff == 0 {
		return h << 16
	}
	if exp == 0 || exp == 31 {
		panic("non-normal FP16 scale")
	}
	return (h&32768)<<16 | (exp+112)<<23 | (h&1023)<<13
}
func floatAsHalf(x float32) uint32 {
	bits := math.Float32bits(x) + 4096
	if x == 0 {
		return 0
	}
	if e := bits >> 23 & 255; e < 113 || e > 142 {
		panic("scale outside normal f16")
	}
	return (bits >> 16 & 0x8000) | (((bits >> 23 & 255) - 112) << 10) | (bits >> 13 & 1023)
}
