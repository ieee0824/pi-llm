// Cost and lossless weight reconstruction for selective bit-plane sums.
// This is an offline CPU experiment, not a timing model or a QPU kernel.
package main

import (
	"flag"
	"fmt"
	"math/bits"
	"runtime"
	"sync"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	cols     = 16
	rows     = 64
	planes   = 4
	capTable = 32
	symbols  = cols + capTable
	tileSize = cols * rows
)

// Bit r of a[p] marks one 16-term expression, bit plane p of row r.
// Planes 0,1,2 have multipliers 1,2,4. Plane 3 has multiplier -8.
type bitmap [planes]uint64
type link struct {
	u, v       int
	registered bitmap
}
type plan struct {
	signed      bool
	initialSign [cols]bitmap
	neg         [symbols]bitmap
	subtract    [capTable]bool
	initial     [cols]bitmap
	live        [symbols]bitmap
	edges       [symbols * (symbols - 1) / 2]link
	recipe      [capTable]uint64
	coverage    [symbols]uint16
	n, e        int
}

func read(b []byte, t q.Tensor, row, col int) (m [cols]bitmap) {
	// QW41 stores each 16x8 block as sixteen consecutive words.
	// Flipping the sign bit turns the offset code into two's complement.
	if row%rows != 0 || row+rows > t.Rows || col%cols != 0 || col+cols > t.Cols {
		panic("invalid tile")
	}
	for i := 0; i < rows; i += 16 {
		addr := t.Off + (row+i)*t.Cols/2 + col*8
		for j := 0; j < cols; j += 8 {
			for lane := range 16 {
				x := q.LE.Uint32(b[addr:]) ^ 0x88888888
				addr += 4
				for k := range 8 {
					v := x >> (8*(k%4) + 4*(k/4))
					for a := range planes {
						m[j+k][a] |= uint64((v>>a)&1) << (i + lane)
					}
				}
			}
		}
	}
	return
}

// Each occurrence is registered only when the later symbol appears.
// A deletion never creates a new edge between old symbols.
func (p *plan) extend(v int) {
	var once, twice bitmap
	for u := v - 1; u >= 0; u-- {
		var hits bitmap
		for k := range planes {
			hits[k] = p.live[v][k] & p.live[u][k] &^ twice[k]
			twice[k] |= once[k] & p.live[u][k]
			once[k] |= p.live[u][k]
		}
		if hits != (bitmap{}) {
			p.edges[p.e] = link{u, v, hits}
			p.e++
		}
	}
}
func (p *plan) init(m [cols]bitmap) { p.reset(m, [cols]bitmap{}, false) }

func (p *plan) reset(m, negative [cols]bitmap, signed bool) {
	p.n, p.e = 0, 0
	p.signed, p.initialSign = signed, negative
	copy(p.neg[:cols], negative[:])
	p.initial = m
	for col := range cols {
		p.live[col] = m[col]
		p.coverage[col] = 1 << col
		p.extend(col)
	}
}

func (p *plan) grow(limit int) {
	for p.n < limit {
		best, key, keep := 1, symbols*symbols, 0
		var choice link
		sub := false
		for i := 0; i < p.e; i++ {
			e := p.edges[i]
			n, opposite := 0, 0
			for k := range planes {
				e.registered[k] &= p.live[e.u][k] & p.live[e.v][k]
				n += bits.OnesCount64(e.registered[k])
				if p.signed {
					opposite += bits.OnesCount64(e.registered[k] & (p.neg[e.u][k] ^ p.neg[e.v][k]))
				}
			}
			// Score is occurrences minus the one addition for the table.
			// Nonpositive candidates can never gain new encounters.
			n -= opposite
			if max(n, opposite) < 2 {
				continue
			}
			p.edges[keep] = e
			keep++
			tie := e.u*symbols + e.v
			if max(n, opposite) > best || max(n, opposite) == best && tie < key {
				sub = opposite > n
				best, key, choice = max(n, opposite), tie, e
			}
		}
		p.e = keep
		if best <= 1 {
			return
		}
		a, b := choice.u, choice.v
		if p.coverage[a]&p.coverage[b] != 0 {
			panic("double counted term")
		}
		v := cols + p.n
		p.subtract[p.n] = sub
		for k := range planes {
			needed := p.neg[a][k] ^ p.neg[b][k]
			if !sub {
				needed = ^needed
			}
			choice.registered[k] &= needed
			p.neg[v][k] = p.neg[a][k] & choice.registered[k]
		}
		p.live[v] = choice.registered
		for k, z := range choice.registered {
			p.live[a][k] &^= z
			p.live[b][k] &^= z
		}
		p.coverage[v] = p.coverage[a] | p.coverage[b]
		p.recipe[p.n] = 1<<a | 1<<b
		p.n++
		p.extend(v)
	}
}

