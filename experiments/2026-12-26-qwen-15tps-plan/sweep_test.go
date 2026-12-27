//go:build ignore

// Execute the assembled VC4 program and account for every address,
// including all 16 word lanes and all independent worker allocations.
package qpu

import (
	"encoding/binary"
	"fmt"
	"os"
	"testing"
)

func TestSweep(t *testing.T) {
	t.Chdir("../../..")
	code := program(t, "sweep")
	const bytes = 4608 * 896 * 5 / 8
	const src = 0x85001080
	const dst = 0x41581000
	const u = 0x415a0000
	if bytes != 12*3360*64 {
		t.Fatal("dimensions")
	}
	raw := make([]byte, bytes)
	// A fixed in-bounds block of QW41. Any bits work as an XOR payload.
	f, err := os.Open("build/qwen/boot/model.sfm")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if n, e := f.ReadAt(raw, 96<<20); e != nil || n != len(raw) {
		t.Fatalf("block %d %v", n, e)
	}
	for _, stride := range []int{12, 4, 1, 6, 3, 2} {
		seen := make([]bool, bytes/4)
		var exp [192]uint32
		for j := 0; j < len(seen); j++ {
			line := j / 16
			i := line/(3360*stride)*stride + line%stride
			exp[i*16+j%16] ^= binary.LittleEndian.Uint32(raw[4*j:])
		}
		steps := 0
		for id := 0; id < 192; id++ {
			i := id / 16
			first := 64 * ((i/stride)*3360*stride + i%stride)
			mem := map[uint32]uint32{u: dst + uint32(i*64), u + 4: src + uint32(first), u + 8: uint32(stride * 64)}
			for r := 0; r < 3360; r++ {
				at := first + 64*stride*r + 4*(id%16)
				mem[src+uint32(at)] = binary.LittleEndian.Uint32(raw[at:])
			}
			s := lane{deep: true, limit: 4, uniform: u, id: uint32(id % 16), memory: mem, output: map[uint32]uint32{}}
			count, _ := s.execute(code)
			if steps == 0 {
				steps = count
			}
			if steps != count || len(s.requests) != 3360 || s.uniform != u+12 || len(s.output) != 1 {
				t.Fatalf("stride=%d id=%d steps=%d requests=%d", stride, id, count, len(s.requests))
			}
			if word, ok := s.output[dst+4*uint32(id)]; !ok || word != exp[id] {
				t.Fatalf("wrong DMA result: stride=%d id=%d", stride, id)
			}
			for j, x := range s.requests {
				at := int(x) - src
				if at%4 != 0 || at != first+64*stride*j+4*(id%16) || seen[at/4] {
					t.Fatalf("bad address %08x", x)
				}
				seen[at/4] = true
			}
		}
		for i, yes := range seen {
			if !yes {
				t.Fatal("missing word", i)
			}
		}
		fmt.Printf("sweep stride=%dB words=%d issues=%d outputs=%d mismatch=0\n", 64*stride, len(seen), steps, len(exp))
	}
}
