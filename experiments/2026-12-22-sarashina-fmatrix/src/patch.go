//go:build sarafm

package main

import (
	"math/bits"
)

// Every BF16 peak is nonnegative and finite. Use the sign bit to mark
// a sparse literal and reserve infinity/NaN for references to earlier rows.
// Gaps store replacement nibbles, so a correction can be as large as 14.
const parentTag = 0x7f80
const reflect64 = uint64(0x1010101010101010)

func appendCodes(dst, code []byte, mask uint32) []byte {
	for mask != 0 {
		j := bits.TrailingZeros32(mask)
		mask &= mask - 1
		x := code[j]
		if mask != 0 {
			j = bits.TrailingZeros32(mask)
			mask &= mask - 1
			x |= code[j] << 4
		}
		dst = append(dst, x)
	}
	return dst
}
func readCodes(b, code []byte, mask uint32) []byte {
	for mask != 0 {
		x := b[0]
		b = b[1:]
		j := bits.TrailingZeros32(mask)
		mask &= mask - 1
		code[j] = x & 15
		if mask != 0 {
			j = bits.TrailingZeros32(mask)
			mask &= mask - 1
			code[j] = x >> 4
		}
	}
	return b
}
func unequal(x, y []byte, neg bool) uint32 {
	var mask uint32
	for j := range 32 {
		v := y[j]
		if neg {
			v = 16 - v
		}
		if x[j] != v {
			mask |= 1 << j
		}
	}
	return mask
}

func encodeBlocks(q logical, parents bool, s *stats) []byte {
	out := make([]byte, 0, 18*len(q.peaks))
	const slots = 4096
	table := make([]uint16, 4*slots)
	stride := q.k / 32
	// Column first, so that a reference is always to a block already decoded.
	for g := range stride {
		clear(table)
		for r := range q.m {
			index := r*stride + g
			x := q.codes[index*32 : index*32+32]
			peak := q.peaks[index]
			var mask uint32
			for j, v := range x {
				if v != 8 {
					mask |= 1 << j
				}
			}
			if mask == 0 {
				require(peak == 0, "missing peak")
				out = le.AppendUint16(out, 0x8000)
				s.SparseGroups++
				continue
			}
			var tag uint16
			best, ref := 16, -1
			if n := 4 + (bits.OnesCount32(mask)+1)/2; n < best {
				best = n
				tag = 0x8000
			}
			if parents {
				// Four eight-code signatures, normalized for sign. Hashes propose
				// parents only. Always try the previous row in both orientations.
				for h := 0; h < 5; h++ {
					p, neg := r-1, false
					if h < 4 {
						key := le.Uint64(x[8*h:])
						norm := min(key, reflect64-key)
						slot := h*slots + int((norm*11400714819323198485)>>52)
						p = int(table[slot]) - 1
						table[slot] = uint16(r + 1)
						if p < 0 || p == r-1 {
							continue
						}
						old := le.Uint64(q.codes[p*q.k+g*32+h*8:])
						if key != old {
							if key != reflect64-old {
								continue
							}
							neg = true
						}
					}
					if p < 0 {
						continue
					}
					j := p*stride + g
					for attempt := 0; attempt < 1+h/4; attempt++ {
						m := unequal(x, q.codes[j*32:j*32+32], neg)
						cost, f := 2, uint16(parentTag)
						if neg {
							f |= 4
						}
						if q.peaks[j] != peak {
							cost += 2
							f |= 2
						}
						if m != 0 {
							cost += 4 + (bits.OnesCount32(m)+1)/2
							f |= 1
						}
						if cost < best {
							best, tag, ref, mask = cost, f, p, m
						}
						neg = !neg
					}
				}
			}
			switch {
			case ref >= 0:
				s.ParentGroups++
				s.ChangedCodes += bits.OnesCount32(mask)
				out = le.AppendUint16(out, tag)
				out = le.AppendUint16(out, uint16(ref))
				if tag&2 != 0 {
					out = le.AppendUint16(out, peak)
				}
				if mask != 0 {
					out = le.AppendUint32(out, mask)
					out = appendCodes(out, x, mask)
				}
			case tag == 0x8000:
				s.SparseGroups++
				out = le.AppendUint16(out, peak|tag)
				out = le.AppendUint32(out, mask)
				out = appendCodes(out, x, mask)
			default:
				out = le.AppendUint16(out, peak)
				for h := 0; h < 32; h += 2 {
					out = append(out, x[h]|x[h+1]<<4)
				}
			}
		}
	}
	return out
}
func decodeBlocks(b []byte, m, k int) logical {
	q := blank(m, k, 32)
	stride := k / 32
	for g := range stride {
		for r := range m {
			i := r*stride + g
			dst := q.codes[i*32 : i*32+32]
			v := le.Uint16(b)
			b = b[2:]
			switch {
			case v < parentTag:
				q.peaks[i] = v
				for j := range 32 {
					dst[j] = nibble(b, j)
				}
				b = b[16:]
			case v >= 0x8000:
				q.peaks[i] = v & 0x7fff
				for j := range dst {
					dst[j] = 8
				}
				if v != 0x8000 {
					b = readCodes(b[4:], dst, le.Uint32(b))
				}
			default:
				p := int(le.Uint16(b))
				b = b[2:]
				require(p < r && v < parentTag+8, "bad reference")
				j := p*stride + g
				copy(dst, q.codes[j*32:j*32+32])
				if v&4 != 0 {
					for l := range dst {
						dst[l] = 16 - dst[l]
					}
				}
				q.peaks[i] = q.peaks[j]
				if v&2 != 0 {
					q.peaks[i] = le.Uint16(b)
					b = b[2:]
				}
				if v&1 != 0 {
					b = readCodes(b[4:], dst, le.Uint32(b))
				}
			}
		}
	}
	require(len(b) == 0, "trailing patch data")
	return q
}
