package main

import (
	"math"
	"os"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// The teacher drops streams that reached EOS. The surviving rows need
// independent cache offsets even when the first row changes identity.
func TestIndependentTeacherRows(t *testing.T) {
	path := os.Getenv("QWEN_VERIFY_MODEL")
	if path == "" {
		t.Skip("set QWEN_VERIFY_MODEL to the QW41 C file")
	}
	blob, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := q.Expand(blob)
	if err != nil {
		t.Fatal(err)
	}
	var batch, scalar [3]*reference
	for i, ids := range [][]int{{151644, 872, 198}, {792}, {42, 1, 198, 719, 728}} {
		batch[i] = &reference{m: m}
		scalar[i] = &reference{m: m}
		batch[i].forward(ids, 1)
		scalar[i].forward(ids, 1)
	}
	for step, indices := range [][]int{{0, 1, 2}, {2, 1}, {1}, {2, 0}} {
		var group []*reference
		var ids []int
		for _, idx := range indices {
			group = append(group, batch[idx])
			ids = append(ids, 12+idx*47+step)
		}
		got := group[0].forwardRows(ids, len(ids), group)
		if len(got) != len(ids)*q.V {
			t.Fatalf("unexpected output length %d", len(got))
		}
		for row, idx := range indices {
			want := scalar[idx].forward(ids[row:row+1], 1)
			for k, v := range want {
				// BLAS can use a different reduction for a batch of rows.
				if diff := math.Abs(float64(got[row*q.V+k] - v)); !(diff < 0.05) {
					t.Fatalf("step %d stream %d logit %d differs by %g", step, idx, k, diff)
				}
			}
		}
		for idx, s := range batch {
			if s.pos != scalar[idx].pos {
				t.Fatalf("step %d stream %d positions %d and %d", step, idx, s.pos, scalar[idx].pos)
			}
			for l, c := range s.cache {
				if len(c[0]) != s.pos*kv || len(c[1]) != s.pos*kv {
					t.Fatalf("step %d stream %d layer %d: inconsistent KV", step, idx, l)
				}
			}
		}
	}
}
