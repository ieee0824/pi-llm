//go:build qwf

package main

import (
	"fmatrix"
	"fmt"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const sameScale = uint32(1 << 31)

type matches struct{ Groups, Duplicate, SameScale, RowsAllCodes, RowsAllScales int }
type literalReport struct {
	Total  matches
	Blocks []matches
}

// Each reference is row + 1; the column is implicit. Prefer a previous
// copy with identical FP32 scale. Verify literal equality even after the
// library's check. The dictionary itself is not stored twice.
func makeRefs(b []byte) ([]uint32, literalReport) {
	t := q.Layout()[0]
	must(t.Key == q.Emb, "missing tied embedding")
	m, k := t.Rows, t.Cols
	width := k / q.G
	a := codes(b[t.Off:][:m*k/2], m, k)
	refs := make([]uint32, m*width)
	src := make([]float32, m*q.G)
	scale := func(i int) uint32 { return q.LE.Uint32(b[t.Scales+4*i:]) }
	for col := range width {
		for r := range m {
			for j, x := range a[r*k+col*q.G:][:q.G] {
				src[r*q.G+j] = float32(x)
			}
		}
		ids := fmatrix.StudyLiteral(src, m, q.G)
		prev := make([]uint32, m)
		both := map[uint64]uint32{}
		for r, id := range ids {
			g := r*width + col
			key := uint64(id)<<32 | uint64(scale(g))
			old := prev[id]
			if x := both[key]; x != 0 {
				old = x | sameScale
			}
			if old != 0 {
				from := int(old&^sameScale) - 1
				must(from < r && slices.Equal(a[g*q.G:][:q.G], a[from*k+col*q.G:][:q.G]), "wrong Literal source")
				if old&sameScale != 0 {
					must(scale(g) == scale(from*width+col), "wrong multiplier reference")
				}
			}
			refs[g] = old
			both[key] = uint32(r + 1)
			prev[id] = uint32(r + 1)
		}
	}
	var report literalReport
	for r := range m {
		if r%rowsPerBlock == 0 {
			report.Blocks = append(report.Blocks, matches{})
		}
		x, y := 0, 0
		for _, v := range refs[r*width:][:width] {
			if v != 0 {
				x++
			}
			if v&sameScale != 0 {
				y++
			}
		}
		for _, record := range []*matches{&report.Total, &report.Blocks[r/rowsPerBlock]} {
			record.Groups += width
			record.Duplicate += x
			record.SameScale += y
			if x == width {
				record.RowsAllCodes++
			}
			if y == width {
				record.RowsAllScales++
			}
		}
	}
	return refs, report
}
func literalCounts() {
	_, rec := makeRefs(original())
	save("literal-counts.json", rec)
	fmt.Printf("FMatrix Literal %+v\n", rec.Total)
}
