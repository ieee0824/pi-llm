//go:build qwf

package main

import (
	"encoding/binary"
	"slices"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Independent tags per row. Fully copied rows need a single distance.
// Mixed rows have a pair of bitmaps plus one distance per copied group.
func encodeRefs(first, m, width int, refs []uint32) []byte {
	must(width <= 32 && len(refs) == m*width, "reference shape")
	flags := make([]int8, m)
	var payload []byte
	for i := range m {
		row := refs[i*width:][:width]
		var digits, scales uint32
		for j, id := range row {
			if id != 0 {
				digits |= 1 << j
			}
			if id&sameScale != 0 {
				scales |= 1 << j
			}
		}
		if digits == 0 {
			continue
		}
		distance := func(id uint32) {
			src := int(id&^sameScale) - 1
			must(src >= 0 && src < first+i, "invalid source")
			payload = binary.AppendUvarint(payload, uint64(first+i-src))
		}
		same := true
		for _, id := range row[1:] {
			if row[0] != id {
				same = false
				break
			}
		}
		if same {
			flags[i] = 1
			if scales != 0 {
				flags[i] = 2
			}
			distance(row[0])
			continue
		}
		flags[i] = 3
		payload = q.LE.AppendUint32(payload, digits)
		payload = q.LE.AppendUint32(payload, scales)
		for _, id := range row {
			if id != 0 {
				distance(id)
			}
		}
	}
	return append(stream(nil, flags, 4), payload...)
}
func decodeRefs(p *[]byte, first, m, width int) []uint32 {
	refs := make([]uint32, m*width)
	for i, flag := range pop(p, m, 4) {
		if flag == 0 {
			continue
		}
		distance := func() uint32 {
			x, n := binary.Uvarint(*p)
			must(n > 0 && x > 0 && x <= uint64(first+i), "bad row reference")
			*p = (*p)[n:]
			return uint32(first+i+1) - uint32(x)
		}
		row := refs[i*width:][:width]
		if flag < 3 {
			src := distance()
			if flag == 2 {
				src |= sameScale
			}
			for j := range row {
				row[j] = src
			}
		} else {
			a, b := q.LE.Uint32(*p), q.LE.Uint32((*p)[4:])
			*p = (*p)[8:]
			must(a>>width == 0 && b&^a == 0, "bad reference masks")
			for j := range row {
				if a&(1<<j) != 0 {
					row[j] = distance()
				}
				if b&(1<<j) != 0 {
					row[j] |= sameScale
				}
			}
		}
	}
	return refs
}

// Mode 0 leaves every scale in place. Mode 1 filters individual copies,
// and mode 2 removes only full rows to keep column predictors aligned.
func copiedScales(refs []uint32, width int, mode byte) ([]bool, int) {
	copyMask := make([]bool, len(refs))
	kept := len(refs)
	for i := 0; i < len(refs); i += width {
		whole := true
		for _, x := range refs[i:][:width] {
			if x&sameScale == 0 {
				whole = false
				break
			}
		}
		for j, x := range refs[i:][:width] {
			if (mode == 1 || mode == 2 && whole) && x&sameScale != 0 {
				copyMask[i+j] = true
				kept--
			}
		}
	}
	return copyMask, kept
}
func packLiteral(first, m, k int, raw, sc []byte, refs []uint32, values, mult []byte, info *archiveResult) ([]byte, []byte) {
	width := k / q.G
	refs = refs[first*width:][:m*width]
	if !slices.ContainsFunc(refs, func(x uint32) bool { return x != 0 }) {
		return values, mult
	}
	index := encodeRefs(first, m, width, refs)
	best := append([]byte{0}, mult...)
	for _, mode := range []byte{1, 2} {
		skip, n := copiedScales(refs, width, mode)
		if n == len(refs) {
			continue
		}
		thin := make([]byte, 0, 4*n)
		for g, yes := range skip {
			if !yes {
				thin = append(thin, sc[g*4:][:4]...)
			}
		}
		var part []byte
		if mode == 1 {
			part = packScales(thin)
			if lowZero(thin) {
				part = part[len(thin)/2:]
				mode = 3
			}
		} else {
			part = autoScales(thin, k)
		}
		if len(part)+1 < len(best) {
			best = append([]byte{mode}, part...)
		}
	}
	a := codes(raw, m, k)
	var smaller []byte
	for _, mode := range []int{enumPeak, enumCond} {
		buf := packRemainder(mode, a, k, sc, refs)
		if smaller == nil || len(buf)+1 < len(smaller) {
			smaller = append([]byte{byte(mode)}, buf...)
		}
	}
	if 1+len(index)+len(best)+len(smaller) >= len(values)+len(mult) {
		return values, mult
	}
	info.BackrefBytes += 1 + len(index)
	info.ReusedBlocks++
	for _, v := range refs {
		if v != 0 {
			info.ReusedGroups++
		}
	}
	p := append([]byte{3}, index...)
	return smaller, append(p, best...)
}

// Source addresses must be strictly earlier in the same embedding. Only
// the destination image is needed. An earlier block is already in VC4
// order; an earlier row of this block is still in signed row-major order.
func unpackLiteral(b []byte, t q.Tensor, first, m, k int, sc, p, v []byte) []int8 {
	width := k / q.G
	refs := decodeRefs(&p, first, m, width)
	mode := p[0]
	p = p[1:]
	short := mode == 3
	if short {
		mode = 1
	}
	must(mode <= 2, "bad copied scale mode")
	skip, n := copiedScales(refs, width, mode)
	thin := make([]byte, 4*n)
	if mode == 1 {
		if short {
			p = append(make([]byte, len(thin)/2), p...)
		}
		unpackScales(thin, p)
	} else {
		undoAutoScales(thin, p, k)
	}
	for g, id := range refs {
		dst := sc[4*g:][:4]
		if skip[g] {
			r := int(id&^sameScale) - 1
			src := t.Scales + 4*(r*width+g%width)
			copy(dst, b[src:][:4])
		} else {
			copy(dst, thin[:4])
			thin = thin[4:]
		}
	}
	must(v[0] == enumPeak || v[0] == enumCond, "bad literal digits")
	a := unpackRemainder(int(v[0]), v[1:], m, k, sc, refs)
	for g, id := range refs {
		if id == 0 {
			continue
		}
		r, col := int(id&^sameScale)-1, (g%width)*q.G
		dst := a[g*q.G:][:q.G]
		if r >= first {
			copy(dst, a[(r-first)*k+col:][:q.G])
			continue
		}
		start := t.Off + r/16*8*k + col*8 + (r%16)*4
		for j := 0; j < q.G; j += 8 {
			for l := range 4 {
				z := b[start+j*8+l]
				dst[j+l], dst[j+l+4] = int8(z&15)-8, int8(z>>4)-8
			}
		}
	}
	return a
}
