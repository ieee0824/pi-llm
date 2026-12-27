package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type row struct {
	id, bits int
	words    []uint32
}

func code(c byte) (uint32, int) {
	switch {
	case c >= 6 && c <= 9:
		return uint32(c - 6), 3
	case c >= 4 && c <= 11:
		return 8 | uint32(c&3), 4
	default:
		return 24 | uint32(c&7), 5
	}
}

func decode(v uint32) (byte, int) {
	if v>>31 == 0 {
		return byte(v>>29) + 6, 3
	}
	if v>>30 == 2 {
		x := byte(v>>28) & 3
		return x + 4 + ((x & 2) << 1), 4
	}
	x := byte(v>>27) & 7
	return x + ((x & 4) << 1), 5
}

func get(data []byte, t q.Tensor, r, c int) byte {
	i := t.Off + (r/16)*16*t.Cols/2 + r%16*4 + c/8*64 + c%4
	return data[i] >> (c & 4) & 15
}

func rows(data []byte, t q.Tensor) []row {
	a := make([]row, t.Rows)
	for i := range a {
		r := row{id: i, words: make([]uint32, (5*t.Cols+31)/32+1)}
		for c := 0; c < t.Cols; c++ {
			v, n := code(get(data, t, i, c))
			j, b := r.bits/32, r.bits%32
			w := uint64(v) << (64 - n - b)
			r.words[j] |= uint32(w >> 32)
			r.words[j+1] |= uint32(w)
			r.bits += n
		}
		r.words = r.words[:(r.bits+31)/32]
		a[i] = r
	}
	return a
}

func align(x int) int { return (x + 63) &^ 63 }

type stats struct{ n, raw, payload, headers, scales, verified int }

func (s *stats) run(data []byte, t q.Tensor, src []row, scope int) {
	a := slices.Clone(src)
	if scope > 0 {
		for group := range slices.Chunk(a, scope) {
			slices.SortStableFunc(group, func(x, y row) int { return x.bits - y.bits })
		}
	}
	var stream []uint32
	var starts []uint32
	var ids []uint16
	var scales []uint32
	for chunk := range slices.Chunk(a, 16) {
		starts = append(starts, uint32(len(stream)))
		width := 0
		for _, r := range chunk {
			width = max(width, len(r.words))
			if scope > 0 {
				ids = append(ids, uint16(r.id))
			}
			for k := range t.Cols / q.G {
				scales = append(scales, q.LE.Uint32(data[t.Scales+4*(r.id*t.Cols/q.G+k):]))
			}
		}
		for j := range width {
			for _, r := range chunk {
				var v uint32
				if j < len(r.words) {
					v = r.words[j]
				}
				stream = append(stream, v)
			}
		}
	}
	// Unpack from serialized arrays; each row stops after the known column count.
	seen := make([]bool, t.Rows)
	for i := range t.Rows {
		r := i
		if scope > 0 {
			r = int(ids[i])
		}
		if seen[r] {
			panic("duplicate row")
		}
		seen[r] = true
		for k := range t.Cols / q.G {
			if scales[i*(t.Cols/q.G)+k] != q.LE.Uint32(data[t.Scales+4*(r*t.Cols/q.G+k):]) {
				panic("scale")
			}
		}
		base := int(starts[i/16]) + i%16
		end := len(stream)
		if i/16+1 < len(starts) {
			end = int(starts[i/16+1])
		}
		offset := 0
		for c := range t.Cols {
			j, b := base+16*(offset/32), offset%32
			if j >= end {
				panic("short row")
			}
			w := stream[j] << b
			if b > 27 && j+16 < end {
				w |= stream[j+16] >> (32 - b)
			}
			v, n := decode(w)
			if v != get(data, t, r, c) || (b+n > 32 && j+16 >= end) {
				panic("coefficient")
			}
			offset += n
			s.verified++
		}
	}
	s.n++
	s.raw += t.Cols * t.Rows / 2
	s.payload += len(stream) * 4
	s.headers += align(4*len(starts)) + align(2*len(ids))
	s.scales += 4 * len(scales)
}
func (s stats) report(name, label string) {
	orig := s.raw + s.scales
	total := s.payload + s.headers + s.scales
	delta := orig - total
	ms := float64(delta) / 3.4e6
	oneIssue := float64(s.verified) / (16 * 12 * 75000)
	fmt.Printf("%s\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.5f\t%.6f\t%.6f\n", name, label, s.n, s.verified, orig, s.payload, s.headers, s.scales, total, 100*float64(delta)/float64(orig), ms, oneIssue)
}
func main() {
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		panic(err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(data)) != "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf" {
		panic("model")
	}
	var totals [3]stats
	names := []string{"original", "192", "all"}
	fmt.Println("tensor\tscope\tmatrices\tverified\traw_with_scales\tstream\theader\tscales\ttotal\tsaved_pct\tsaved_ms_3.4\tserial_1_issue_ms")
	for _, t := range q.Layout() {
		if !strings.Contains(t.Key, "mlp.") {
			continue
		}
		a := rows(data, t)
		for i, scope := range []int{0, 192, t.Rows} {
			var s stats
			s.run(data, t, a, scope)
			s.report(t.Key, names[i])
			u := &totals[i]
			u.n += s.n
			u.raw += s.raw
			u.payload += s.payload
			u.headers += s.headers
			u.scales += s.scales
			u.verified += s.verified
		}
	}
	for i, s := range totals {
		if s.n != 72 || s.verified != 313786368 || s.raw+s.scales != 196116480 {
			panic("coverage")
		}
		s.report("total", names[i])
	}
}
