//go:build qwf

package main

// wrap stores an explicit residual mask. clip and peak locate candidates
// from the two extreme codes in the base. A residual amplitude of zero
// means that the exact coefficient already equals that edge.
type strata struct {
	hits, base, lower, upper []int8
}

func init() {
	register("wrap", func(pg page, a []int8, b int) ([]byte, parts) { return packGroups(pg, a, b, "wrap") }, func(pg page, x []byte, b int) []int8 { return unpackGroups(pg, x, b, "wrap") })
	register("clip", func(pg page, a []int8, b int) ([]byte, parts) { return packGroups(pg, a, b, "clip") }, func(pg page, x []byte, b int) []int8 { return unpackGroups(pg, x, b, "clip") })
	register("peak", func(pg page, a []int8, b int) ([]byte, parts) { return packGroups(pg, a, b, "peak") }, func(pg page, x []byte, b int) []int8 { return unpackGroups(pg, x, b, "peak") })
}
func packGroups(pg page, a []int8, b int, kind string) ([]byte, parts) {
	tags, count := remainderTags(pg.sc, pg.k, pg.refs)
	var st [8]strata
	var rw rankWriter
	half := int8(1 << (b - 1))
	for t, n := range count {
		s := &st[t]
		s.base = make([]int8, 0, 32*n)
		if kind == "peak" {
			s.hits = make([]int8, 0, n)
		}
		if kind == "wrap" {
			s.lower = make([]int8, 0, 32*n)
		}
	}
	for g, t := range tags {
		if t == 255 {
			continue
		}
		s := &st[t]
		n := 0
		var rank uint32
		for j, x := range a[g*32:][:32] {
			if kind == "peak" && x == -8 {
				n++
				rank += combos[j][n]
				continue
			}
			if kind == "wrap" {
				lo, d := splitMod(x, b)
				s.base = append(s.base, int8(lo))
				if d == 0 {
					s.lower = append(s.lower, 0)
				} else {
					s.lower = append(s.lower, 1)
					if b == 2 {
						s.upper = append(s.upper, int8(d-1))
					}
				}
			} else {
				c := max(-half, min(half-1, x))
				s.base = append(s.base, c+half)
				if c == -half {
					s.lower = append(s.lower, c-x)
				}
				if c == half-1 {
					s.upper = append(s.upper, x-c)
				}
			}
		}
		if kind == "peak" {
			s.hits = append(s.hits, int8(n))
			rw.rank(rank, combos[32][n])
		}
	}
	var c parts
	p := make([]byte, 0, len(a)/2)
	for t, n := range count {
		if n == 0 {
			continue
		}
		s := &st[t]
		i := len(p)
		if kind == "peak" {
			p = stream(p, s.hits, 33)
			c.Position += len(p) - i
		}
		i = len(p)
		p = stream(p, s.base, 1<<b)
		c.Base += len(p) - i
		i = len(p)
		if kind == "wrap" {
			p = stream(p, s.lower, 2)
			c.Position += len(p) - i
			i = len(p)
			if b == 2 {
				p = stream(p, s.upper, 3)
			}
		} else {
			p = stream(p, s.lower, 9-int(half))
			p = stream(p, s.upper, 9-int(half))
		}
		c.Corrections += len(p) - i
	}
	rank := finishBits(&rw)
	c.Position += len(rank)
	return append(p, rank...), c
}
func next(v *[]int8) int8 { x := (*v)[0]; *v = (*v)[1:]; return x }
func unpackGroups(pg page, p []byte, b int, kind string) []int8 {
	tags, count := remainderTags(pg.sc, pg.k, pg.refs)
	var st [8]strata
	half := int8(1 << (b - 1))
	for t, n := range count {
		if n == 0 {
			continue
		}
		s := &st[t]
		size := n * 32
		if kind == "peak" {
			s.hits = pop(&p, n, 33)
			for _, h := range s.hits {
				size -= int(h)
			}
		}
		s.base = pop(&p, size, 1<<b)
		if kind == "wrap" {
			s.lower = pop(&p, size, 2)
			if b == 2 {
				nnz := 0
				for _, v := range s.lower {
					nnz += int(v)
				}
				s.upper = pop(&p, nnz, 3)
			}
		} else {
			l, u := 0, 0
			for _, x := range s.base {
				if x == 0 {
					l++
				}
				if x == half*2-1 {
					u++
				}
			}
			s.lower = pop(&p, l, 9-int(half))
			s.upper = pop(&p, u, 9-int(half))
		}
	}
	rr := rankReader{p: p}
	a := make([]int8, len(tags)*32)
	for g, t := range tags {
		if t == 255 {
			continue
		}
		s := &st[t]
		var mask uint32
		if kind == "peak" {
			mask = rr.mask(32, int(next(&s.hits)))
		}
		group := a[g*32:][:32]
		for j := range group {
			if mask&(1<<j) != 0 {
				group[j] = -8
				continue
			}
			v := next(&s.base)
			if kind == "wrap" {
				d := next(&s.lower)
				if b == 2 && d != 0 {
					d += next(&s.upper)
				}
				group[j] = combineMod(uint32(v), uint32(d), b)
			} else {
				x := v - half
				if x == -half {
					x -= next(&s.lower)
				} else if x == half-1 {
					x += next(&s.upper)
				}
				group[j] = x
			}
		}
	}
	exhausted(&rr)
	for _, s := range st {
		must(len(s.base)+len(s.lower)+len(s.upper)+len(s.hits) == 0, "unused residuals")
	}
	return a
}
