//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"os"
	"slices"
	"testing"
)

// Walk the actual forward plan without opening a Metal device. Include padded
// positions, exclude attention, reductions, lookup and backward kernels.
// Set REP_MATRICES to a local checkpoint prefix to inspect its real tensors.
func TestRepetitionMatrixPlan(t *testing.T) {
	var m *model
	var c pixelCodec
	if path := os.Getenv("REP_MATRICES"); path != "" {
		t.Chdir("../..")
		var err error
		m, c, err = loadPixel(path)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		// Only the alphabet size matters for this test. No corpus is needed.
		alphabet := make([]rune, 4096)
		for i := range alphabet {
			alphabet[i] = 0x4e00 + rune(i)
		}
		c = codec("A", string(alphabet))
		c.Loop, c.QueryLoRA = "W2", queryValue
		m = pgInit(c, 42, 320)
	}
	if m.count() != 999492 || m.d != 96 || m.f != 320 || m.v != 4352 || m.h != 8 || m.depth != 5 || m.query != queryValue || c.Loop != "W2" {
		t.Fatal("expected the 999,492 parameter W2 model with Q/V LoRA")
	}
	for _, batch := range []int{8, 12} {
		g := pixelPlan(m, batch, 64, c)
		weight := map[int]string{}
		for k, w := range g.weights {
			weight[w.x] = k
		}
		products := map[[3]int]int{}
		scores := 0
		for _, ins := range g.forward[:g.inferenceEnd] {
			switch ins.name {
			case op("scores", 0).name:
				scores++
				if int(ins.threads) != batch*32*12 || int(ins.args[5]) != 64 {
					t.Fatal("attention shape")
				}
			case op("linear", 0).name:
				d, k := int(ins.args[3]), int(ins.args[4])
				key := weight[int(ins.args[1])]
				if !slices.Equal(m.shapes[key], []int{k, d}) || int(ins.threads)%k != 0 {
					t.Fatal("bad matrix", key, m.shapes[key], k, d)
				}
				products[[3]int{int(ins.threads) / k, d, k}]++
			}
		}
		type row struct {
			shape       [3]int
			calls, macs int
		}
		var lines []row
		total := 0
		for dims, calls := range products {
			work := dims[0] * dims[1] * dims[2] * calls
			lines = append(lines, row{dims, calls, work})
			total += work
		}
		slices.SortFunc(lines, func(a, b row) int {
			if a.macs != b.macs {
				return b.macs - a.macs
			}
			return slices.Compare(a.shape[:], b.shape[:])
		})
		fmt.Printf("batch=%d positions=%d scores=%d forward_linear_MACs=%d\n", batch, g.rows, scores, total)
		for _, r := range lines {
			fmt.Printf("  [%d x %d] [%d x %d] x %d = %d MACs (%.2f%%)\n", r.shape[0], r.shape[1], r.shape[1], r.shape[2], r.calls, r.macs, 100*float64(r.macs)/float64(total))
		}
		if scores != 36 || total != g.rows*2535648 {
			t.Fatalf("check W2 forward plan: scores=%d total=%d", scores, total)
		}
	}
}
