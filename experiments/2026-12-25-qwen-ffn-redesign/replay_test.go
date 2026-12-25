//go:build ignore

// Invoked by replay.sh, sharing the existing VideoCore instruction interpreter.
package qpu

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type costs struct{ steps, tmu, unif, rewind, words, fpadd, fpmul, branches, stores int }

var count costs

func observe(l, h uint32) {
	count.steps++
	sig := h >> 28
	if sig == 15 {
		count.branches++
		return
	}
	if sig == 14 {
		return
	}
	if sig == 10 || sig == 11 {
		count.tmu++
	}
	if l>>18&63 == 32 || sig != 13 && l>>12&63 == 32 {
		count.unif++
	}
	if h>>6&63 == 50 || h&63 == 50 {
		count.stores++
	}
	if h>>6&63 == 40 || h&63 == 40 {
		count.rewind++
	}
	if a := l >> 24 & 31; a == 1 || a == 2 {
		count.fpadd++
	}
	if l>>29 == 1 {
		count.fpmul++
	}
	if h>>25&7 >= 4 {
		count.words++
	}
}

const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000

type mode struct {
	name       string
	contiguous bool
	nearest    bool
	prepared   bool
	code       []instruction
}
type data struct {
	mem              map[uint32]uint32
	weights, results []uint32
}

