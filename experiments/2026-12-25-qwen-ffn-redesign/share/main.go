// Scope the shared support table to one 32-element quantization group.
// Gate and Up use exactly the same right side. Down has its own input.
package main

import (
	"fmt"
	"math/bits"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

type mask = uint32
type entry struct{ count, index int }
type vector [2]int32
type metrics struct {
	weights, nonzero, groups, classes, terms, adds, saved, refs, unique, raw, work, peak, stored, full, ops int64
}

func (m *metrics) add(z metrics) {
	m.weights += z.weights
	m.nonzero += z.nonzero
	m.groups += z.groups
	m.classes += z.classes
	m.terms += z.terms
	m.adds += z.adds
	m.saved += z.saved
	m.refs += z.refs
	m.unique += z.unique
	m.raw += z.raw
	m.work += z.work
	m.peak = max(m.peak, z.peak)
	m.stored += z.stored
	m.full += z.full
	m.ops += z.ops
}

type group [32]uint8

func extract(b []byte, w q.Tensor, base int, dst []group) {
	// Each packed byte is a pair of unsigned nibbles four columns apart.
	if w.Rows != len(dst) || base < 0 || base%32 != 0 || base+32 > w.Cols {
		panic("invalid shape")
	}
	for row := 0; row < w.Rows; row += 16 {
		offset := w.Off + row*w.Cols/2 + base*8
		for j := 0; j < 32; j += 8 {
			for lane := range 16 {
				x := q.LE.Uint32(b[offset:])
				offset += 4
				for v := range 4 {
					dst[row+lane][j+v] = uint8(x) & 15
					dst[row+lane][j+v+4] = uint8(x>>4) & 15
					x >>= 8
				}
			}
		}
	}
}

type clause struct {
	mask  mask
	coeff int32
}
type plan struct {
	headers []int
	all     []clause
	freq    map[mask]entry
	used    []vector
}

func apply(m mask, x [32]vector) vector {
	var v vector
	for m != 0 {
		i := bits.TrailingZeros32(m)
		m &= m - 1
		v[0] += x[i][0]
		v[1] += x[i][1]
	}
	return v
}

func (p *plan) test(rows []group, width, groupNo int) metrics {
	if width != 8 && width != 16 && width != 32 {
		panic("width")
	}
	clear(p.freq)
	p.headers = p.headers[:0]
	p.all = p.all[:0]
	p.used = p.used[:0]
	var x [32]vector
	for j := range x {
		x[j] = vector{int32((j*31+groupNo)%255) - 127, int32((j*101+groupNo*3)%255) - 127}
	}
	var nonempty int64
	var m metrics
	m.groups = int64(len(rows))
	m.weights = 32 * m.groups
	m.full = 16 * m.groups
	for _, v := range rows {
		p.headers = append(p.headers, len(p.all))
		var pos [16]mask
		for j, k := range v {
			pos[k] |= 1 << j
		}
		if pos[8] != ^mask(0) {
			nonempty++
		}
		for k, s := range pos {
			if k == 8 || s == 0 {
				continue
			}
			m.classes++
			for j := 0; j < 32; j += width {
				part := s & ((mask(1)<<width - 1) << j)
				if part == 0 {
					continue
				}
				p.all = append(p.all, clause{part, int32(k) - 8})
				f := p.freq[part]
				f.count++
				p.freq[part] = f
			}
		}
	}
	p.headers = append(p.headers, len(p.all))
	m.terms = int64(len(p.all))
	for s, f := range p.freq {
		t := int64(bits.OnesCount32(s))
		n := int64(f.count)
		m.nonzero += n * t
		// 2-byte positions/references, 2-byte count and 2 * 4-byte result.
		// A table is reset per group so short IDs always fit when checked.
		if (n-1)*(t-1) > 6 {
			f.index = len(p.used) + 1
			if f.index > 65536 {
				panic("16-bit dictionary overflow")
			}
			p.freq[s] = f
			p.used = append(p.used, apply(s, x))
			m.refs += n
			m.unique++
			m.stored += 2 * (t + 1 + n)
			m.saved += (n - 1) * (t - 1)
		} else {
			m.stored += 2 * n * t
			m.raw += n * t
		}
	}
	m.stored += 4 * m.classes
	m.work = 8 * m.unique
	m.peak = m.work
	// Per right column, excluding scales and output accumulation. This
	// credits the first addend of each sum and only one product per class.
	m.adds = m.nonzero - m.saved - nonempty
	m.ops = m.adds + m.classes
	for i, g := range rows {
		var ref, y vector
		var check group
		for j, k := range g {
			check[j] = 8
			for a := range ref {
				ref[a] += (int32(k) - 8) * x[j][a]
			}
		}
		var coeff int32
		var subtotal vector
		emit := func() {
			for a := range y {
				y[a] += coeff * subtotal[a]
			}
		}
		for _, item := range p.all[p.headers[i]:p.headers[i+1]] {
			if coeff != item.coeff {
				emit()
				coeff = item.coeff
				subtotal = vector{}
			}
			var sum vector
			if id := p.freq[item.mask].index; id != 0 {
				sum = p.used[id-1]
			} else {
				sum = apply(item.mask, x)
			}
			for a := range sum {
				subtotal[a] += sum[a]
			}
			for s := item.mask; s != 0; s &= s - 1 {
				j := bits.TrailingZeros32(s)
				if check[j] != 8 {
					panic("duplicate column")
				}
				check[j] = uint8(8 + coeff)
			}
		}
		emit()
		if y != ref || check != g {
			panic("shared dot or original code mismatch")
		}
	}
	return m
}

func main() {
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	tensors := map[string]q.Tensor{}
	for _, t := range q.Layout() {
		tensors[t.Key] = t
	}
	fmt.Println("part\twidth\tweights\tnonzero\tclasses\tentries\tshared_refs\tdistinct_shared\tsum_adds_saved\tq4_code_bytes\tencoded_bytes\tpeak_table_bytes\tratio\tproduct_ops_over_dense\tshared_adds_per_input")
	for _, kind := range []string{"gate_up", "down"} {
		var totals [3]metrics
		p := plan{freq: map[mask]entry{}}
		keys := []string{"gate", "up"}
		if kind == "down" {
			keys = []string{kind}
		}
		for l := range q.L {
			tensor := func(s string) q.Tensor { return tensors[q.Layer(l, "mlp."+s+"_proj.weight")] }
			t := tensor(keys[0])
			buf := make([]group, len(keys)*t.Rows)
			for col := 0; col < t.Cols; col += 32 {
				for i, k := range keys {
					extract(b, tensor(k), col, buf[i*t.Rows:][:t.Rows])
				}
				for i, w := range []int{8, 16, 32} {
					totals[i].add(p.test(buf, w, col/32+101*l))
				}
			}
		}
		for i, m := range totals {
			if m.weights != int64(len(keys)*q.D*q.F*q.L) {
				panic("wrong number of weights")
			}
			fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.5f\t%.5f\t%.5f\n", kind, 8<<i, m.weights, m.nonzero, m.classes, m.terms, m.refs, m.unique, m.saved, m.full, m.stored, m.peak, float64(m.stored)/float64(m.full), float64(m.ops)/float64(2*m.weights-m.groups), float64(m.saved)/float64(m.weights))
		}
	}
}