type counts struct {
	tiles, patterns, operands, materialize, adds, independent, combine, rowsNonempty, fixed int64
	gap                                                                                     [5]int64
}

func (s *counts) merge(o counts) {
	s.tiles += o.tiles
	s.patterns += o.patterns
	s.operands += o.operands
	s.materialize += o.materialize
	s.adds += o.adds
	s.independent += o.independent
	s.combine += o.combine
	s.rowsNonempty += o.rowsNonempty
	s.fixed += o.fixed
	for i := range s.gap {
		s.gap[i] += o.gap[i]
	}
}

// Length plus gap codes. A run of the maximum code escapes without
// appending a reference. Count skip codes even for the leading gap.
func account(m uint64, histogram *[symbols]int64) int64 {
	n := int64(0)
	for m != 0 {
		gap := bits.TrailingZeros64(m)
		histogram[gap]++
		m >>= gap + 1
		n++
	}
	return n
}
func (p *plan) inspect() counts {
	var v counts
	v.tiles = 1
	v.patterns = int64(p.n)
	var h [symbols]int64
	var expr [rows][planes]uint64
	var check, negative [cols]bitmap
	var order, sign [symbols]uint16
	// Reconstruct references independently from the two-term definitions.
	for i := range cols + p.n {
		if i < cols {
			order[i] = 1 << i
		} else {
			row := p.recipe[i-cols]
			if row>>i != 0 || account(row, &h) != 2 {
				panic("noncausal recipe")
			}
			a, b := bits.TrailingZeros64(row), bits.Len64(row)-1
			if order[a]&order[b] != 0 {
				panic("non-disjoint terms")
			}
			order[i] = order[a] | order[b]
			sign[i] = sign[a] | sign[b]
			if p.subtract[i-cols] {
				sign[i] ^= order[b]
			}
			v.materialize++
			v.independent += int64(bits.OnesCount16(order[i]) - 1)
		}
		for k, z := range p.live[i] {
			for z != 0 {
				r := bits.TrailingZeros64(z)
				expr[r][k] |= 1 << i
				z &= z - 1
			}
			for c := order[i]; c != 0; c &= c - 1 {
				col := bits.TrailingZeros16(c)
				if check[col][k]&p.live[i][k] != 0 {
					panic("duplicated input")
				}
				check[col][k] |= p.live[i][k]
				opposite := p.neg[i][k]
				if sign[i]&(1<<col) != 0 {
					opposite = ^opposite
				}
				negative[col][k] |= p.live[i][k] & opposite
			}
		}
	}
	if check != p.initial || negative != p.initialSign {
		panic("weight mismatch")
	}
	for _, e := range expr {
		used := int64(0)
		for _, b := range e {
			n := account(b, &h)
			v.operands += n
			if n > 0 {
				v.adds += n - 1
				used++
			}
		}
		v.rowsNonempty += used
		v.combine += max(0, used-1)
	}
	overhead := int64(6 + 5*(p.n+rows*planes))
	if p.signed {
		overhead += v.patterns + v.operands
	}
	refs := v.operands + 2*v.patterns
	v.fixed = overhead + int64(bits.Len(uint(cols+p.n-1)))*refs
	for j := range v.gap {
		code := j + 2
		n := refs
		for gap, times := range h {
			n += int64(gap/((1<<code)-1)) * times
		}
		v.gap[j] = overhead + n*int64(code)
	}
	return v
}

