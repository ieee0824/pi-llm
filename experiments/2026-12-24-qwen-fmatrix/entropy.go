//go:build qwf

package main

import (
	"fmatrix/lowbit"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math/bits"
)

func encodeVector(p []byte) []byte {
	out := make([]byte, len(p)/2)
	for i := 0; i < len(p); i += 4 {
		must(q.LE.Uint16(p[i:]) == 0, "vector is not exactly BF16")
		copy(out[i/2:], p[i+2:i+4])
	}
	return out
}
func decodeVector(dst, p []byte) {
	clear(dst)
	for i := 0; i < len(dst); i += 4 {
		copy(dst[i+2:i+4], p[i/2:])
	}
}

func stream(dst []byte, x []int8, n int) []byte {
	body := lowbit.StudyStream(x, n)
	dst = q.LE.AppendUint32(dst, uint32(len(body)))
	return append(dst, body...)
}
func pop(p *[]byte, size, n int) []int8 {
	l := int(q.LE.Uint32(*p))
	data := (*p)[4:][:l]
	*p = (*p)[4+l:]
	out, err := lowbit.StudyDecode(data, size, n)
	check(err)
	return out
}

// The lower 16 mantissa bits remain verbatim. Code the two high byte
// planes independently without changing any signed FP32 values.
func packScales(sc []byte) []byte {
	p := make([]byte, len(sc)/2, len(sc))
	high := make([]int8, len(sc)/4)
	for j := range high {
		copy(p[j*2:j*2+2], sc[j*4:])
	}
	for i := 2; i < 4; i++ {
		for j := range high {
			high[j] = int8(sc[j*4+i])
		}
		p = stream(p, high, 256)
	}
	return p
}
func unpackScales(sc, p []byte) {
	for j := range len(sc) / 4 {
		copy(sc[j*4:j*4+2], p[2*j:])
	}
	p = p[len(sc)/2:]
	for i := 2; i < 4; i++ {
		for j, v := range pop(&p, len(sc)/4, 256) {
			sc[j*4+i] = byte(v)
		}
	}
	must(len(p) == 0, "extra scale data")
}

// Split groups by log magnitude relative to the row mean. Integer-only,
// deterministic and implicit from the already decoded QW41 multipliers.
func classes(sc []byte, k int, conditional bool) ([]uint8, [8]int) {
	var count [8]int
	n := len(sc) / 4
	tag := make([]uint8, n)
	if !conditional {
		count[0] = n
		return tag, count
	}
	width := k / q.G
	for start := 0; start < n; start += width {
		var sum int
		mag := func(i int) int { return int(q.LE.Uint32(sc[4*i:])&0x7fffffff) >> 8 }
		for i := range width {
			sum += mag(start + i)
		}
		center := sum / width
		for i := range width {
			j := min(7, max(0, 4+((mag(start+i)-center)>>13)))
			tag[start+i] = uint8(j)
			count[j]++
		}
	}
	return tag, count
}

type groupSet struct{ flags, values []int8 }

func packANS(mode int, a []int8, m, k int, sc []byte) []byte {
	if mode == pair4 {
		x, err := lowbit.PackLeft(a, m, k, 4)
		check(err)
		return lowbit.StudyStream(x.StudyData(), 256)
	}
	sparse := mode == split4 || mode == ctxSplit
	tags, counts := classes(sc, k, mode == ctx4 || mode == ctxSplit)
	var list [8]groupSet
	for i, n := range counts {
		list[i].values = make([]int8, 0, n*q.G)
		if sparse {
			list[i].flags = make([]int8, 0, n*q.G/4)
		}
	}
	for g, t := range tags {
		x := &list[t]
		row := a[g*q.G:][:q.G]
		if !sparse {
			for _, v := range row {
				x.values = append(x.values, v+8)
			}
			continue
		}
		for j := 0; j < q.G; j += 4 {
			var mask int8
			for i, v := range row[j:][:4] {
				if v != 0 {
					x.values = append(x.values, v+8)
					mask |= 1 << i
				}
			}
			x.flags = append(x.flags, mask)
		}
	}
	p := make([]byte, 0, len(a)/2)
	for i, n := range counts {
		if n == 0 {
			continue
		}
		if sparse {
			p = stream(p, list[i].flags, 16)
		}
		p = stream(p, list[i].values, 16)
	}
	return p
}
func unpackANS(mode int, p []byte, m, k int, sc []byte) []int8 {
	if mode == pair4 {
		x, err := lowbit.StudyDecode(p, m*k/2, 256)
		check(err)
		a, err := lowbit.StudyDigits(x, m, k)
		check(err)
		return a
	}
	sparse := mode == split4 || mode == ctxSplit
	tags, counts := classes(sc, k, mode == ctx4 || mode == ctxSplit)
	var list [8]groupSet
	for i, n := range counts {
		if n == 0 {
			continue
		}
		total := n * q.G
		if sparse {
			list[i].flags = pop(&p, total/4, 16)
			total = 0
			for _, v := range list[i].flags {
				total += bits.OnesCount8(byte(v))
			}
		}
		list[i].values = pop(&p, total, 16)
	}
	must(len(p) == 0, "trailing bytes in group stream")
	a := make([]int8, m*k)
	for g, t := range tags {
		x := &list[t]
		row := a[g*q.G:][:q.G]
		if !sparse {
			for j, v := range x.values[:q.G] {
				row[j] = v - 8
			}
			x.values = x.values[q.G:]
			continue
		}
		for j, flag := range x.flags[:q.G/4] {
			for u := byte(flag); u != 0; u &= u - 1 {
				row[j*4+bits.TrailingZeros8(u)] = x.values[0] - 8
				x.values = x.values[1:]
			}
		}
		x.flags = x.flags[q.G/4:]
	}
	return a
}
