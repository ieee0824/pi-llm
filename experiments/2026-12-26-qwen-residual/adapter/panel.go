//go:build qwf

package fmatrix

import "fmatrix/internal/indexpanel"

func StudyMatched(columns []byte, rows, nnz int) ([]byte, []uint32) {
	packed, err := indexpanel.PackMatched(columns, rows, 128, nnz, indexpanel.MatchRows)
	if err != nil {
		panic(err)
	}
	return packed.StudySelectors()
}
