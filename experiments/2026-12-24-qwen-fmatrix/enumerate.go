//go:build qwf

package main

import (
	"math/bits"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

var combos = func() (c [33][33]uint32) {
	for n := range 33 {
		c[n][0] = 1
		for k := 1; k <= n; k++ {
			c[n][k] = c[n-1][k-1] + c[n-1][k]
		}
	}
	return
}()

type rankWriter struct {
	p   []byte
	buf uint64
	n   int
}

func (b *rankWriter) put(x uint32, width int) {
	b.buf |= uint64(x) << b.n
	b.n += width
	for b.n >= 8 {
		b.p = append(b.p, byte(b.buf))
		b.buf >>= 8
		b.n -= 8
	}
}
func (b *rankWriter) rank(x, span uint32) {
	must(x < span, "bad combination")
	n := bits.Len32(span) - 1
	short := uint32(2<<n) - span
	if x < short {
		b.put(x, n)
		return
	}
	x += short
	b.put(x>>1, n)
	b.put(x&1, 1)
}

type rankReader struct {
	p   []byte
	buf uint64
	n   int
}

func (b *rankReader) get(width int) uint32 {
	for b.n < width {
		b.buf |= uint64(b.p[0]) << b.n
		b.p = b.p[1:]
		b.n += 8
	}
	x := uint32(b.buf) & ((1 << width) - 1)
	b.buf >>= width
	b.n -= width
	return x
}
func (b *rankReader) mask(total, k int) uint32 {
	must(k <= total && k >= 0, "invalid exception count")
	span := combos[total][k]
	n := bits.Len32(span) - 1
	cut := uint32(2<<n) - span
	x := b.get(n)
	if x >= cut {
		x = 2*x + b.get(1) - cut
	}
	var mask uint32
	for i := total - 1; k != 0; i-- {
		if t := combos[i][k]; x >= t {
			x -= t
			mask |= 1 << i
			k--
		}
	}
	must(x == 0, "invalid combination rank")
	return mask
}

type rareList struct {
	first, last, values []int8
	buckets             [3][]int8
}

func packRare(mode int, a []int8, k int, sc []byte) []byte {
	return packRemainder(mode, a, k, sc, nil)
}
func remainderTags(sc []byte, k int, refs []uint32) ([]uint8, [8]int) {
	tags, count := classes(sc, k, true)
	for i, v := range refs {
		if v != 0 {
			count[tags[i]]--
			tags[i] = 255
		}
	}
	return tags, count
}
func packRemainder(mode int, a []int8, k int, sc []byte, refs []uint32) []byte {
	first := int8(-8)
	if mode == enumZero {
		first = 0
	}
	tags, count := remainderTags(sc, k, refs)
	var streams [8]rareList
	for t, n := range count {
		streams[t].first = make([]int8, 0, n)
		if mode == enumBoth {
			streams[t].last = make([]int8, 0, n)
		}
		streams[t].values = make([]int8, 0, n*q.G)
	}
	var rw rankWriter
	for g, t := range tags {
		if t == 255 {
			continue
		}
		v := &streams[t]
		c, d := 0, 0
		var r, s uint32
		for i, x := range a[g*q.G:][:q.G] {
			if x == first {
				c++
				r += combos[i][c]
			} else if mode == enumBoth && x == 7 {
				d++
				s += combos[i-c][d]
			} else {
				v.values = append(v.values, x+8)
			}
		}
		if mode == enumCond {
			j := min(c, 2)
			offset := len(v.values) - (q.G - c)
			v.buckets[j] = append(v.buckets[j], v.values[offset:]...)
			v.values = v.values[:offset]
		}
		v.first = append(v.first, int8(c))
		rw.rank(r, combos[32][c])
		if mode == enumBoth {
			v.last = append(v.last, int8(d))
			rw.rank(s, combos[32-c][d])
		}
	}
	if rw.n > 0 {
		rw.p = append(rw.p, byte(rw.buf))
	}
	p := make([]byte, 0, len(a)/2)
	for i, n := range count {
		if n == 0 {
			continue
		}
		v := streams[i]
		p = stream(p, v.first, 33)
		if mode == enumBoth {
			p = stream(p, v.last, 33)
		}
		if mode == enumCond {
			for _, x := range v.buckets {
				p = stream(p, x, 16)
			}
		} else {
			p = stream(p, v.values, 16)
		}
	}
	return append(p, rw.p...)
}
func unpackRare(mode int, p []byte, m, k int, sc []byte) []int8 {
	return unpackRemainder(mode, p, m, k, sc, nil)
}
func unpackRemainder(mode int, p []byte, m, k int, sc []byte, refs []uint32) []int8 {
	first := int8(-8)
	if mode == enumZero {
		first = 0
	}
	tags, count := remainderTags(sc, k, refs)
	var streams [8]rareList
	for i, n := range count {
		if n == 0 {
			continue
		}
		v := &streams[i]
		v.first = pop(&p, n, 33)
		total := n * q.G
		for _, x := range v.first {
			total -= int(x)
		}
		if mode == enumBoth {
			v.last = pop(&p, n, 33)
			for _, x := range v.last {
				total -= int(x)
			}
		}
		if mode == enumCond {
			var size [3]int
			for _, n := range v.first {
				size[min(2, n)] += q.G - int(n)
			}
			for j, n := range size {
				v.buckets[j] = pop(&p, n, 16)
			}
		} else {
			v.values = pop(&p, total, 16)
		}
	}
	var rr = rankReader{p: p}
	out := make([]int8, m*k)
	for g, t := range tags {
		if t == 255 {
			continue
		}
		v := &streams[t]
		c := int(v.first[0])
		v.first = v.first[1:]
		mask := rr.mask(32, c)
		var tail uint32
		if mode == enumBoth {
			tail = rr.mask(32-c, int(v.last[0]))
			v.last = v.last[1:]
		}
		values := v.values
		if mode == enumCond {
			values = v.buckets[min(c, 2)]
		}
		row := out[g*q.G:][:q.G]
		for i := range row {
			if mask&(1<<i) != 0 {
				row[i] = first
				continue
			}
			if tail&1 != 0 {
				row[i] = 7
			} else {
				row[i] = values[0] - 8
				values = values[1:]
			}
			tail >>= 1
		}
		if mode == enumCond {
			v.buckets[min(c, 2)] = values
		} else {
			v.values = values
		}
	}
	must(len(rr.p) == 0 && rr.buf == 0, "extra position bits")
	for _, v := range streams {
		must(len(v.values)+len(v.buckets[0])+len(v.buckets[1])+len(v.buckets[2]) == 0, "leftover digits")
	}
	return out
}

func rareStats(b []byte) {
	hist := map[string]*[33]int{}
	for _, t := range q.Layout() {
		if t.Cols == 0 {
			continue
		}
		keys := []string{"-8", "7", role(t) + "/-8", role(t) + "/7"}
		for _, key := range keys {
			if hist[key] == nil {
				hist[key] = new([33]int)
			}
		}
		blocks(b, t, func(r, m, k int, raw, sc []byte) {
			a := codes(raw, m, k)
			for i := 0; i < len(a); i += q.G {
				neg, pos := 0, 0
				for _, x := range a[i:][:q.G] {
					if x == -8 {
						neg++
					}
					if x == 7 {
						pos++
					}
				}
				hist[keys[0]][neg]++
				hist[keys[1]][pos]++
				hist[keys[2]][neg]++
				hist[keys[3]][pos]++
			}
		})
	}
	save("edges.json", hist)
}
