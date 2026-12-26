//go:build qwf

package main

import (
	q "github.com/ieee0824/pi-llm/internal/qwen"
)

func init() {
	register("ends", func(pg page, a []int8, b int) ([]byte, parts) { return packEnds(pg, a, b, 0) }, unpackEnds)
}

type extremeSet struct {
	neg             []int8
	pos             [2][]int8
	core, low, high []int8
}

func groupTags(pg page, config byte) []uint8 {
	// Use exponent and high mantissa bits as an integer log proxy.
	// Row baselines suppress amplitude differences between output channels.
	// Test whether subtracting input-column effects as well helps.
	g := pg.k / q.G
	n := pg.m * g
	m := make([]int, n)
	row, col := make([]int, pg.m), make([]int, g)
	total := 0
	for i := range m {
		v := int(q.LE.Uint32(pg.sc[4*i:])&0x7fffffff) >> 8
		m[i] = v
		row[i/g] += v
		col[i%g] += v
		total += v
	}
	groups := [...]int{8, 4, 12, 16}[config&3]
	if config == 16 {
		groups = 2
	}
	tags := make([]uint8, n)
	for i, x := range m {
		if pg.refs != nil && pg.refs[i] != 0 {
			tags[i] = 255
			continue
		}
		baseline := row[i/g] / g
		switch (config >> 2) & 3 {
		case 1:
			baseline += col[i%g]/pg.m - total/n
		case 2:
			baseline = col[i%g] / pg.m
		case 3:
			baseline = total / n
		}
		v := groups/2 + (((x - baseline) * groups) >> 16)
		tags[i] = byte(max(0, min(groups-1, v)))
	}
	return tags
}

// Use the actual alphabet size for short count streams including the
// case of no symbols. Decoding never depends on a histogram outside p.
func putCounts(p []byte, x []int8) []byte {
	if len(x) == 0 {
		return p
	}
	var maxValue int8
	for _, v := range x {
		maxValue = max(v, maxValue)
	}
	p = append(p, byte(maxValue))
	if maxValue == 0 {
		return p
	}
	return stream(p, x, int(maxValue)+1)
}
func getCounts(p *[]byte, n int) []int8 {
	if n == 0 {
		return nil
	}
	m := takeData(p, 1)[0]
	if m == 0 {
		return make([]int8, n)
	}
	must(m <= 32, "invalid group count")
	return pop(p, n, int(m)+1)
}

func packEnds(pg page, a []int8, b int, config byte) ([]byte, parts) {
	tags := groupTags(pg, config)
	var groups [16]extremeSet
	half := int8(1 << (b - 1))
	var rw rankWriter
	for g, t := range tags {
		if t == 255 {
			continue
		}
		s := &groups[t]
		n, r := 0, 0
		var neg, pos uint32
		for i, v := range a[g*32:][:32] {
			switch v {
			case -8:
				n++
				neg += combos[i][n]
			case 7:
				r++
				pos += combos[i-n][r]
			default:
				if b == 4 {
					// Matched control. Both extrema are already known.
					s.core = append(s.core, v+7)
					continue
				}
				val := min(half-1, max(-half, v))
				s.core = append(s.core, val+half)
				if val == -half {
					s.low = append(s.low, val-v)
				}
				if val == half-1 {
					s.high = append(s.high, v-val)
				}
			}
		}
		s.neg = append(s.neg, int8(n))
		idx := min(1, n)
		s.pos[idx] = append(s.pos[idx], int8(r))
		rw.rank(neg, combos[32][n])
		rw.rank(pos, combos[32-n][r])
	}
	c := parts{Position: 1}
	p := make([]byte, 1, len(a)/2)
	p[0] = config
	for _, s := range groups {
		if len(s.neg) == 0 {
			continue
		}
		n := len(p)
		p = putCounts(p, s.neg)
		for _, x := range s.pos {
			p = putCounts(p, x)
		}
		c.Position += len(p) - n
		n = len(p)
		if b == 4 {
			p = stream(p, s.core, 14)
			c.Base += len(p) - n
			continue
		}
		p = stream(p, s.core, 1<<b)
		c.Base += len(p) - n
		n = len(p)
		p = stream(p, s.low, 8-int(half))
		p = stream(p, s.high, 8-int(half))
		c.Corrections += len(p) - n
	}
	rank := finishBits(&rw)
	c.Position += len(rank)
	return append(p, rank...), c
}

func unpackEnds(pg page, p []byte, b int) []int8 {
	config := takeData(&p, 1)[0]
	must(config <= 16, "unknown context")
	tags := groupTags(pg, config)
	var count [16]int
	for _, t := range tags {
		if t != 255 {
			count[t]++
		}
	}
	half := int8(1 << (b - 1))
	var groups [16]extremeSet
	for t, n := range count {
		if n == 0 {
			continue
		}
		s := &groups[t]
		s.neg = getCounts(&p, n)
		size := 32 * n
		var counts [2]int
		for _, x := range s.neg {
			counts[min(1, x)]++
			size -= int(x)
		}
		for j, l := range counts {
			s.pos[j] = getCounts(&p, l)
			for _, x := range s.pos[j] {
				size -= int(x)
			}
		}
		must(size >= 0, "negative stream size")
		if b == 4 {
			s.core = pop(&p, size, 14)
			continue
		}
		s.core = pop(&p, size, 1<<b)
		l, h := 0, 0
		for _, v := range s.core {
			if v == 0 {
				l++
			}
			if v == 2*half-1 {
				h++
			}
		}
		s.low = pop(&p, l, 8-int(half))
		s.high = pop(&p, h, 8-int(half))
	}
	a := make([]int8, pg.m*pg.k)
	rr := rankReader{p: p}
	for g, t := range tags {
		if t == 255 {
			continue
		}
		s := &groups[t]
		n := int(next(&s.neg))
		k := int(next(&s.pos[min(n, 1)]))
		negative := rr.mask(32, n)
		positive := rr.mask(32-n, k)
		for i := range 32 {
			at := g*32 + i
			if negative&(1<<i) != 0 {
				a[at] = -8
				continue
			}
			if positive&1 != 0 {
				a[at] = 7
			} else if b == 4 {
				a[at] = next(&s.core) - 7
			} else {
				x := next(&s.core) - half
				if x == -half {
					x -= next(&s.low)
				} else if x == half-1 {
					x += next(&s.high)
				}
				a[at] = x
			}
			positive >>= 1
		}
	}
	exhausted(&rr)
	for _, s := range groups {
		must(len(s.core)+len(s.low)+len(s.high)+len(s.neg)+len(s.pos[0])+len(s.pos[1]) == 0, "unused data")
	}
	return a
}

// Candidate list frozen after the probe on development pages. No global
// training or probability table is needed to read a tuned archive.
func trialConfigs(n int) []byte {
	if n <= 1024*1024 {
		return []byte{0, 1, 2, 4, 5, 9, 13, 16}
	}
	return []byte{0, 1, 2, 4, 5, 9, 13}
}
func init() {
	register("tune", func(pg page, a []int8, b int) ([]byte, parts) {
		var best []byte
		var cost parts
		for _, cfg := range trialConfigs(len(a)) {
			data, s := packEnds(pg, a, b, cfg)
			if best == nil || len(data) < len(best) {
				best = data
				cost = s
			}
		}
		return best, cost
	}, unpackEnds)
}
