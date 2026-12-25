// Lossless paired-nibble rANS and a fused integer reader for QW41.
// The Mac runs the round trip. The issue budget is a sensitivity analysis.
package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	logTable = 12
	states   = 1 << logTable
	norm     = 1 << 23
)

type symbol struct{ base, freq uint32 }
type codec struct {
	enc [256]symbol
	// Packed into 32 bits: stores the symbol, frequency minus one, and
	// offset from the first slot of this symbol.
	table [states]uint32
}

func makeCodec(hist [256]int) codec {
	sum, k := 0, 0
	for _, f := range hist {
		sum += f
		if f > 0 {
			k++
		}
	}
	if sum == 0 {
		panic("empty stream")
	}
	var c codec
	avail := states - k
	prefix, used := 0, 0
	for b, v := range hist {
		if v == 0 {
			continue
		}
		first := avail * prefix / sum
		prefix += v
		f := 1 + avail*prefix/sum - first
		c.enc[b] = symbol{uint32(used), uint32(f)}
		for j := range f {
			c.table[used+j] = uint32((j << 20) | ((f - 1) << 8) | b)
		}
		used += f
	}
	if used != states {
		panic("normalization")
	}
	return c
}

type encoded struct {
	state  uint32
	stream []byte
}

func (c *codec) encode(data, space []byte) encoded {
	x := uint32(norm)
	out := space[:0]
	for i := len(data) - 1; i >= 0; i-- {
		s := c.enc[data[i]]
		if s.freq == 0 {
			panic("missing symbol")
		}
		for x >= (norm/states*256)*s.freq {
			out = append(out, byte(x))
			x >>= 8
		}
		x = (x/s.freq)*states + x%s.freq + s.base
	}
	slices.Reverse(out)
	return encoded{x, out}
}
func (c *codec) read(e *encoded) byte {
	header := c.table[e.state&(states-1)]
	e.state = (e.state>>logTable)*(((header>>8)&(states-1))+1) + (header >> 20)
	for e.state < norm {
		if len(e.stream) == 0 {
			panic("short stream")
		}
		e.state = e.state<<8 | uint32(e.stream[0])
		e.stream = e.stream[1:]
	}
	return byte(header)
}

func dot(sum *[2]int, a int, u byte) {
	for j := range sum {
		x := func(c int) int { return (c*(29+12*j)+j*53+7)%251 - 125 }
		sum[j] += (int(u&15)-8)*x(a) + (int(u>>4)-8)*x(a+4)
	}
}

type cost struct {
	weights, symbols, raw, packed, aligned, hybrid, calls, kept int64
	entropy                                                     float64
}

func (r *cost) add(o cost) {
	r.weights += o.weights
	r.symbols += o.symbols
	r.raw += o.raw
	r.packed += o.packed
	r.aligned += o.aligned
	r.hybrid += o.hybrid
	r.kept += o.kept
	r.calls += o.calls
	r.entropy += o.entropy
}
func (r cost) show(name string) {
	require := func(b bool) {
		if !b {
			panic("counts")
		}
	}
	require(r.symbols*2 == r.weights && r.raw == r.weights*5/8)
	b := r.raw - r.hybrid
	ms := float64(b) / 3e6
	// 12 QPUs issuing one 16-lane word every four 300 MHz cycles.
	allowed := 0.
	if r.kept > 0 {
		allowed = ms * 12 * 75000 / (float64(r.kept) / 16)
	}
	fmt.Printf("%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.6f\t%.6f\t%.6f\t%.6f\n", name, r.calls, r.weights, r.raw, r.packed, r.aligned, r.hybrid, r.kept, r.entropy/float64(r.symbols), float64(b)/float64(r.raw), ms, allowed)
}

func measure(data []byte, rows, cols int) cost {
	if len(data)*2 != rows*cols || cols%32 != 0 || rows%16 != 0 {
		panic("layout")
	}
	var hist [256]int
	for _, b := range data {
		hist[b]++
	}
	c := makeCodec(hist)
	r := cost{weights: int64(rows * cols), symbols: int64(len(data)), raw: int64(len(data) * 5 / 4), calls: 1}
	for _, n := range hist {
		if n > 0 {
			r.entropy -= float64(n) * math.Log2(float64(n)/float64(len(data)))
		}
	}
	meta := int64(states*4 + 8*(rows/16) + rows*cols/8)
	r.packed = meta
	r.aligned = meta
	buf := make([]byte, cols/2)
	code := make([]byte, cols)
	for tile := 0; tile < rows/16; tile++ {
		longest := 0
		for lane := range 16 {
			for j := range buf {
				buf[j] = data[tile*cols*8+(j/4)*64+lane*4+j%4]
			}
			e := c.encode(buf, code)
			length := 4 + len(e.stream)
			longest = max(longest, length)
			r.packed += int64(length)
			for g := 0; g < cols; g += 32 {
				var a, b [2]int
				for j := range 16 {
					v := c.read(&e)
					orig := buf[g/2+j]
					if v != orig {
						panic("coefficient mismatch")
					}
					column := g + (j/4)*8 + j%4
					dot(&a, column, v)
					// Independent scalar reference in original column order.
					cell := g + j*2
					for _, col := range [2]int{cell, cell + 1} {
						raw := data[tile*cols*8+(col/8)*64+lane*4+col%4]
						weight := int(raw>>(col&4)&15) - 8
						b[0] += weight * ((col*29+7)%251 - 125)
						b[1] += weight * ((col*41+60)%251 - 125)
					}
				}
				if a != b {
					panic("partial sums")
				}
			}
			if e.state != norm || len(e.stream) != 0 {
				panic("terminal state")
			}
		}
		r.aligned += int64(((longest + 3) &^ 3) * 16)
	}
	r.hybrid = min(r.aligned, r.raw)
	if r.hybrid < r.raw {
		r.kept = r.symbols
	}
	return r
}

func main() {
	b, e := q.CheckFile("build/qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if e != nil {
		panic(e)
	}
	var total cost
	fmt.Println("matrix\tcount\tcoeffs\traw_B\tcompact_B\tlockstep_B\tselected_B\tdecoded_pairs\tentropy_bits_pair\tread_saving\tideal_ms_call\tissues_per_vector_pair")
	for _, t := range q.Layout() {
		if !strings.Contains(t.Key, "mlp.") {
			continue
		}
		r := measure(b[t.Off:t.Scales], t.Rows, t.Cols)
		r.show(t.Key)
		total.add(r)
	}
	if total.calls != 3*q.L || total.weights != 3*q.L*q.F*q.D {
		panic("model")
	}
	total.show("all")
}
