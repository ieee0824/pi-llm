//go:build ignore

package qpu

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

// Map a reference memory request, without using a driver descriptor.
// Each 768-row panel now consists of 192 streams of 4 interleaved IDs.
func lexAddr(addr uint32) uint32 {
	if addr < H {
		return addr
	}
	const span = 768 * 560
	off := addr - H
	word := (off % span) / 4
	return H + off/span*span + 4*((word%192*140+word/768)*4+word%768/192)
}

func lexExec(f map[uint32]uint32, prog []instruction, id int) lane {
	s := lane{deep: true, limit: 4, uniform: U, id: uint32(id % 16), memory: f, output: map[uint32]uint32{}}
	count = costs{}
	s.execute(prog)
	return s
}

type lexCount struct{ reads, outputs int }

func (c *lexCount) compare(t *testing.T, f data, update func(map[uint32]uint32), old, new []instruction, id int) {
	t.Helper()
	base := lexExec(f.mem, old, id)
	if len(base.output) != len(f.results) {
		t.Fatalf("old outputs=%d expected=%d", len(base.output), len(f.results))
	}
	for _, addr := range f.results {
		if _, ok := base.output[addr]; !ok {
			t.Fatalf("missing output %x", addr)
		}
	}
	req := slices.Clone(base.requests)
	slices.Sort(req)
	if !slices.Equal(req, f.weights) {
		t.Fatalf("bad control reads id=%d got %d want %d", id, len(req), len(f.weights))
	}
	mem := make(map[uint32]uint32, len(f.mem))
	for addr, v := range f.mem {
		mem[lexAddr(addr)] = v
	}
	if len(mem) != len(f.mem) {
		t.Fatal("overlap")
	}
	update(mem)
	got := lexExec(mem, new, id)
	if len(got.requests) != len(base.requests) || !maps.Equal(got.output, base.output) {
		t.Fatalf("comparison id %d: outputs %d vs %d, reads %d vs %d", id, len(got.output), len(base.output), len(got.requests), len(base.requests))
	}
	for j, addr := range base.requests {
		if got.requests[j] != lexAddr(addr) {
			t.Fatalf("id %d request %d: %x want %x", id, j, got.requests[j], lexAddr(addr))
		}
	}
	c.reads += len(got.requests)
	c.outputs += len(got.output)
}

func lexDense(t *testing.T, d *payload, n, id, blocks int, rank, ties bool, codes map[string][]instruction, c *lexCount) {
	t.Helper()
	rows := blocks * 768
	vector := d.x[id%24][0]
	f := fixture(d.b, d.ts[q.Emb], rows, id, min(n, 2), vector, false, false, false, false, false)
	if ties {
		for j := range 896 * n {
			f.mem[X+uint32(j*4)] = 0
		}
	}
	old, new := "flow1", "lex1"
	if n == 2 {
		old = "issue2"
		new = "lex2"
	}
	if rank {
		old = fmt.Sprint("rank", n)
		new = "lex" + old
		f.results = nil
		for j := range 4*n + 1 {
			f.results = append(f.results, Y+uint32(4*(j*192+id)))
		}
	}
	if n > 2 {
		width := 2
		old = "planepair"
		new = "lexpair"
		if n >= 9 || (n+1)&2 == 0 {
			width = 4
			old = "planequad"
			new = "lexquad"
		}
		batches := (n + width - 1) / width
		padded := batches * width
		for pos := range padded {
			for j := range 896 {
				a := min(pos, n-1)
				f.mem[X+4*uint32((pos/width*896+j)*width+pos%width)] = math.Float32bits(vector[(a%2)*896+j] * float32(1+a/2))
			}
		}
		first := id / 16 * 64
		for j, v := range []int{rows / 192, int(Y) + first, int(H) + first, int(H) + first + 12288, int(X), 4, 430080 - 3*768, batches, width * 896 * 4, width * rows * 4, 28, 1, 1, 768, 768, 0, 0, rows * 4} {
			f.mem[U+4*uint32(j)] = uint32(v)
		}
		f.weights = slices.Repeat(f.weights, batches)
		slices.Sort(f.weights)
		f.results = nil
		for row := id; row < rows; row += 192 {
			for pos := range padded {
				f.results = append(f.results, Y+4*uint32(pos*rows+row))
			}
		}
	}
	c.compare(t, f, func(m map[uint32]uint32) {
		m[U+8] = H + uint32(id/16*16*2240)
		if n > 2 {
			m[U+12] = m[U+8] + 64
			m[U+20], m[U+24] = 2240, 430068
			m[U+52], m[U+56] = 4, 4
			m[U+72], m[U+76], m[U+80] = 16, 80, 32
		}
	}, codes[old], codes[new], id)
}

