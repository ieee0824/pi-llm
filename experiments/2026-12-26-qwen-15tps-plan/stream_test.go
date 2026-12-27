//go:build ignore

package qpu

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func TestEdgeRead(t *testing.T) {
	d := readPayload(t)
	const start = X - 2*4864*4
	old := program(t, "gemv4qwenedge2")
	for _, size := range []int{64, 32} {
		code := program(t, fmt.Sprint("gemv4qwenhint", size))
		reads, hints, outputs := 0, 0, 0
		for l := range q.L {
			seen := make([]int, 2*4864)
			for id := range 128 {
				f := suffix(d, l, 2, id)
				run := func(code []instruction) lane {
					s := lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: f.mem, output: map[uint32]uint32{}}
					count = costs{}
					s.execute(code)
					return s
				}
				base := run(old)
				f.mem[U+72] = start + uint32(256+(id/16*size)%256)
				got := run(code)
				if len(base.output) != 2 || !maps.Equal(got.output, base.output) {
					t.Fatalf("L%d,%d bad sums", l, id)
				}
				outputs += len(got.output)
				w, v := 0, 0
				for _, a := range got.requests {
					if a >= start && a < X {
						v++
						want := start + uint32(v*256+size*(id/16%(256/size))+4*(id%(size/4)))
						if a != want || v > 151 {
							t.Fatalf("L%d id %d hint %d: got %x want %x", l, id, v, a, want)
						}
						seen[(a-start)/4]++
					} else {
						if w >= len(base.requests) || a != base.requests[w] {
							t.Fatalf("L%d id %d bad weight %d", l, id, w)
						}
						w++
					}
				}
				slices.Sort(base.requests)
				if !slices.Equal(base.requests, f.weights) || w != 760 || v != 151 {
					t.Fatalf("unexpected reads %d+%d", w, v)
				}
				hints += v
				reads += w
			}
			for i, n := range seen {
				if (i < 64 && n != 0) || (i >= 64 && n != 2) {
					t.Fatalf("input %d read %d times", i, n)
				}
			}
		}
		fmt.Printf("hint%d outputs=%d weights=%d hints=%d mismatch=0\n", size, outputs, reads, hints)
	}
}
