//go:build ignore

// Replay each lane of the joined program against two separate launches.
// Uses the earlier independent VC4 interpreter and original QW41 weights.
package qpu

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"maps"
	"math"
	"os"
	"slices"
	"testing"
)

func suffix(d *payload, layer, p, id int) data {
	w := d.matrix(layer, p)
	k := w.Cols
	worker, lane := id/16, id%16
	first, j := worker/4, worker%4
	rows, base, bundles := 512, 4608, 3
	if first == 2 {
		bundles = 2
	}
	if p == 2 {
		rows, base, bundles = 128, 768, 1
	}
	strip := 40 * k
	// fixture places the expanded row at X. q_input (raw) ends at X.
	x := uint32(X - 2*4864*4)
	start := first*192 + j*16
	if p == 2 {
		start = first*64 + j*16
	}
	y := Y + uint32((2*base+start)*4)
	// Up begins after the full gate matrix, including its 256 raw rows.
	weight := func(r int) (uint32, int, int) {
		mat := p
		if p == 0 && r >= 256 {
			mat = 1
			r -= 256
		}
		ptr := H + uint32((base+(r/64)*64)*k*5/8+(r%64)*4)
		if mat == 1 {
			ptr += uint32(4864 * k * 5 / 8)
		}
		return ptr, mat, base + r
	}
	head, _, _ := weight(start)
	skip := 0
	if first == 1 && p == 0 {
		skip = 4864*k*5/8 - 4*strip
	}
	if p == 2 {
		skip = 4
	}
	f := data{mem: map[uint32]uint32{}}
	for j, val := range []int{bundles, int(y), int(head), int(head) + 1024, int(x), 4, skip, 1, k * 8, rows * 8, k / 32, 1, 1, strip, strip, 0, 0, 4 * rows, int(U + 96)} {
		f.mem[U+4*uint32(j)] = uint32(val)
	}
	for i := range k {
		for a := range 2 {
			f.mem[x+uint32((i*2+a)*4)] = math.Float32bits(d.x[layer][p][a*k+i])
		}
	}
	for b := range bundles {
		r := start + lane + 64*b
		addr, mat, row := weight(r)
		wm := d.matrix(layer, mat)
		for a := range 2 {
			f.results = append(f.results, Y+uint32((2*base+a*rows+r)*4))
		}
		for g := range k / 32 {
			for h := range 5 {
				at := addr + uint32((5*g+h)*256)
				src := wm.Off + row/16*8*k + 64*(4*g+h) + lane*4
				if h == 4 {
					src = wm.Scales + 4*(row*(k/32)+g)
				}
				f.mem[at] = q.LE.Uint32(d.b[src:])
				f.weights = append(f.weights, at)
			}
		}
	}
	slices.Sort(f.weights)
	return f
}

func TestChain(t *testing.T) {
	d := readPayload(t)
	edge := mode{name: "edge2", code: program(t, "gemv4qwenedge2")}
	for _, p := range []int{0, 2} {
		key, body, rows := "gate", "span2", 4608
		if p == 2 {
			key, body, rows = "down", "fold2", 768
		}
		main := mode{name: body, code: program(t, "gemv4qwen"+body)}
		chain := mode{name: "chain" + key, code: program(t, "gemv4qwenchain"+key)}
		off := len(chain.code) - len(main.code)
		if off <= 0 || !slices.Equal(chain.code[off:], main.code) {
			t.Fatal("entry into main panel must be exact")
		}
		total, req, maxSteps := 0, 0, 0
		for l := range q.L {
			if os.Getenv("QUICK") == "yes" && l != 0 && l != 23 {
				continue
			}
			seen := map[uint32]bool{}
			for id := range 192 {
				if os.Getenv("QUICK") == "yes" && id%16 != 0 && id%16 != 15 {
					continue
				}
				f := fixture(d.b, d.matrix(l, p), rows, id, 2, d.x[l][p], true, false, false, false, p == 0)
				want, _ := executeRow(t, f, main, id)
				prog := chain
				if p == 2 && id >= 128 {
					prog.code = chain.code[off:]
				} else {
					e := suffix(d, l, p, id)
					tail, _ := executeRow(t, e, edge, id)
					want = append(want, tail...)
					for j := range 6 {
						pos := U + uint32(4*j)
						f.mem[pos+96] = f.mem[pos]
						delete(f.mem, pos)
					}
					for a := range e.mem {
						if _, found := f.mem[a]; found {
							t.Fatalf("overlap at %08x", a)
						}
					}
					maps.Copy(f.mem, e.mem)
					f.weights = append(f.weights, e.weights...)
					f.results = append(f.results, e.results...)
					slices.Sort(f.weights)
				}
				for _, a := range f.results {
					if seen[a] {
						t.Fatalf("duplicate DMA location %x", a)
					}
					seen[a] = true
				}
				got, cost := executeRow(t, f, prog, id)
				if !slices.Equal(got, want) {
					t.Fatalf("%s layer %d lane %d got %x want %x", key, l, id, got, want)
				}
				total += len(got)
				req += len(f.weights)
				maxSteps = max(maxSteps, cost.steps)
			}
			if os.Getenv("QUICK") != "yes" {
				count := 2 * (4608 + 512)
				if p == 2 {
					count = 2 * 896
				}
				for r := range count {
					if !seen[Y+4*uint32(r)] {
						t.Fatalf("missing row %d", r)
					}
				}
			}
		}
		fmt.Printf("CHAIN %s outputs=%d requests=%d max_lane_steps=%d code_bytes=%d entry_bytes=%d mismatches=0\n", key, total, req, maxSteps, len(chain.code)*8, off*8)
	}
}