// Exact signed representation. Each nonzero magnitude uses one or
// two of 1,2,3,5. Recover the two's-complement masks as a check.
func recode(src [cols]bitmap) (dst, neg [cols]bitmap) {
	const mask4 = 1 | 4
	tables := [9]uint8{0, 1, 2, 4, mask4, 8, 9, 10, 12}
	for col, b := range src {
		for row := range rows {
			v := 0
			for k, weight := range [4]int{1, 2, 4, -8} {
				v += int((b[k]>>row)&1) * weight
			}
			pattern := tables[max(v, -v)]
			sum := 0
			for k, weight := range [4]int{1, 2, 3, 5} {
				if pattern&(1<<k) == 0 {
					continue
				}
				dst[col][k] |= 1 << row
				if v < 0 {
					neg[col][k] |= 1 << row
					sum -= weight
				} else {
					sum += weight
				}
			}
			if v != sum {
				panic("recoding changed a weight")
			}
		}
	}
	return
}
func main() {
	signed := flag.Bool("signed", false, "use signed 1,2,3,5 basis")
	flag.Parse()
	b, err := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if err != nil {
		panic(err)
	}
	var byLayer [q.L][3][3]counts
	tensors := map[string]q.Tensor{}
	for _, w := range q.Layout() {
		tensors[w.Key] = w
	}
	var wg sync.WaitGroup
	todo := make(chan int)
	for range min(4, runtime.GOMAXPROCS(0)) {
		wg.Go(func() {
			var p plan
			for l := range todo {
				for op, key := range []string{"gate", "up", "down"} {
					w := tensors[q.Layer(l, "mlp."+key+"_proj.weight")]
					if w.Rows*w.Cols != q.D*q.F {
						panic("shape")
					}
					for row := 0; row < w.Rows; row += rows {
						for col := 0; col < w.Cols; col += cols {
							tile := read(b, w, row, col)
							if *signed {
								m, neg := recode(tile)
								p.reset(m, neg, true)
							} else {
								p.init(tile)
							}
							for i, limit := range []int{0, 8, 32} {
								p.grow(limit)
								byLayer[l][op][i].merge(p.inspect())
							}
						}
					}
				}
			}
		})
	}
	for i := range q.L {
		todo <- i
	}
	close(todo)
	wg.Wait()
	fmt.Println("op\tmax_patterns\tweights\ttiles\tpatterns\toperands\tactive_bitrows\trow_adds\theader_adds\tindependent_header_adds\tplane_merge_adds\tadds_excl_merge_per_weight\tadds_incl_merge_per_weight\tq4_code_bytes\tfixed_bytes\tgap2_bytes\tgap3_bytes\tgap4_bytes\tgap5_bytes\tgap6_bytes\tbest_with_scales_vs_orig")
	for op, key := range []string{"gate", "up", "down", "all"} {
		for i, limit := range []int{0, 8, 32} {
			var v counts
			for l := range q.L {
				for j := range 3 {
					if j == op || op == 3 {
						v.merge(byLayer[l][j][i])
					}
				}
			}
			weights := v.tiles * tileSize
			if op == 3 && weights != 3*q.L*q.F*q.D {
				panic("coverage")
			}
			added := v.materialize + v.adds
			orig := weights / 2
			fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%d\t%d", key, limit, weights, v.tiles, v.patterns, v.operands, v.rowsNonempty, v.adds, v.materialize, v.independent, v.combine, float64(added)/float64(weights), float64(added+v.combine)/float64(weights), orig, (v.fixed+7)/8)
			best := v.fixed
			for _, n := range v.gap {
				fmt.Printf("\t%d", (n+7)/8)
				best = min(best, n)
			}
			fmt.Printf("\t%.6f\n", float64(best+weights)/float64(5*weights))
		}
	}
}
