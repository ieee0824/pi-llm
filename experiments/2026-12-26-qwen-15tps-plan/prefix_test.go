//go:build ignore

package qpu

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Execute four prefix workers, each responsible for three stripes, then
// twelve separate workers using the stored seed. Only the permitted
// addresses for this lane, phase and group count exist in the input map.
func TestPrefix(t *testing.T) {
	checkPrefix(t, 2, []int{8, 12, 16})
}

func TestPrefixMore(t *testing.T) {
	checkPrefix(t, 2, []int{18, 20, 22, 24, 28})
}

func TestSinglePrefix(t *testing.T) {
	checkPrefix(t, 1, []int{12, 20, 28})
}

func checkPrefix(t *testing.T, width int, lengths []int) {
	const Z uint32 = 0x44000000
	d := readPayload(t)
	name, before, after, ref, stride := "prefix", "startdown", "resumedown", "fold2", 66
	if width == 1 {
		name, before, after, ref, stride = "solo", "firstdown", "lastdown", "flow1", 32
	}
	base := mode{name: ref, code: program(t, "gemv4qwen"+ref), contiguous: true}
	start, resume := program(t, "gemv4qwen"+before), program(t, "gemv4qwen"+after)
	if max(len(start), len(resume))*8 > 4096 {
		t.Fatal("instruction budget")
	}
	run := func(id int, code []instruction, mem map[uint32]uint32, req []uint32, size int) (map[uint32]uint32, int) {
		t.Helper()
		s := lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: mem, output: map[uint32]uint32{}}
		count = costs{}
		steps, _ := s.execute(code)
		if steps != count.steps || count.tmu != len(req) || !slices.Equal(req, s.requests) || len(s.output) != size {
			t.Fatalf("id=%d, issues=%d %+v, reads %d/%d, writes %d/%d", id, steps, count, len(s.requests), len(req), len(s.output), size)
		}
		return s.output, steps
	}
	check := func(m map[uint32]uint32, addr uint32) uint32 {
		t.Helper()
		v, ok := m[addr]
		if !ok || v&0x7f800000 == 0x7f800000 {
			t.Fatalf("missing/invalid at %08x", addr)
		}
		return v
	}
	type stats struct{ words, reads, base, start, resume int }
	results := make([]stats, len(lengths))
	quick := os.Getenv("QUICK") == "yes"
	for l := range q.L {
		if quick && l != 0 && l != q.L-1 {
			continue
		}
		x := d.x[l][2]
		for g := range 64 {
			if quick && g%16 != 0 && g%16 != 15 {
				continue
			}
			var full [3]data
			var expected [3][]uint32
			var cost costs
			for i := range 3 {
				id := g + 64*i
				full[i] = fixture(d.b, d.matrix(l, 2), 768, id, width, x, width == 2, false, false, false, false)
				expected[i], cost = executeRow(t, full[i], base, id)
			}
			for idx, groups := range lengths {
				st := &results[idx]
				n := groups * 20
				mem := map[uint32]uint32{U: 3, U + 4: Z + uint32(g/16*64), U + 8: H + uint32(g/16*64), U + 12: X, U + 16: uint32(groups), U + 20: 3072, U + 24: uint32(256 - n*768)}
				for j := range groups * 32 {
					for pos := range width {
						mem[X+uint32((j*width+pos)*4)] = math.Float32bits(x[pos*4864+j])
					}
				}
				var req []uint32
				for i := range 3 {
					for _, addr := range full[i].weights[:n] {
						mem[addr] = full[i].mem[addr]
						req = append(req, addr)
					}
				}
				seed, first := run(g, start, mem, req, 12*width)
				st.base = max(st.base, cost.steps)
				st.start = max(st.start, first)
				st.reads += len(req)
				for i := range 3 {
					id := g + 64*i
					f := &full[i]
					tmp := map[uint32]uint32{U: 1, U + 4: Y + uint32(id/16*64), U + 8: H + uint32(id/16*64+n*768), U + 12: X + uint32(groups*stride*4), U + 16: uint32(152 - groups), U + 20: 3072, U + 24: Z + uint32(id/16*64)}
					for j := groups * stride; j < 152*stride; j++ {
						addr := X + 4*uint32(j)
						tmp[addr] = f.mem[addr]
					}
					req = req[:0]
					for j := range 4 * width {
						addr := Z + uint32(id*4+768*j)
						tmp[addr] = check(seed, addr)
						req = append(req, addr)
					}
					for _, addr := range f.weights[n:] {
						tmp[addr] = f.mem[addr]
						req = append(req, addr)
					}
					out, second := run(id, resume, tmp, req, 4*width)
					st.resume = max(st.resume, second)
					st.reads += len(req)
					for j, addr := range f.results {
						got, want := check(out, addr), expected[i][j]
						if got != want {
							t.Fatalf("L%d groups=%d id=%d address=%08x %08x != %08x", l, groups, id, addr, got, want)
						}
						st.words++
					}
				}
			}
		}
	}
	for idx, st := range results {
		fmt.Printf("%s%d outputs=%d reads=%d code=%d+%dB issues=%d->%d+%d mismatch=0\n", name, lengths[idx], st.words, st.reads, len(start)*8, len(resume)*8, st.base, st.start, st.resume)
	}
}
