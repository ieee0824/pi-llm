//go:build qwf

// Imported only in the temporary FMatrix snapshot. The real PackMatched
// chooses all 27 slots and exceptions. Remove only its unused tail lanes.
package indexpanel

func (p *Matched) StudySelectors() ([]byte, []uint32) {
	out := make([]byte, p.body.m*buckets)
	for i := range p.body.m {
		for b := range buckets {
			v := p.body.index[i/32*16*buckets+i%16+b*16]
			out[i*buckets+b] = (v >> (4 * ((i / 16) & 1))) & 15
		}
	}
	return out, p.extra
}
