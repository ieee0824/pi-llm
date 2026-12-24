//go:build qwf

// This adapter is installed only into a temporary git archive of fmatrix.
// It serializes the otherwise private EntropyLeft fields, without changing
// the packing, frequency fitting or multiplication in FMatrix.
package lowbit

import "encoding/binary"

func (e *EntropyLeft) StudyExport() []byte {
	le := binary.LittleEndian
	p := make([]byte, 0, e.Bytes()+4)
	p = le.AppendUint32(p, uint32(e.States()))
	for _, x := range e.sum {
		p = le.AppendUint32(p, uint32(x))
	}
	for _, x := range e.table {
		p = le.AppendUint32(p, x)
	}
	for _, x := range e.state {
		p = le.AppendUint32(p, x)
	}
	for _, x := range e.words {
		p = le.AppendUint16(p, x)
	}
	return p
}

// The input is a study file, not an untrusted network stream. Decode using
// the bounds-checked Go path and verify row sums and final states.
func StudyImport(p []byte, m, k int) ([]int8, error) {
	le := binary.LittleEndian
	read := func() uint32 { z := le.Uint32(p); p = p[4:]; return z }
	n := int(read())
	if (n != 4 && n != 8 && n != 16) || m%8 != 0 || k%16 != 0 || len(p) < 4*(m+ansSlots+n)+2 || len(p)%2 != 0 {
		return nil, ErrShape
	}
	e := EntropyLeft{m: m, k: k, width: 4, pitch: k, table: new(ansTable), sum: make([]int32, m), state: make([]uint32, n)}
	for i := range e.sum {
		e.sum[i] = int32(read())
	}
	for i := range e.table {
		e.table[i] = read()
	}
	for i := range e.state {
		e.state[i] = read()
	}
	for len(p) != 0 {
		e.words = append(e.words, le.Uint16(p))
		p = p[2:]
	}
	d := e.cursor()
	x := Left{m: m, k: k, width: 4, pitch: k, data: make([]int8, m*k/2)}
	d.decodeGo(x.data, e.table)
	if len(d.words) != 1 || d.words[0] != 0 {
		return nil, ErrShape
	}
	for _, v := range d.state[:n] {
		if v != ansBase {
			return nil, ErrShape
		}
	}
	a := make([]int8, m*k)
	if err := x.Unpack(a); err != nil {
		return nil, err
	}
	for i := range m {
		var s int32
		for _, v := range a[i*k:][:k] {
			s += int32(v)
		}
		if s != e.sum[i] {
			return nil, ErrShape
		}
	}
	return a, nil
}

// StudyStream reuses FMatrix's unmodified frequency model, encoder and Go
// decoder. The custom file stores just the non-expanded histogram (4, 16,
// 33 or 256 symbols) and four lanes, and zero pads to a full strip.
func StudyStream(src []int8, alphabet int) []byte {
	if len(src) == 0 {
		return nil
	}
	if pad := (-len(src)) & 15; pad != 0 {
		src = append(src, make([]int8, pad)...)
	}
	var hist frequencies
	for _, v := range src {
		hist[byte(v)]++
	}
	freq := normalize(&hist, ansSlots)
	var table ansTable
	enc := table.build(&freq)
	var state [4]uint32
	words := make([]uint16, len(src))
	n := enc.encode(src, words, state[:])
	le := binary.LittleEndian
	p := make([]byte, 0, 2*alphabet+16+n*2)
	for _, v := range freq[:alphabet] {
		p = le.AppendUint16(p, uint16(v))
	}
	for _, v := range state {
		p = le.AppendUint32(p, v)
	}
	for _, v := range words[len(words)-n:] {
		p = le.AppendUint16(p, v)
	}
	return p
}
func StudyDecode(p []byte, size, alphabet int) ([]int8, error) {
	if size == 0 && len(p) == 0 {
		return nil, nil
	}
	if size <= 0 || len(p) < 2*alphabet+16 || len(p)%2 != 0 {
		return nil, ErrShape
	}
	var freq frequencies
	var total int
	le := binary.LittleEndian
	for i := range alphabet {
		freq[i] = uint32(le.Uint16(p))
		total += int(freq[i])
		p = p[2:]
	}
	if total != ansSlots {
		return nil, ErrShape
	}
	var table ansTable
	table.build(&freq)
	d := ansCursor{lanes: 4}
	for i := range d.lanes {
		d.state[i] = le.Uint32(p)
		p = p[4:]
	}
	d.words = make([]uint16, len(p)/2+1)
	for i := range len(p) / 2 {
		d.words[i] = le.Uint16(p[2*i:])
	}
	dst := make([]int8, (size+15)&^15)
	d.decodeGo(dst, &table)
	if len(d.words) != 1 {
		return nil, ErrShape
	}
	for _, x := range d.state[:4] {
		if x != ansBase {
			return nil, ErrShape
		}
	}
	for _, x := range dst[size:] {
		if x != 0 {
			return nil, ErrShape
		}
	}
	return dst[:size], nil
}
func (l *Left) StudyData() []int8 { return l.data }
func StudyDigits(p []int8, m, k int) ([]int8, error) {
	if m%8 != 0 || k%16 != 0 || len(p) != m*k/2 {
		return nil, ErrShape
	}
	l := Left{m: m, k: k, width: 4, pitch: k, data: p}
	a := make([]int8, m*k)
	return a, l.Unpack(a)
}
