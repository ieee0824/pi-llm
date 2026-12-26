//go:build qwf

package main

func init() {
	register("flag", packFlag, unpackFlag)
	register("direct", packDirect, unpackDirect)
}

func packFlag(pg page, a []int8, b int) ([]byte, parts) {
	data, c := fixedPack(a, b, true)
	p := data[c.Base:]
	bits := takeData(&p, (len(a)/128+7)/8)
	x := make([]int8, len(a)/128)
	for j := range x {
		x[j] = int8((bits[j/8] >> (j & 7)) & 1)
	}
	z := stream(nil, x, 2)
	c.Position += len(z) - len(bits)
	dst := make([]byte, 0, c.bytes())
	dst = append(dst, data[:c.Base]...)
	dst = append(dst, z...)
	return append(dst, p...), c
}
func unpackFlag(pg page, p []byte, b int) []int8 {
	n := pg.m * pg.k
	base := takeData(&p, n*b/8)
	flags := pop(&p, n/128, 2)
	raw := make([]byte, (len(flags)+7)/8)
	for i, x := range flags {
		raw[i/8] |= byte(x) << (i & 7)
	}
	return fixedUnpack(append(append(base, raw...), p...), n, b, true)
}

// Keep a directly indexable base. The decoder can recover the bin and
// the correction's sign from that base and the already stored scales.
func packDirect(pg page, a []int8, b int) ([]byte, parts) {
	tags, _ := classes(pg.sc, pg.k, true)
	var groups [8][8][]int8
	base := rankWriter{p: make([]byte, 0, len(a)*b/8)}
	for j, x := range a {
		lo, d := splitMod(x, b)
		base.put(lo, b)
		bucket := &groups[tags[j/32]][lo]
		*bucket = append(*bucket, int8(d))
	}
	p := finishBits(&base)
	n := len(p)
	for _, row := range groups {
		for _, x := range row[:1<<b] {
			p = stream(p, x, 16>>b)
		}
	}
	return p, parts{Base: n, Corrections: len(p) - n}
}
func unpackDirect(pg page, p []byte, b int) []int8 {
	tags, _ := classes(pg.sc, pg.k, true)
	out := make([]int8, pg.m*pg.k)
	base := rankReader{p: takeData(&p, len(out)*b/8)}
	var counts [8][8]int
	for j := range out {
		v := base.get(b)
		out[j] = int8(v)
		counts[tags[j/32]][v]++
	}
	exhausted(&base)
	var groups [8][8][]int8
	for t, row := range counts {
		for k, n := range row[:1<<b] {
			groups[t][k] = pop(&p, n, 16>>b)
		}
	}
	for j, x := range out {
		d := next(&groups[tags[j/32]][x])
		out[j] = combineMod(uint32(x), uint32(d), b)
	}
	must(len(p) == 0, "leftover direct bytes")
	return out
}
