//go:build ignore

package qpu

import (
	"fmt"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The two gate jobs have distinct bases and output strides. The order
// of the consumer's results is (row, position), within each lane.
func TestPeel(t *testing.T) {
	d := readPayload(t)
	for width := 1; width <= 2; width++ {
		name := fmt.Sprint("span", width)
		prog := mode{name: name, code: program(t, "gemv4qwen"+name), prepared: width == 2}
		outputs, reads := 0, 0
		for l := range q.L {
			for id := range 192 {
				part := func(start, rows int) ([]uint32, []uint32) {
					w := d.matrix(l, 0)
					w.Off += start * q.D / 2
					w.Scales += start * (q.D / 32) * 4
					f := fixture(d.b, w, rows, id, width, d.x[l][0], width == 2, false, false, false, true)
					if f.mem[U] != uint32(rows/1536) || f.mem[U+20] != uint32(rows*4) {
						t.Fatal("panel count/stride")
					}
					values, _ := executeRow(t, f, prog, id)
					for i := range f.weights {
						f.weights[i] += uint32(start * q.D * 5 / 8)
					}
					return values, f.weights
				}
				want, requests := part(0, 4608)
				for _, first := range []int{1536, 3072} {
					a, x := part(0, first)
					b, y := part(first, 4608-first)
					if !slices.Equal(append(a, b...), want) || !slices.Equal(append(x, y...), requests) {
						t.Fatalf("L%d id%d width%d cut%d", l, id, width, first)
					}
					outputs += len(want)
					reads += len(requests)
				}
			}
		}
		fmt.Printf("peel%d cuts=2 outputs=%d reads=%d mismatch=0\n", width, outputs, reads)
	}
}
