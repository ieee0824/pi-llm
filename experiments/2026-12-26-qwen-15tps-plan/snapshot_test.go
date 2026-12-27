//go:build ignore

// Feed the register writes issued by the ARM1176 code into the VC4
// interpreter. Do not construct the candidate uniforms from the oracle.
package qpu

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	goal        = "../../qwen-goal/"
	kDown       = 4864
	mainDown    = 768
	tailDown    = 128
	downRows    = mainDown + tailDown
	weightWords = downRows * kDown / 32 * 5
)

type qprogram struct {
	name string
	code []instruction
}

// Extract machine words by symbol. The test and deployment binaries
// have different load addresses but must contain identical programs.
func queuePrograms(t *testing.T, path string) map[uint32]qprogram {
	t.Helper()
	f, err := elf.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	syms, err := f.Symbols()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{"q_code4": "hi", "q_cross2": "edge2", "q_first_down": "firstdown", "q_last_down": "lastdown", "q_start_down": "startdown", "q_resume_down": "resumedown"}
	out := map[uint32]qprogram{}
	for _, s := range syms {
		short, ok := names[s.Name]
		if !ok {
			continue
		}
		sec := f.Sections[s.Section]
		if s.Size == 0 || s.Size%8 != 0 || s.Size > 4096 || s.Value < sec.Addr || s.Value+s.Size > sec.Addr+sec.Size {
			t.Fatal(path, s)
		}
		b := make([]byte, s.Size)
		if _, err := sec.ReadAt(b, int64(s.Value-sec.Addr)); err != nil {
			t.Fatal(err)
		}
		words := make([]instruction, 0, s.Size/8)
		for len(b) > 0 {
			words = append(words, instruction{lo: q.LE.Uint32(b), hi: q.LE.Uint32(b[4:])})
			b = b[8:]
		}
		if !slices.Equal(words, program(t, "gemv4qwen"+short)) {
			t.Fatal("mismatched linked VC4 program", path, s.Name)
		}
		out[uint32(s.Value)|0x40000000] = qprogram{s.Name, words}
	}
	if len(out) != len(names) {
		t.Fatal("missing program", path)
	}
	return out
}

type capture struct {
	result, input, weights uint32
	activation             []uint32
	uniforms               [12]uint32
	programs               [12]qprogram
	args                   [12][18]uint32
}

func frames(t *testing.T, dir string) []capture {
	t.Helper()
	progs := queuePrograms(t, goal+dir+"/chain.elf")
	stream, err := os.ReadFile(goal + dir + "/calls.hex")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := hex.DecodeString(string(bytes.Join(bytes.Fields(stream), nil)))
	if err != nil || len(raw)%4 != 0 {
		t.Fatal("malformed snapshot", err)
	}
	get := func() uint32 {
		if len(raw) < 4 {
			t.Fatal("truncated snapshot")
		}
		x := binary.BigEndian.Uint32(raw)
		raw = raw[4:]
		return x
	}
	seq := make([]capture, 4*q.L)
	for i := range seq {
		c := &seq[i]
		n := 1 + i/2%2
		if get() != 0x51505541 || get() != uint32(i/4) || get() != uint32(n) || get() != uint32(i%2) {
			t.Fatal("queue order", i)
		}
		c.result, c.input = get(), get()
		words := int(get())
		c.weights = get()
		u, stride := get(), get()
		size := n * kDown
		if i%4 == 3 {
			size += 2 * kDown / 32
		}
		if words != size || stride != 128 || c.weights != 0x85010000 || u>>30 != 1 || c.result>>30 != 1 || c.input>>30 != 1 {
			t.Fatal("queue layout", i)
		}
		for j := range 12 {
			c.uniforms[j] = get()
			if c.uniforms[j] != u+uint32(j)*stride {
				t.Fatal("unexpected uniform address", i, j)
			}
		}
		for j := range 12 {
			c.programs[j] = progs[get()]
			if c.programs[j].code == nil {
				t.Fatal("missing PC", i, j)
			}
		}
		for j := range 12 {
			for a := range 18 {
				c.args[j][a] = get()
			}
		}
		c.activation = make([]uint32, words)
		for k := range words {
			c.activation[k] = get()
		}
	}
	if len(raw) != 0 {
		t.Fatal("trailing queues")
	}
	return seq
}

// Apply the deployed weight permutation independently of the descriptors.
// The 768 main rows are interleaved together, the last two strips separately.
func putDownWeights(d *payload, l int, base uint32, mem map[uint32]uint32) {
	w := d.matrix(l, 2)
	for row := range downRows {
		pitch, start := mainDown, 0
		if row >= mainDown {
			pitch, start = 64, row&^63
		}
		for g := range kDown / 32 {
			for z := range 5 {
				at := start*(5*kDown/32) + (5*g+z)*pitch + (row - start)
				src := w.Off + (row/16)*8*kDown + (4*g+z)*64 + (row%16)*4
				if z == 4 {
					src = w.Scales + 4*(row*(kDown/32)+g)
				}
				mem[base+4*uint32(at)] = q.LE.Uint32(d.b[src:])
			}
		}
	}
}