func fixture(b []byte, w q.Tensor, rows, id, n int, x []float32, prepared, nearest, contiguous, linear, wide bool) data {
	k := w.Cols
	f := data{mem: make(map[uint32]uint32, k*n+k/32*n+5*k/32*rows/192+6)}
	first := id / 16 * 64
	for i, p := range []int{rows / 768, int(Y) + first, int(H) + first, int(X), k / 32, 4 * rows} {
		f.mem[U+4*uint32(i)] = uint32(p)
	}
	off := X
	for g := 0; g < k; g += 32 {
		var sum [2]float32
		for j := range 32 {
			for a := range n {
				v := x[a*k+g+j]
				if j == 0 {
					sum[a] = v
				} else {
					if rtz && !nearest {
						sum[a] = math.Float32frombits(add32(math.Float32bits(sum[a]), math.Float32bits(v)))
					} else {
						sum[a] += v
					}
				}
				if prepared && j%8 >= 4 {
					v *= 1.0 / 16
				}
				f.mem[off] = math.Float32bits(v)
				off += 4
			}
		}
		if prepared {
			for a := range n {
				f.mem[off] = math.Float32bits(sum[a] * 8)
				off += 4
			}
		}
	}
	pitch := 768
	if wide {
		pitch = 1536
		f.mem[U] /= 2
	}
	if contiguous {
		pitch = 192
	}
	for row := id; row < rows; row += 192 {
		for a := range n {
			f.results = append(f.results, Y+4*uint32(a*rows+row))
		}
		for g := 0; g < k/32; g++ {
			base := H + 4*uint32((row/pitch*(k/32)+g)*pitch*5+row%pitch)
			if linear {
				// 4 adjacent groups by 4 slots, traversed tile-major.
				base = H + uint32(row/768*(480*k)+(g/4)*61440+
					(row/192%4)*15360+g%4*3840+row%192*4)
			}
			for w4 := range 5 {
				pos := base + 4*uint32(pitch*w4)
				origin := w.Off + (row/16)*8*k + (4*g+w4)*64 + row%16*4
				if w4 == 4 {
					origin = w.Scales + 4*(row*k/32+g)
				}
				f.mem[pos] = q.LE.Uint32(b[origin:])
				f.weights = append(f.weights, pos)
			}
		}
	}
	slices.Sort(f.weights)
	return f
}
func executeRow(t *testing.T, f data, prog mode, id int) ([]uint32, costs) {
	if prog.name == "octave2" {
		f.mem[U] /= 2
		f.mem[U+24] = f.mem[U+8] + 768*896*5/8
	}
	if prog.name == "warm2" {
		f.mem[U+24] = uint32(min(200, (id/16%5)*64))
	}
	s := lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: f.mem, output: map[uint32]uint32{}}
	count = costs{}
	steps, _ := s.execute(prog.code)
	if prog.name == "warm2" {
		groups := int(f.mem[U+16])
		k := 0
		for i, addr := range s.requests {
			var want uint32
			if i%21 == 5 {
				g := min((i/21)%groups+1, groups-1)
				want = X + uint32(g*264+4*(id%16)) + f.mem[U+24]
				f.weights = append(f.weights, want)
			} else {
				want = f.mem[U+8] + uint32(k*768+4*(id%16))
				k++
			}
			if addr != want {
				t.Fatalf("warm address i=%d have %x expected %x", i, addr, want)
			}
		}
		if len(s.requests) != int(f.mem[U])*groups*21 {
			t.Fatal("missing prefetch")
		}
		slices.Sort(f.weights)
	} else if prog.name == "octave2" {
		for i, addr := range s.requests {
			panel, word := (i/(40*28))*2+i/4%2, (i%(40*28))/8*4+i%4
			want := f.mem[U+8] + uint32(panel*768*896*5/8+word*768+4*(id%16))
			if addr != want {
				t.Fatalf("octave address i=%d have %x expected %x", i, addr, want)
			}
		}
	} else if strings.HasPrefix(prog.name, "tile") || strings.HasPrefix(prog.name, "roll") || strings.HasPrefix(prog.name, "oct") {
		g := int(f.mem[U+16])
		slots := 4
		if strings.HasPrefix(prog.name, "oct") {
			slots = 8
		}
		start := f.mem[U+8] + 4*uint32(id%16)
		for i, addr := range s.requests {
			panel, word := i/(5*slots*g), i%20
			slot, tile := (i/20)%slots, (i%(5*slots*g))/(20*slots)
			want := start + uint32((panel*g*5*slots+slot*g*5+tile*20+word)*768)
			if addr != want {
				t.Fatalf("tile address i=%d have %x expected %x", i, addr, want)
			}
		}
	} else if prog.contiguous || strings.HasPrefix(prog.name, "span") {
		for i := 1; i < len(s.requests); i++ {
			if s.requests[i] != s.requests[i-1]+768 {
				t.Fatalf("not contiguous %s offset %d", prog.name, i)
			}
		}
	}
	slices.Sort(s.requests)
	if !slices.Equal(f.weights, s.requests) || count.tmu != len(f.weights) || steps != count.steps {
		t.Fatalf("TMU or issue mismatch %s %+v", prog.name, count)
	}
	if len(f.results) != len(s.output) {
		t.Fatalf("wrong size %s %d/%d", prog.name, len(s.output), len(f.results))
	}
	got := make([]uint32, len(f.results))
	for i, addr := range f.results {
		v, ok := s.output[addr]
		if !ok || v&0x7f800000 == 0x7f800000 {
			t.Fatalf("%s %08x invalid result", prog.name, addr)
		}
		got[i] = v
	}
	return got, count
}

func TestByteMask(t *testing.T) {
	for b := range uint32(256) {
		x := b | ((255 - b) << 8) | ((b ^ 0xaa) << 16) | ((b ^ 0x55) << 24)
		if got := aluMul(7, x, x&0x0f0f0f0f); got != x&0xf0f0f0f0 {
			t.Fatalf("v8subs %08x: %08x", x, got)
		}
	}
}
func candidate(prefix string, n int) mode {
	m := mode{name: fmt.Sprintf("%s%d", prefix, n), prepared: true}
	switch prefix {
	case "span":
		m.prepared = n == 2
	case "penta":
		m.prepared = false
	case "warm", "octave":
		if n == 1 {
			m.name = "fold1"
		}
	case "fold", "fuse", "braid":
	default:
		m.contiguous = true
	}
	return m
}

