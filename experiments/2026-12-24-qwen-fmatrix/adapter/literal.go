//go:build qwf

package fmatrix

// Return the fixed-width Literal indices before Dictionary's dense
// fallback. This is compiled in the temporary snapshot of FMatrix.
func StudyLiteral(x []float32, m, k int) []uint32 {
	if len(x) != m*k || m <= 0 || k <= 0 {
		panic("bad literal shape")
	}
	b := encodeBlock(x, m, k, 0, k, false)
	ids := make([]uint32, m)
	for r, c := range b.ids {
		if c.factor != 1 {
			panic("scaled literal")
		}
		ids[r] = c.index
	}
	return ids
}
