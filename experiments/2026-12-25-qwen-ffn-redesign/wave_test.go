//go:build ignore

package qpu

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
	"testing"
)

// The two halves of one 128-row Down suffix. A scalar reference program
// performs all 152 groups without interruption. No association may change.
const partialBase = 0x44000000

func resume(t *testing.T, d *payload, prog mode, l, row, a, n, first, end int, partial []uint32) ([]uint32, costs) {
	w := d.matrix(l, 2)
	k := w.Cols
	lane := row % 16
	head := H + uint32(k*40*(row/64)+first*1280+(row%64-lane)*4)
	y := Y + 4*uint32(a*128+row-lane)
	prior := uint32(partialBase + 4*(a*128+row-lane))
	if partial == nil {
		prior = head + 1024
	}
	f := data{mem: make(map[uint32]uint32)}
	for i, u := range []uint32{1, y, head, prior, X, 4, 0, 1, 8 * uint32(k), 1024, uint32(end - first), 1, 1, 40 * uint32(k), 40 * uint32(k), 0, 0, 512} {
		f.mem[U+4*uint32(i)] = u
	}
	for p := range n {
		for c := first * 32; c < end*32; c++ {
			f.mem[X+4*uint32((c-first*32)*n+p)] = math.Float32bits(d.x[l][2][(p+a)*k+c])
		}
		f.results = append(f.results, y+4*uint32(lane+128*p))
		if partial != nil {
			addr := prior + 4*uint32(lane+128*p)
			f.mem[addr] = partial[p]
			f.weights = append(f.weights, addr)
		}
	}
	for g := first; g < end; g++ {
		for j := range 5 {
			pos := head + uint32((g-first)*1280+j*256+4*lane)
			src := w.Off + (768+row)/16*k*8 + 64*(4*g+j) + 4*lane
			if j == 4 {
				src = w.Scales + 4*((768+row)*(k/32)+g)
			}
			f.mem[pos] = q.LE.Uint32(d.b[src:])
			f.weights = append(f.weights, pos)
		}
	}
	slices.Sort(f.weights)
	return executeRow(t, f, prog, lane)
}
func TestWave(t *testing.T) {
	d := readPayload(t)
	baseline := mode{name: "burstpair", code: program(t, "gemv4qwenburstpair")}
	edge := mode{name: "edge2", code: program(t, "gemv4qwenedge2")}
	single := mode{name: "wave1", code: program(t, "gemv4qwenwave1")}
	pair := mode{name: "wave2", code: program(t, "gemv4qwenwave2")}
	type info struct{ first, second, total, bytes, wrong int }
	split := []int{88, 89, 90, 92, 96}
	result := make([]info, len(split)+2)
	for l := range q.L {
		for r := range 128 {
			if os.Getenv("FFN_ALL") != "yes" && ((l != 0 && l != 23) || (r != 0 && r != 63 && r != 64 && r != 127)) {
				continue
			}
			want, base := resume(t, d, baseline, l, r, 0, 2, 0, 152, nil)
			got, fast := resume(t, d, edge, l, r, 0, 2, 0, 152, nil)
			if !slices.Equal(got, want) {
				t.Fatal("unsplit control")
			}
			for j, c := range []costs{base, fast} {
				result[j].first = max(result[j].first, c.steps)
				result[j].total += 2
				result[j].bytes += 4 * c.tmu
			}
			for idx, s := range split {
				res := &result[2+idx]
				partial := []uint32{0, 0}
				for phase := range 2 {
					begin, end, parts := 0, s, 2
					if r/64 != phase {
						end = 152 - s
						parts = 1
					}
					if phase == 1 {
						begin, end = 152-end, 152
					}
					next := make([]uint32, 2)
					for a := range parts {
						n, prog := 2, pair
						if parts == 2 {
							n, prog = 1, single
						}
						v, c := resume(t, d, prog, l, r, a, n, begin, end, partial[a:a+n])
						copy(next[a:], v)
						res.bytes += 4 * c.tmu
						if phase == 0 {
							res.first = max(res.first, c.steps)
						} else {
							res.second = max(res.second, c.steps)
						}
					}
					partial = next
				}
				for i, v := range partial {
					res.total++
					if want[i] != v {
						if res.wrong == 0 {
							t.Errorf("wave s=%d L%d row%d pos%d got=%08x want=%08x", s, l, r, i, v, want[i])
						}
						res.wrong++
					}
				}
			}
		}
	}
	fmt.Println("WAVE\tvariant\tgroups_single\tgroups_pair\toutputs\tmismatch\tpeak_first\tpeak_second\tpeak_sum\tload_bytes\tintermediate_write_bytes")
	for i, r := range result {
		name, s, p, intermediate := "split", 0, 152, 0
		if i == 0 {
			name = "baseline"
		} else if i == 1 {
			name = "edge"
		} else {
			s = split[i-2]
			p = 152 - s
			intermediate = r.total * 4
		}
		if os.Getenv("FFN_ALL") == "yes" && r.total != 6144 {
			t.Fatal(r.total)
		}
		fmt.Printf("WAVE\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", name, s, p, r.total, r.wrong, r.first, r.second, r.first+r.second, r.bytes, intermediate)
	}
}