func TestFFN(t *testing.T) {
	b, err := q.CheckFile("../../qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if err != nil {
		t.Fatal(err)
	}
	xb, err := os.ReadFile(inputName())
	if err != nil {
		t.Fatal(err)
	}
	weights := map[string]q.Tensor{}
	for _, w := range q.Layout() {
		weights[w.Key] = w
	}
	fmt.Println("FFN\twidth\tprogram\top\trows\tcols\tsteps_job\ttmu\tuniforms\trewinds\tbyte_ops\tfp_addsub\tfp_mul\tbranches\toutputs\tbit_mismatches\tcode_bytes")
	for n := 1; n <= 2; n++ {
		inputs := bytes.NewReader(xb)
		modes := []mode{{name: []string{"flow1", "issue2"}[n-1]}, {name: fmt.Sprintf("row%d", n), prepared: true}, {name: fmt.Sprintf("line%d", n), prepared: true}, {name: fmt.Sprintf("run%d", n), prepared: true}, {name: fmt.Sprintf("cont%d", n), prepared: true, contiguous: true}}
		if names := os.Getenv("FFN_COMPARE"); names != "" {
			modes = modes[:1]
			for _, name := range strings.Split(names, ",") {
				if name == "ahead" && n == 2 {
					name = "byte"
				}
				tag := fmt.Sprintf("%s%d", name, n)
				if !slices.ContainsFunc(modes, func(m mode) bool { return m.name == tag }) {
					modes = append(modes, candidate(name, n))
				}
			}
		} else if os.Getenv("FFN_FINAL") == "yes" {
			modes = slices.Concat(modes[:1], modes[3:])
		} else if rtz {
			modes = append(modes, mode{name: fmt.Sprintf("row%d", n), prepared: true, nearest: true})
		}
		var active [3][]mode
		for part := range active {
			active[part] = slices.Clone(modes)
			for i, p := range active[part] {
				if part == 2 && p.name == "span1" {
					p.name = "flow1"
				} else if part == 2 && (p.name == "octave2" || p.name == "span2") {
					p.name = "fold2"
				} else if part == 2 && strings.HasPrefix(p.name, "oct") {
					p.name = fmt.Sprintf("roll%d", n)
				}
				p.code = program(t, "gemv4qwen"+p.name)
				active[part][i] = p
			}
		}
		totals := make([][3]costs, len(modes))
		bad := make([][3]int, len(modes))
		outputs := [3]int{}
		for l := range q.L {
			for part, name := range []string{"gate", "up", "down"} {
				w := weights[q.Layer(l, "mlp."+name+"_proj.weight")]
				m := w.Rows / 768 * 768
				x := make([]float32, w.Cols*2)
				if err := binary.Read(inputs, binary.LittleEndian, x); err != nil {
					t.Fatal(err)
				}
				for id := range 192 {
					if os.Getenv("FFN_ALL") != "yes" && !(l == 0 || l == 23 || l == 11 && id == 191) {
						continue
					}
					if os.Getenv("FFN_ALL") != "yes" && id != 0 && id != 191 && id != 67 {
						continue
					}
					var ref []uint32
					for i, p := range active[part] {
						f := fixture(b, w, m, id, n, x, p.prepared, p.nearest, p.contiguous, strings.HasPrefix(p.name, "linear"), strings.HasPrefix(p.name, "span"))
						got, c := executeRow(t, f, p, id)
						if totals[i][part].steps != 0 && totals[i][part] != c {
							t.Fatal("input-dependent schedule")
						}
						totals[i][part] = c
						if i == 0 {
							ref = got
							outputs[part] += len(ref)
						}
						for j, v := range got {
							if v != ref[j] {
								bad[i][part]++
								if !p.nearest && bad[i][part] < 3 {
									t.Errorf("%s %s layer=%d lane=%d result=%d got %x expected %x", p.name, name, l, id, j, v, ref[j])
								}
							}
						}
					}
				}
			}
		}
		if inputs.Len() != 0 {
			t.Fatal("unexpected input bytes")
		}
		for i, p := range modes {
			if p.nearest {
				p.name += "_arm_rne"
			}
			for part, name := range []string{"gate", "up", "down"} {
				c := totals[i][part]
				w := weights[q.Layer(0, "mlp."+name+"_proj.weight")]
				fmt.Printf("FFN\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", n, p.name, name, w.Rows/768*768, w.Cols, c.steps, c.tmu, c.unif, c.rewind, c.words, c.fpadd, c.fpmul, c.branches, outputs[part], bad[i][part], 8*len(active[part][i].code))
			}
		}
	}
}
