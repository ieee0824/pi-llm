//go:build ignore

package qpu

import (
	"bytes"
	"encoding/binary"
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"math"
	"os"
	"slices"
	"testing"
)

type payload struct {
	b  []byte
	ts map[string]q.Tensor
	x  [q.L][3][]float32
}

func readPayload(t *testing.T) *payload {
	b, err := q.CheckFile("../../qwen/boot/model.sfm", "a29bb42eeb8396923bf63c4a350afdcdad3353a659bc5291e6a8f341ae8bb1bf")
	if err != nil {
		t.Fatal(err)
	}
	xb, err := os.ReadFile(inputName())
	if err != nil {
		t.Fatal(err)
	}
	obj := &payload{b: b, ts: map[string]q.Tensor{}}
	for _, w := range q.Layout() {
		obj.ts[w.Key] = w
	}
	f := bytes.NewReader(xb)
	for l := range q.L {
		for p := range 3 {
			w := obj.matrix(l, p)
			inputs := make([]float32, 2*w.Cols)
			if binary.Read(f, binary.LittleEndian, inputs) != nil {
				t.Fatal("short inputs")
			}
			obj.x[l][p] = inputs
		}
		if !slices.Equal(obj.x[l][0], obj.x[l][1]) {
			t.Fatal("different activation")
		}
	}
	if f.Len() != 0 {
		t.Fatal("extra inputs")
	}
	return obj
}
func (b *payload) matrix(layer, p int) q.Tensor {
	name := []string{"gate", "up", "down"}[p]
	return b.ts[q.Layer(layer, "mlp."+name+"_proj.weight")]
}
func TestPrefill(t *testing.T) {
	data := readPayload(t)
	sizes := []int{3, 4, 5, 6, 8, 12, 15, 16}
	linear := os.Getenv("FFN_LINEAR") == "yes"
	wide := os.Getenv("FFN_WIDE") == "yes"
	if linear || wide {
		sizes = []int{3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	}
	for _, n := range sizes {
		width, suffix := 2, "pair"
		if n >= 9 || (n+1)&2 == 0 {
			width, suffix = 4, "quad"
		}
		batches := (n + width - 1) / width
		padded := batches * width
		count := 0
		for p := range 3 {
			w := data.matrix(13, p)
			m, k := 2304, w.Cols
			if wide {
				m = 4608
			}
			if p == 2 {
				if wide {
					continue
				}
				m = 768
			}
			for _, id := range []int{0, 31, 88, 191} {
				first := id / 16 * 64
				var ref []uint32
				other := 1
				if wide {
					other = 8
				}
				for _, slots := range []int{4, other} {
					op := "gemv4qwenplane" + suffix
					if slots == 8 {
						op = "gemv4qwenspan" + suffix
					}
					if slots == 1 {
						op = "gemv4qwencont" + suffix
						if linear {
							op = "gemv4qwenlinear" + suffix
						}
					}
					prog := mode{code: program(t, op), name: op}
					// Build the raw input and weights for precisely one lane of
					// this width, including last-position padding.
					f := fixture(data.b, w, m, id, 1, data.x[13][p], false, false, slots == 1, slots == 1 && linear, slots == 8)
					f.results = nil
					for row := id; row < m; row += 192 {
						for a := range padded {
							f.results = append(f.results, Y+uint32(4*(a*m+row)))
						}
					}
					for a := range padded {
						b := min(n-1, a)
						for j := range k {
							x := data.x[13][p][b%2*k+j] * float32(1+b/2)
							f.mem[X+4*uint32((a/width*k+j)*width+a%width)] = math.Float32bits(x)
						}
					}
					f.weights = slices.Repeat(f.weights, batches)
					slices.Sort(f.weights)
					u := []int{m / 192, int(Y) + first, int(H) + first, int(H) + first + 3072*slots, int(X), 4, k*120*slots - 768*(slots-1), batches, width * k * 4, width * m * 4, k / 32, 1, 1, 768, 768, 0, 0, 4 * m}
					if linear && slots == 1 {
						u[6], u[13], u[14] = 480*k-46080, 15360, 15360
					}
					for i, v := range u {
						f.mem[U+4*uint32(i)] = uint32(v)
					}
					got, _ := executeRow(t, f, prog, id)
					if slots == 4 {
						ref = got
						continue
					}
					if !slices.Equal(got, ref) {
						t.Fatalf("prefill n=%d m=%d k=%d p=%d id=%d", n, m, k, p, id)
					}
					count += len(got)
				}
			}
		}
		fmt.Printf("AUDIT\tprefill%d\t%d\t%d\t0\t0\n", width, n, count)
	}
}

// Exact order of low/high byte products and group corrections in the
// new panel. Use it as a counterfactual replacement for the residual 64-row
// strips. Check the formula first against both decoded panel programs.
func rowValue(b []byte, w q.Tensor, r int, x []float32) uint32 {
	sum := uint32(0)
	for g := 0; g < w.Cols; g += 32 {
		var corr, dot uint32
		for j := range 32 {
			pos := g + j
			v := math.Float32bits(x[pos])
			corr = add32(corr, v)
			word := w.Off + (r & ^15)*w.Cols/2 + (pos/8)*64 + r%16*4
			c := b[word+j%4]
			if j%8 < 4 {
				c &= 15
			} else {
				c &= 240
				v = mul32(v, 0x3d800000)
			}
			dot = add32(dot, mul32(math.Float32bits(float32(c)*0x1.0101p-8), v))
		}
		z := add32(mul32(dot, 0x437f0001), mul32(corr, 0x41000000)^0x80000000)
		scale := q.LE.Uint32(b[w.Scales+4*((r*w.Cols+g)/32):])
		sum = add32(sum, mul32(z, scale))
	}
	return sum
}
func TestEdge(t *testing.T) {
	d := readPayload(t)
	for n := 1; n <= 2; n++ {
		for p := range 3 {
			w := d.matrix(0, p)
			m := w.Rows / 768 * 768
			x := d.x[0][p]
			for _, id := range []int{0, 191} {
				f := fixture(d.b, w, m, id, n, x, true, false, true, false, false)
				prog := mode{name: "cont", code: program(t, fmt.Sprintf("gemv4qwencont%d", n)), contiguous: true}
				got, _ := executeRow(t, f, prog, id)
				for j, v := range got {
					if v != rowValue(d.b, w, id+(j/n)*192, x[(j%n)*w.Cols:]) {
						t.Fatal("panel formula mismatch", n, p, j)
					}
				}
			}
		}
		for _, op := range []string{"both-end", "down-end"} {
			m, k, part, workers := 512, 896, 0, 12
			prog := fmt.Sprintf("gemv4qwencross%d", n)
			if op == "down-end" {
				m, k, part, workers = 128, 4864, 2, 8
				prog = []string{"gemv4qwenhi", "gemv4qwenburstpair"}[n-1]
			}
			code := program(t, prog)
			newer := program(t, fmt.Sprintf("gemv4qwenedge%d", n))
			var oldLimit, newLimit, mismatches, tmu int
			var count, bad int
			maxDiff := 0.0
			for l := range q.L {
				x := d.x[l][part]
				for worker := 0; worker < workers; worker++ {
					chunk := worker / 4
					start, length := chunk*192, 3
					if part == 2 {
						start, length = chunk*64, 1
					} else if chunk == 2 {
						length = 2
					}
					stride := 40 * k
					for laneID := range 16 {
						id := worker%4*16 + laneID
						f := data{mem: map[uint32]uint32{}}
						base, jump := H+uint32(start/64*stride), uint32(0)
						if part == 0 {
							if chunk == 1 {
								jump = 0x800000 - uint32(4*stride)
							}
							if chunk == 2 {
								base = H + 0x800000 + uint32(2*stride)
							}
						}
						head := base + uint32(worker%4*64)
						u := []uint32{uint32(length), Y + 4*uint32(start+id-laneID), head, head + 1024, X, 4, jump, 1, 8 * uint32(k), 8 * uint32(m), uint32(k / 32), 1, 1, uint32(stride), uint32(stride), 0, 0, uint32(4 * m)}
						for i, v := range u {
							f.mem[U+4*uint32(i)] = v
						}
						for a := range n {
							for j := range k {
								f.mem[X+4*uint32(n*j+a)] = math.Float32bits(x[a*k+j])
							}
						}
						var expected []uint32
						for block := range length {
							off := start + block*64 + id
							index, row := part, 768+off
							at := H + uint32(off/64*stride)
							if part == 0 {
								index, row = off/256, 4608+off%256
								if index == 1 {
									at = H + 0x800000 + uint32(off%256/64*stride)
								}
							}
							w := d.matrix(l, index)
							for g := range k / 32 {
								for j := range 5 {
									addr := at + uint32(1280*g+256*j+4*id)
									origin := w.Off + row/16*8*k + 64*(4*g+j) + 4*(row%16)
									if j == 4 {
										origin = w.Scales + 4*(row*(k/32)+g)
									}
									f.mem[addr] = q.LE.Uint32(d.b[origin:])
									f.weights = append(f.weights, addr)
								}
							}
							for a := range n {
								f.results = append(f.results, Y+4*uint32(a*m+off))
								expected = append(expected, rowValue(d.b, w, row, x[a*k:]))
							}
						}
						got, oldCost := executeRow(t, f, mode{name: prog, code: code}, id)
						got2, newCost := executeRow(t, f, mode{name: "edge", code: newer}, id)
						oldLimit = max(oldLimit, oldCost.steps)
						newLimit = max(newLimit, newCost.steps)
						tmu = max(tmu, newCost.tmu)
						for j, v := range got {
							if v != got2[j] {
								mismatches++
								if mismatches < 2 {
									t.Errorf("edge mismatch width=%d layer=%d worker=%d id=%d got %08x want %08x", n, l, worker, id, got2[j], v)
								}
							}
						}
						for i, v := range got {
							count++
							if v != expected[i] {
								bad++
							}
							diff := math.Abs(float64(math.Float32frombits(v)) - float64(math.Float32frombits(expected[i])))
							maxDiff = max(maxDiff, diff)
						}
					}
				}
			}
			fmt.Printf("AUDIT\t%s\t%d\t%d\t%d\t%.9g\n", op, n, count, bad, maxDiff)
			fmt.Printf("EDGE\t%s\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\n", op, n, count, mismatches, oldLimit, newLimit, tmu, len(code)*8, len(newer)*8)
		}
	}
}
