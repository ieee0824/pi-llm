//go:build ignore

// Run via issue.sh with the project's VideoCore IV instruction interpreter.
package qpu

import (
	"bufio"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

type counts struct {
	issued, add, mul, both, fadd, fmul, cvt, branch, tmu, ldi, unpack int64
	rawAdd, rawMul, rawBoth                                           int64
}

var hist counts
var maxErr float64

func tally(l, h uint32) {
	hist.issued++
	switch h >> 28 {
	case 15:
		hist.branch++
		return
	case 14:
		hist.ldi++
		return
	case 10, 11:
		hist.tmu++
	}
	add, mul := (l>>24)&31, l>>29
	if add != 0 {
		hist.rawAdd++
	}
	if mul != 0 {
		hist.rawMul++
	}
	if add != 0 && mul != 0 {
		hist.rawBoth++
	}
	// mov -, mutex_acq and mov -, vw_wait are real reads but need
	// no ALU destination. Exclude discarded results unless they set flags.
	sf := h&(1<<13) != 0
	if !sf && ((h>>17)&7 == 0 || h>>6&63 == 39) {
		add = 0
	}
	if !(sf && add == 0) && ((h>>14)&7 == 0 || h&63 == 39) {
		mul = 0
	}
	if add != 0 {
		hist.add++
	}
	if mul != 0 {
		hist.mul++
	}
	if add != 0 && mul != 0 {
		hist.both++
	}
	if add == 1 || add == 2 {
		hist.fadd++
	}
	if mul == 1 {
		hist.fmul++
	}
	if add == 8 {
		hist.cvt++
	}
	if h>>25&7 >= 4 {
		hist.unpack++
	}
}

// Each of 12 workers has 16 lanes. The 4x192 row layout assigns equal
// work to every worker. Use two distinct binary-representable inputs so all output
// positions and every uniform/memory reference can be checked too.
func simulate(t *testing.T, code []instruction, n, k, m, w, id, fixture uint32) counts {
	const U, H, X, Y uint32 = 0x41000000, 0x45000000, 0x42000000, 0x43000000
	blocks, groups := m/768, k/32
	first := id / 16 * 64
	params := []uint32{blocks, Y + first, H + first, X, groups, 4 * m}
	if n > 2 {
		params = []uint32{blocks * 4, Y + first, H + first, H + first + 16*768, X, 4, k*480 - 3*768, n / w, 4 * k * w, 4 * m * w, groups, 1, 1, 768, 768, 0, 0, 4 * m}
	}
	mem := map[uint32]uint32{}
	for i, v := range params {
		mem[U+4*uint32(i)] = v
	}
	for a := range n {
		for j := range k {
			mem[X+4*((a/w*k+j)*w+a%w)] = math.Float32bits(float32(a+1) / 16)
		}
	}
	expected := map[uint32]uint32{}
	for slot := range blocks * 4 {
		q := uint32(9) + slot%2
		if fixture == 1 {
			q = uint32(7) - slot%2
		}
		for g := range groups {
			base := H + 4*((slot/4*groups+g)*5*768+slot%4*192+id)
			for j := range uint32(4) {
				mem[base+4*768*j] = q * 0x11111111
			}
			mem[base+16*768] = math.Float32bits(.25)
		}
		for a := range n {
			expected[Y+4*(a*m+slot*192+id)] = math.Float32bits(float32(int(q)-8) * float32(a+1) * float32(k) / 64)
		}
	}
	s := lane{deep: n <= 2, uniform: U, id: id % 16, memory: mem, output: map[uint32]uint32{}}
	hist = counts{}
	steps, _ := s.execute(code)
	if hist.issued != int64(steps) || int64(len(s.requests)) != hist.tmu || hist.tmu != int64(blocks*groups*4*5*(n/w)) || len(s.output) != len(expected) {
		t.Fatalf("shape coverage steps=%d %+v reads=%d outputs=%d/%d", steps, hist, len(s.requests), len(s.output), len(expected))
	}
	for k, v := range expected {
		out, ok := s.output[k]
		ref := float64(math.Float32frombits(v))
		err := math.Abs(float64(math.Float32frombits(out))-ref) / (1 + math.Abs(ref))
		maxErr = max(maxErr, err)
		if !ok || !(err <= 0.0002) || (n > 2 && out != v) {
			t.Fatalf("at %x got %08x want %08x", k, out, v)
		}
	}
	return hist
}

func measured(t *testing.T) map[string]int64 {
	f, err := os.Open("../../../experiments/2026-12-25-qwen-15tps/widths-read2-pair.log")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	x := map[string]int64{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if !strings.HasPrefix(sc.Text(), "STATS ") {
			continue
		}
		for _, p := range strings.Fields(sc.Text())[1:] {
			if strings.HasPrefix(p, "w0_") || strings.HasPrefix(p, "w1_") {
				k, v, _ := strings.Cut(p, "=")
				n, err := strconv.ParseInt(v, 10, 64)
				if err != nil {
					t.Fatal(err)
				}
				x[k] += n
			}
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return x
}
func TestIssuedALU(t *testing.T) {
	real := measured(t)
	fmt.Println("ISSUE\tpositions\tprogram\tpart\trows\tcols\tjobs_call\tsteps_job\tadd\tmul\tdual\tfp_addsub\tfp_mul\titof\tbranch\ttmu\tldi\tunpack\tadd_pct\tmul_pct\tdual_pct\tpredicted_cycles_per_call\tcounter_delta_pct\tmax_norm_error\traw_add\traw_mul\traw_dual")
	for _, z := range []struct {
		n, w uint32
		op   string
	}{{1, 1, "flow1"}, {2, 2, "issue2"}, {4, 4, "planequad"}, {6, 2, "planepair"}, {8, 4, "planequad"}, {12, 4, "planequad"}, {16, 4, "planequad"}} {
		code := program(t, "gemv4qwen"+z.op)
		for slot, part := range []string{"gate", "up", "down"} {
			m, k, jobs := uint32(4608), uint32(896), int64(24)
			if slot == 2 {
				m, k = 768, 4864
			} else if z.n > 2 {
				m, jobs = m/2, jobs*2
			}
			var c counts
			maxErr = 0
			for i := range uint32(2) {
				for _, id := range []uint32{0, 191} {
					h := simulate(t, code, z.n, k, m, z.w, id, i)
					if c.issued != 0 && c != h {
						t.Fatalf("variable control flow %s %s", part, z.op)
					}
					c = h
				}
			}
			cycles := c.issued * 4 * 12
			delta := "-"
			if z.n <= 2 {
				prefix := fmt.Sprintf("w%d_%d_", z.n-1, slot+3)
				count, observed := real[prefix+"0"], real[prefix+"3"]
				if count <= 0 || observed <= 0 {
					t.Fatal("missing board coverage")
				}
				difference := 100 * (float64(cycles*count)/float64(observed) - 1)
				delta = fmt.Sprintf("%.6f", difference)
				if math.Abs(difference) >= 1 {
					t.Errorf("counter deviation %s %s %s", z.op, part, delta)
				}
			}
			pct := func(x int64) float64 { return 100 * float64(x) / float64(c.issued) }
			fmt.Printf("ISSUE\t%d\t%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.4f\t%.4f\t%.4f\t%d\t%s\t%.9g\t%d\t%d\t%d\n",
				z.n, z.op, part, m, k, jobs, c.issued, c.add, c.mul, c.both, c.fadd, c.fmul, c.cvt, c.branch, c.tmu, c.ldi, c.unpack, pct(c.add), pct(c.mul), pct(c.both), cycles*jobs, delta, maxErr, c.rawAdd, c.rawMul, c.rawBoth)
		}
	}
}