func lexGather(t *testing.T, d *payload, id, row int, prog []instruction, c *lexCount) {
	const A, B = 0x44000000, 0x44001000
	f := data{mem: map[uint32]uint32{}, results: []uint32{Y + uint32(4*id)}}
	source := d.ts[q.Emb]
	addr := H + uint32(row/768*430080+4*(row%768))
	for j := range 140 {
		orig := source.Off + row/16*8*896 + 64*(4*(j/5)+j%5) + 4*(row%16)
		if j%5 == 4 {
			orig = source.Scales + 4*(row*28+j/5)
		}
		a := addr + 3072*uint32(j)
		f.mem[a] = q.LE.Uint32(d.b[orig:])
		f.weights = append(f.weights, a)
	}
	for j, v := range d.x[id%24][0][:896] {
		f.mem[X+4*uint32(j)] = math.Float32bits(v)
	}
	base := uint32(id / 16 * 64)
	for i, v := range []uint32{1, Y + base, A + base, B + base, X, 4, 0, 0, 0, 0, 28, 0xc0000000} {
		f.mem[U+uint32(i*4)] = v
	}
	x, y := A+uint32(4*id), B+uint32(4*id)
	f.mem[x], f.mem[y] = addr, 3072
	f.weights = append(f.weights, x, y)
	slices.Sort(f.weights)
	c.compare(t, f, func(m map[uint32]uint32) { m[x], m[y] = lexAddr(addr), 16 }, prog, prog, id)
}

func TestLex(t *testing.T) {
	d := readPayload(t)
	programs := map[string][]instruction{}
	for _, name := range []string{"flow1", "issue2", "rank1", "rank2", "planepair", "planequad", "lex1", "lex2", "lexrank1", "lexrank2", "lexpair", "lexquad", "gather"} {
		programs[name] = program(t, "gemv4qwen"+name)
	}
	var g, a, b, r lexCount
	for id := 0; id < 192; id++ {
		for _, row := range []int{0, 191, 192, 767, 768, 149759, (id*7919 + 17) % 149760} {
			lexGather(t, d, id, row, programs["gather"], &g)
		}
	}
	fmt.Printf("gather outputs=%d reads=%d mismatch=0\n", g.outputs, g.reads)
	for n := 1; n <= 2; n++ {
		for _, id := range []int{0, 7, 31, 64, 128, 191} {
			lexDense(t, d, n, id, 2, true, true, programs, &r)
			lexDense(t, d, n, id, 3, true, false, programs, &r)
		}
		lexDense(t, d, n, 191, 195, true, false, programs, &r)
		for id := 0; id < 192; id++ {
			lexDense(t, d, n, id, 3, false, false, programs, &a)
		}
	}
	fmt.Printf("rank outputs=%d reads=%d mismatch=0\n", r.outputs, r.reads)
	fmt.Printf("decode outputs=%d reads=%d mismatch=0\n", a.outputs, a.reads)
	for n := 3; n <= 16; n++ {
		for id := 0; id < 192; id++ {
			if n != 16 && id%16 != 0 && id%16 != 15 {
				continue
			}
			lexDense(t, d, n, id, 2, false, false, programs, &b)
		}
	}
	fmt.Printf("prefill outputs=%d reads=%d mismatch=0\n", b.outputs, b.reads)
}
