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

// Convert an absolute original request to the equivalent address in a
// cluster. Also test the forward/inverse map on the Rust production layout.
func clustered(at uint32, size int) uint32 {
	const panel = 1536 * 896 * 5 / 8
	off := int(at - H)
	bundle, within := off/panel, off%panel
	vector := within / 64
	idx, w := vector%12, vector/12
	return H + uint32(bundle*panel+((idx/size)*1120*size+w*size+idx%size)*64+within%64)
}
func clusterCheck(t *testing.T, d *payload, l, p, id, m, n int, ref, program []instruction, stats *[6][3]int) {
	t.Helper()
	x := d.x[l][p]
	first := id / 16 * 64
	f := fixture(d.b, d.matrix(l, p), m, id, min(n, 2), x, n == 2, false, false, false, true)
	width := n
	if n >= 3 {
		width = 2
		if n >= 9 || (n+1)&2 == 0 {
			width = 4
		}
		batches := (n + width - 1) / width
		padded := batches * width
		f.results = nil
		for row := id; row < m; row += 192 {
			for pos := range padded {
				f.results = append(f.results, Y+4*uint32(m*pos+row))
			}
		}
		for pos := range padded {
			a := min(pos, n-1)
			for j := range 896 {
				v := x[(a%2)*896+j] * float32(1+a/2)
				f.mem[X+4*uint32((pos/width*896+j)*width+pos%width)] = math.Float32bits(v)
			}
		}
		for j, v := range []int{m / 192, int(Y) + first, int(H) + first, int(H) + first + 3072*8, int(X), 4, 896*120*8 - 768*7, batches, width * 896 * 4, width * m * 4, 28, 1, 1, 768, 768, 0, 0, 4 * m} {
			f.mem[U+4*uint32(j)] = uint32(v)
		}
	}
	exec := func(c []instruction, mem map[uint32]uint32) lane {
		t.Helper()
		s := lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: mem, output: map[uint32]uint32{}}
		count = costs{}
		steps, _ := s.execute(c)
		if steps != count.steps || count.tmu != len(s.requests) || len(f.results) != len(s.output) {
			t.Fatal("bad trace")
		}
		return s
	}
	base := exec(ref, f.mem)
	got := slices.Clone(base.requests)
	slices.Sort(got)
	copies := (n + width - 1) / width
	want := slices.Repeat(f.weights, copies)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatal("unverified base weights")
	}
	for _, a := range f.results {
		v, ok := base.output[a]
		if !ok || v&0x7f800000 == 0x7f800000 {
			t.Fatalf("bad base addr=%08x", a)
		}
	}
	for r, size := range []int{12, 1, 2, 3, 4, 6} {
		step := uint32(size * 64)
		mem := make(map[uint32]uint32, len(f.mem))
		for addr, v := range f.mem {
			if addr >= H {
				addr = clustered(addr, size)
			}
			mem[addr] = v
		}
		if len(mem) != len(f.mem) {
			t.Fatal("address conflict")
		}
		mem[U+8] = clustered(f.mem[U+8], size)
		if n <= 2 {
			mem[U+6*4] = step
			mem[U+7*4] = 1536*896*5/8 - step*1120
		} else {
			mem[U+3*4] = mem[U+8] + step*32
			mem[U+6*4] = 1536*896*5/8 - step*7
			mem[U+13*4], mem[U+14*4] = step, step
			mem[U+18*4], mem[U+19*4], mem[U+20*4] = step*8, step*40, step*16
		}
		s := exec(program, mem)
		if len(base.requests) != len(s.requests) {
			t.Fatal("missing read")
		}
		for j, addr := range base.requests {
			if s.requests[j] != clustered(addr, size) {
				t.Fatalf("L%d p%d n%d id%d job%d G%d request %d: %08x want %08x", l, p, n, id, m, size, j, s.requests[j], clustered(addr, size))
			}
		}
		for _, addr := range f.results {
			v, ok := s.output[addr]
			if !ok || v != base.output[addr] {
				t.Fatalf("L%d p%d n%d id%d G%d result %08x: %08x want %08x", l, p, n, id, size, addr, v, base.output[addr])
			}
		}
		stats[r][0] += len(s.requests)
		if n <= 2 {
			stats[r][1] += len(s.output)
		} else {
			stats[r][2] += len(s.output)
		}
	}
}
func TestCluster(t *testing.T) {
	d := readPayload(t)
	quick := os.Getenv("QUICK") == "yes"
	var stats [6][3]int
	for _, n := range []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16} {
		suffix := fmt.Sprint(n)
		if n >= 3 {
			suffix = "pair"
			if n >= 9 || (n+1)&2 == 0 {
				suffix = "quad"
			}
		}
		ref, test := program(t, "gemv4qwenspan"+suffix), program(t, "gemv4qwencluster"+suffix)
		if len(test)*8 > 4096 {
			t.Fatal("program too big")
		}
		for l := range q.L {
			if n <= 2 {
				if quick && l != 0 {
					continue
				}
			} else if l != 13 {
				continue
			}
			for p := range 2 {
				if n <= 2 {
					for id := range 192 {
						if quick && id != 0 && id != 191 {
							continue
						}
						clusterCheck(t, d, l, p, id, 4608, n, ref, test, &stats)
					}
				} else {
					for _, m := range []int{1536, 3072, 4608} {
						for _, id := range []int{0, 31, 53, 99, 148, 191} {
							if quick && (id != 191 || m != 4608) {
								continue
							}
							clusterCheck(t, d, l, p, id, m, n, ref, test, &stats)
						}
					}
				}
			}
		}
		fmt.Printf("verified width %d %s code=%dB\n", n, suffix, len(test)*8)
	}
	for i, g := range []int{12, 1, 2, 3, 4, 6} {
		fmt.Printf("cluster%d reads=%d decode=%d prefill=%d mismatch=0\n", g, stats[i][0], stats[i][1], stats[i][2])
	}
}
