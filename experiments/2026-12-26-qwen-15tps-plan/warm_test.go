//go:build ignore

package qpu

import (
	"fmt"
	"os"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The hint is deliberately ignored by the shader but appears in the
// request stream. Validate the exact word per worker, group and lane.
func TestWarmInput(t *testing.T) {
	d := readPayload(t)
	for _, name := range []string{"spanwarm", "linewarm", "warm2"} {
		wide := name != "warm2"
		baseName, groups, rows, slots := "span2", 28, 4608, 8
		if !wide {
			baseName, groups, rows, slots = "fold2", 152, 768, 4
		}
		base := mode{name: baseName, code: program(t, "gemv4qwen"+baseName), contiguous: true}
		code := program(t, "gemv4qwen"+name)
		if len(code)*8 > 4096 {
			t.Fatal("program size", name)
		}
		num, coeff, extra, oldMax, newMax := 0, 0, 0, 0, 0
		for l := range q.L {
			for p := range 3 {
				if (p < 2) != wide {
					continue
				}
				for id := range 192 {
					if os.Getenv("QUICK") == "yes" && (l != 0 || id%16 != 0 && id%16 != 15) {
						continue
					}
					f := fixture(d.b, d.matrix(l, p), rows, id, 2, d.x[l][p], true, false, false, false, wide)
					want, c0 := executeRow(t, f, base, id)
					off, lane := uint32(id/16%5*64), uint32(id%16)*4
					if name == "linewarm" {
						lane = 0
					} else {
						off = min(off, 200)
					}
					f.mem[U+24] = off
					if wide {
						f.mem[U+24] += X
					}
					s := laneStateForHint(f, id)
					count = costs{}
					n, _ := s.execute(code)
					step := 5*slots + 1
					if n != count.steps || len(s.requests) != count.tmu || len(s.requests) != int(f.mem[U])*groups*step || len(s.output) != len(want) {
						t.Fatalf("%s l=%d p=%d id=%d count=%+v len=%d", name, l, p, id, count, len(s.requests))
					}
					w := 0
					for i, a := range s.requests {
						if i%step == 5 {
							g := min(i/step%groups+1, groups-1)
							expected := X + 264*uint32(g) + off + lane
							if a != expected || a >= X+264*uint32(groups) {
								t.Fatalf("%s L%d id=%d request %d got %x want %x", name, l, id, i, a, expected)
							}
							extra++
						} else {
							if a != f.weights[w] {
								t.Fatalf("%s L%d id=%d weight %d got %x want %x", name, l, id, w, a, f.weights[w])
							}
							w++
						}
					}
					if w != len(f.weights) {
						t.Fatal("wrong number of weights")
					}
					for i, a := range f.results {
						if v, ok := s.output[a]; !ok || v != want[i] {
							t.Fatalf("%s L%d id=%d at %x got %x want %x", name, l, id, a, v, want[i])
						}
					}
					num += len(want)
					coeff += w
					oldMax = max(oldMax, c0.steps)
					newMax = max(newMax, n)
				}
			}
		}
		fmt.Printf("%s outputs=%d reads=%d hints=%d size=%d issues=%d->%d mismatch=0\n", name, num, coeff, extra, len(code)*8, oldMax, newMax)
	}
}

func laneStateForHint(f data, id int) lane {
	return lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: f.mem, output: map[uint32]uint32{}}
}
