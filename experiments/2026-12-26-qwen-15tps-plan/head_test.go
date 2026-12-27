//go:build ignore

package qpu

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"slices"
	"testing"
)

// Use each real embedding nibble and scale, packed as a hot table. Only
// the first 6656 IDs are fixed on the board. The additional range here
// deliberately exercises the last possible strips, without test prompts.
func TestRawHead(t *testing.T) {
	const k, stride = 896, 40 * 896
	d := readPayload(t)
	w := d.ts[q.Emb]
	if w.Cols != k || w.Rows != 151936 {
		t.Fatal(w)
	}
	old := mode{name: "burstpair", code: program(t, "gemv4qwenburstpair")}
	edge := mode{name: "edge", code: program(t, "gemv4qwenedge2")}
	for _, m := range []int{2176, 6656, 6784, 10752} {
		x := d.x[m/128%q.L][0]
		var start, oldMax, newMax, total, tmu int
		for worker := 0; worker < 12; worker++ {
			length := m / 192
			if worker < (m/16)%12 {
				length++
			}
			for laneID := 0; laneID < 16; laneID++ {
				id := worker%4*16 + laneID
				head := H + uint32(start/64*stride+worker%4*64)
				f := data{mem: map[uint32]uint32{}}
				u := []uint32{uint32(length), Y + 4*uint32(start+id-laneID), head, head + 1024, X, 4, 4, 1, 8 * k, 8 * uint32(m), k / 32, 1, 1, stride, stride, 0, 0, 4 * uint32(m)}
				for i, v := range u {
					f.mem[U+4*uint32(i)] = v
				}
				for j := range k {
					f.mem[X+uint32(8*j)] = math.Float32bits(x[j])
					f.mem[X+uint32(8*j+4)] = math.Float32bits(x[k+j])
				}
				for block := range length {
					off := start + block*64 + id
					row := (off*7919 + 133) % 151936
					if m == 2176 {
						row = 149760 + off
					}
					at := H + uint32(off/64*stride)
					for g := range k / 32 {
						for j := range 5 {
							addr := at + uint32(1280*g+256*j+4*id)
							origin := w.Off + row/16*8*k + 64*(4*g+j) + 4*(row%16)
							if j == 4 {
								origin = w.Scales + 4*(row*(k/32)+g)
							}
							f.mem[addr] = q.LE.Uint32(d.b[origin:])
							f.weights = append(f.weights, addr)
						}
					}
					for a := range 2 {
						f.results = append(f.results, Y+4*uint32(a*m+off))
					}
				}
				want, c0 := executeRow(t, f, old, id)
				f.mem[U+24] = 0
				got, c1 := executeRow(t, f, edge, id)
				if !slices.Equal(want, got) || c0.tmu != c1.tmu {
					t.Fatalf("rows=%d worker=%d lane=%d", m, worker, laneID)
				}
				oldMax = max(oldMax, c0.steps)
				newMax = max(newMax, c1.steps)
				total += len(got)
				tmu += c1.tmu
			}
			if worker%4 == 3 {
				start += length * 64
			}
		}
		if start != m || total != 2*m || tmu != m*140 || newMax >= oldMax {
			t.Fatal(start, m, total, tmu, oldMax, newMax)
		}
		fmt.Printf("HEAD rows=%d outputs=%d reads=%d old=%d edge=%d mismatches=0\n", m, total, tmu, oldMax, newMax)
	}
}
