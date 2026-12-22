//go:build sarafm

package main

import (
	"bytes"
	"hash/crc32"
)

// All counts are additive. Equality is exact, including for groups split
// across tiles. Columns/groups at different offsets have different inputs.
type stats struct {
	Name                                                                                    string
	M, K, Elements, Groups                                                                  int
	BFZero, BFSmall4, BFSmall3, BFZeroRows, BFZeroGroups, BFDupRows, BFDupCols, BFDupGroups int
	QZero, QZeroRows, QZeroGroups, QDupRows, QDupCols, QDupGroups                           int
	CodeDupRows, CodeDupCols, CodeDupGroups, RowZero                                        int
	NormSq, QErrorSq, RowErrorSq                                                            float64
	SparseGroups, ParentGroups, ChangedCodes                                                int
	DenseBytes, RowBytes, PeakBytes, MaskBytes, PatchBytes, ANSBytes, RowANSBytes           int
}

// Hashes merely shortlist candidates. Resolve even a hash collision by
// comparing all bytes before counting a repeat.
func duplicates(n int, key func(int) uint64, eq func(int, int) bool) int {
	table := make(map[uint64]int, n)
	for i := range n {
		for h := key(i); ; h++ {
			j, ok := table[h]
			if !ok {
				table[h] = i
				break
			}
			if eq(i, j) {
				break
			}
		}
	}
	return n - len(table)
}
func dupRows(data []byte, peaks []uint16, m int) int {
	k, g := len(data)/m, len(peaks)/m
	row := func(i int) []byte { return data[i*k : (i+1)*k] }
	return duplicates(m, func(i int) uint64 {
		h := uint64(crc32.ChecksumIEEE(row(i)))
		for _, p := range peaks[i*g : (i+1)*g] {
			h = (h ^ uint64(p)) * 1099511628211
		}
		return h
	}, func(i, j int) bool {
		if !bytes.Equal(row(i), row(j)) {
			return false
		}
		for x := range g {
			if peaks[i*g+x] != peaks[j*g+x] {
				return false
			}
		}
		return true
	})
}
func dupCols(keys []uint64, m, k int, at func(int) uint32) int {
	return duplicates(k, func(j int) uint64 { return keys[j] }, func(i, j int) bool {
		for r := range m {
			if at(r*k+i) != at(r*k+j) {
				return false
			}
		}
		return true
	})
}

type groupKey struct {
	c [32]byte
	p uint16
}

func inspect(raw []byte, q logical, s *stats) {
	m, k := q.m, q.k
	s.M, s.K, s.Elements, s.Groups = m, k, m*k, m*k/32
	s.BFDupRows = dupRows(raw, nil, m)
	s.CodeDupRows = dupRows(q.codes, nil, m)
	s.QDupRows = dupRows(q.codes, q.peaks, m)
	bcols, ccols, qcols := make([]uint64, k), make([]uint64, k), make([]uint64, k)
	const prime = 1099511628211
	for i := range m {
		bz, qz := true, true
		for j := 0; j < k; j += 32 {
			g := (i*k + j) / 32
			var nonzero int
			for l := range 32 {
				idx := g*32 + l
				b := le.Uint16(raw[idx*2:])
				u := bf(b & 0x7fff)
				if u == 0 {
					s.BFZero++
				} else {
					nonzero++
				}
				if u < 1e-4 {
					s.BFSmall4++
				}
				if u < 1e-3 {
					s.BFSmall3++
				}
				s.NormSq += float64(u) * float64(u)
				c := q.codes[idx]
				bcols[j+l] = (bcols[j+l] ^ uint64(b)) * prime
				ccols[j+l] = (ccols[j+l] ^ uint64(c)) * prime
				qcols[j+l] = (qcols[j+l] ^ (uint64(q.peaks[g])<<8 | uint64(c))) * prime
			}
			if nonzero == 0 {
				s.BFZeroGroups++
			} else {
				bz = false
			}
			if q.peaks[g] == 0 {
				s.QZeroGroups++
			} else {
				qz = false
			}
		}
		if bz {
			s.BFZeroRows++
		}
		if qz {
			s.QZeroRows++
		}
	}
	s.BFDupCols = dupCols(bcols, m, k, func(i int) uint32 { return uint32(le.Uint16(raw[i*2:])) })
	s.CodeDupCols = dupCols(ccols, m, k, func(i int) uint32 { return uint32(q.codes[i]) })
	s.QDupCols = dupCols(qcols, m, k, func(i int) uint32 { return uint32(q.peaks[i/32])<<8 | uint32(q.codes[i]) })
	bset := make(map[[64]byte]struct{}, m)
	cset := make(map[[32]byte]struct{}, m)
	qset := make(map[groupKey]struct{}, m)
	for j := 0; j < k; j += 32 {
		clear(bset)
		clear(cset)
		clear(qset)
		for i := range m {
			p := i*k + j
			c := [32]byte(q.codes[p:])
			bset[[64]byte(raw[2*p:])] = struct{}{}
			cset[c] = struct{}{}
			qset[groupKey{c, q.peaks[p/32]}] = struct{}{}
		}
		s.BFDupGroups += m - len(bset)
		s.CodeDupGroups += m - len(cset)
		s.QDupGroups += m - len(qset)
	}
}

// Preserve the original logical tensor for duplicate counting. A tile's
// first and last rows need not coincide with the tensor's outer boundaries.
func (q logical) insert(a tile, t logical) {
	for i := range a.m {
		pos := (i+a.row)*q.k + a.col
		copy(q.codes[pos:pos+a.k], t.codes[i*a.k:(i+1)*a.k])
		copy(q.peaks[pos/32:(pos+a.k)/32], t.peaks[i*a.k/32:(i+1)*a.k/32])
	}
}