// Reference: unsplit production dot and native suffix strip, with fresh
// uniforms and no seeds. Position count and result strides are independent
// of the captured descriptors.
func originalDown(t *testing.T, d *payload, l, n int) []uint32 {
	x := d.x[l][2]
	body := []string{"flow1", "fold2"}[n-1]
	edge := []string{"hi", "edge2"}[n-1]
	base := mode{name: body, code: program(t, "gemv4qwen"+body), contiguous: true}
	tail := mode{name: edge, code: program(t, "gemv4qwen"+edge)}
	out := make([]uint32, downRows*n)
	for id := range 192 {
		f := fixture(d.b, d.matrix(l, 2), mainDown, id, n, x, n == 2, false, false, false, false)
		got, _ := executeRow(t, f, base, id)
		for j, v := range got {
			out[id+(j/n)*192+(j%n)*mainDown] = v
		}
		if id >= tailDown {
			continue
		}
		f = suffix(d, l, 2, id)
		if n == 1 {
			f.mem[U+4] = Y + 4*uint32(mainDown+id/16*16)
			f.mem[U+32] = 4 * kDown
			f.mem[U+36] = 4 * tailDown
			f.results = []uint32{Y + 4*uint32(mainDown+id)}
			start := f.mem[U+16]
			for j := range kDown {
				f.mem[start+uint32(j*4)] = math.Float32bits(x[j])
			}
		}
		got, _ = executeRow(t, f, tail, id)
		for j, v := range got {
			out[n*mainDown+id+j*tailDown] = v
		}
	}
	return out
}

func TestSnapshot(t *testing.T) {
	// A passing check on a corrupted selector would invalidate the test.
	bad := frames(t, "dispatch-snapshotold")
	good := frames(t, "dispatch-snapshot")
	errors := 0
	for k, c := range good {
		for j, pr := range c.programs {
			want := []string{"q_first_down", "q_last_down", "q_start_down", "q_resume_down"}[k%4]
			if k%2 == 0 && j < 8 {
				want = []string{"q_code4", "q_cross2"}[k/2%2]
			}
			if pr.name != want {
				t.Fatalf("L%d job=%d worker=%d %s want %s", k/4, k%4, j, pr.name, want)
			}
			broken := bad[k].programs[j].name
			if broken != want {
				if k%4 != 0 || j >= 8 || broken != "q_first_down" {
					t.Fatal("unexpected defect", k, j)
				}
				errors++
			}
		}
	}
	if errors != 8*q.L {
		t.Fatal("negative control", errors)
	}
	fmt.Printf("negative control wrong addresses=%d, corrected=0\n", errors)
	for _, v := range []string{"staged3", "passo2", "passadd2", "turnadd2", "joinpass", "joinpassr", "joinadd", "joinaddr", "jointurn", "jointurnr"} {
		queuePrograms(t, goal+v+"/kernel.elf")
	}
	d := readPayload(t)
	totals := [2]int{}
	reads, seeds := 0, 0
	for l := range q.L {
		if os.Getenv("QUICK") == "yes" && l >= 2 {
			break
		}
		for n := 1; n <= 2; n++ {
			first := 4*l + 2*(n-1)
			ref := originalDown(t, d, l, n)
			y := good[first].result
			mem := make(map[uint32]uint32, weightWords+22000)
			putDownWeights(d, l, good[first].weights, mem)
			if len(mem) != weightWords {
				t.Fatal("incomplete weights")
			}
			used := make([]bool, weightWords)
			seenSeed := make([]bool, n*mainDown)
			for phase := range 2 {
				c := good[first+phase]
				if y != c.result {
					t.Fatal("shifted output")
				}
				// Publish only this phase's activation and actual uniforms.
				for i, v := range c.activation {
					mem[c.input+uint32(4*i)] = v
				}
				writes := map[uint32]uint32{}
				for j, p := range c.programs {
					for i, v := range c.args[j] {
						mem[c.uniforms[j]+4*uint32(i)] = v
					}
					for id := range 16 {
						s := lane{deep: true, limit: 4, uniform: c.uniforms[j], id: uint32(id), memory: mem, output: map[uint32]uint32{}}
						count = costs{}
						steps, _ := s.execute(p.code)
						if steps != count.steps || len(s.requests) != count.tmu {
							t.Fatal("instruction count")
						}
						for _, a := range s.requests {
							iw := (a - c.weights) / 4
							iz := (a-y)/4 - uint32(len(ref))
							switch {
							case a%4 != 0:
								t.Fatal("unaligned read")
							case iw < weightWords && !used[iw]:
								used[iw] = true
								reads++
							case phase == 1 && iz < uint32(len(seenSeed)) && !seenSeed[iz]:
								seenSeed[iz] = true
								seeds++
							default:
								t.Fatalf("unexpected read L%d n%d pass%d %08x", l, n, phase, a)
							}
						}
						for addr, v := range s.output {
							i := int((addr - y) / 4)
							_, dup := writes[addr]
							if addr%4 != 0 || dup || v&0x7f800000 == 0x7f800000 ||
								(phase == 0 && (i < mainDown*n || i >= (downRows+mainDown)*n)) ||
								(phase == 1 && i >= mainDown*n) {
								t.Fatalf("bad output L%d n%d pass%d index=%d", l, n, phase, i)
							}
							writes[addr] = v
						}
					}
					for i := range c.args[j] {
						delete(mem, c.uniforms[j]+4*uint32(i))
					}
				}
				for i := range c.activation {
					delete(mem, c.input+uint32(4*i))
				}
				if len(writes) != []int{downRows, mainDown}[phase]*n {
					t.Fatal("incomplete stores", phase, len(writes))
				}
				for addr, v := range writes {
					mem[addr] = v
				}
			}
			if slices.Contains(used, false) || slices.Contains(seenSeed, false) {
				t.Fatal("missing weight or seed")
			}
			for i, want := range ref {
				if got, ok := mem[y+uint32(4*i)]; !ok || got != want {
					t.Fatalf("L%d width%d row%d got=%08x want=%08x", l, n, i, got, want)
				}
			}
			totals[n-1] += len(ref)
		}
	}
	fmt.Printf("linked=10 programs=6 single=%d pair=%d weight_reads=%d seed_reads=%d mismatches=0\n", totals[0], totals[1], reads, seeds)
}
