//go:build ignore

package qpu

import (
	"fmt"
	"math"
	"os"
	"slices"
	"testing"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const splitAt = 104
const suffix = 152 - splitAt
const bankBase = Y + 2048*4

// One lane of one of the four extra workers. It visits two bundles
// 64 rows apart, each in blocks of four groups by two positions.
func products(t *testing.T, d *payload, prog mode, l, r int) ([]uint32, costs) {
	w := d.matrix(l, 2)
	lane := r % 16
	addr := H + uint32(splitAt*1280+(r-lane)*4)
	start := bankBase + uint32(r-lane)*suffix*2*4
	f := data{mem: map[uint32]uint32{}}
	for i, u := range []uint32{2, start, addr, 0, X + splitAt*32*2*4, 4, 0, 1, 8 * q.F, 1024, suffix, 1, 1, 40 * q.F, 40 * q.F, 0, 0, 512} {
		f.mem[U+4*uint32(i)] = u
	}
	for g := splitAt; g < 152; g++ {
		for c := g * 32; c < g*32+32; c++ {
			for a := range 2 {
				f.mem[X+4*uint32(2*c+a)] = math.Float32bits(d.x[l][2][a*q.F+c])
			}
		}
	}
	for b := range 2 {
		row := 768 + 64*b + r
		for g := splitAt; g < 152; g++ {
			for j := range 5 {
				pos := addr + uint32(40*q.F*b+(g-splitAt)*1280+j*256+4*lane)
				src := w.Off + row/16*q.F*8 + 64*(4*g+j) + 4*lane
				if j == 4 {
					src = w.Scales + 4*(row*(q.F/32)+g)
				}
				f.mem[pos] = q.LE.Uint32(d.b[src:])
				f.weights = append(f.weights, pos)
			}
			for a := range 2 {
				f.results = append(f.results, start+uint32(4*(64*suffix*2*b+((g-splitAt)*2+a)*16+lane)))
			}
		}
	}
	slices.Sort(f.weights)
	return executeRow(t, f, prog, lane)
}

func TestSpill(t *testing.T) {
	d := readPayload(t)
	const stride = 256 + 48*256 + 256
	vectors := make([]byte, q.L*stride*4)
	edge := mode{name: "edge2", code: program(t, "gemv4qwenedge2")}
	side := mode{name: "spill2", code: program(t, "gemv4qwenspill2")}
	wide := mode{name: "spillwide2", code: program(t, "gemv4qwenspillwide2")}
	var base, high, low, compared, groups, errors, reads, wideSteps, stores, wideStores int
	for l := range q.L {
		for r := range 64 {
			if os.Getenv("FFN_ALL") != "yes" && (l != 0 && l != 23 || r != 0 && r != 63) {
				continue
			}
			zs, part := products(t, d, side, l, r)
			ws, wcost := products(t, d, wide, l, r)
			if !slices.Equal(zs, ws) || part.tmu != wcost.tmu || part.stores != 24 || wcost.stores != 12 {
				t.Fatalf("wide side l=%d r=%d same=%t costs=%+v %+v", l, r, slices.Equal(zs, ws), part, wcost)
			}
			wideSteps = max(wideSteps, wcost.steps)
			stores = 4 * part.stores
			wideStores = 4 * wcost.stores
			low = max(low, part.steps)
			reads += part.tmu * 4
			for b := range 2 {
				want, ref := resume(t, d, edge, l, r+64*b, 0, 2, 0, 152, nil)
				buf, pre := resume(t, d, edge, l, r+64*b, 0, 2, 0, splitAt, nil)
				reads += pre.tmu * 4
				raw := vectors[l*stride*4:]
				for col := range 2 {
					row := 64*b + r
					idx := row + 128*col
					q.LE.PutUint32(raw[idx*4:], buf[col])
					q.LE.PutUint32(raw[(stride-256+idx)*4:], want[col])
					for g := range suffix {
						j := 256 + (((row/16*suffix+g)*2+col)*16 + row%16)
						q.LE.PutUint32(raw[j*4:], zs[2*(suffix*b+g)+col])
					}
				}
				if pre.tmu*2+part.tmu != 2*ref.tmu {
					t.Fatal("TMU requests")
				}
				base = max(base, ref.steps)
				high = max(high, pre.steps)
				for j := range suffix {
					for a := range 2 {
						buf[a] = add32(buf[a], zs[2*(suffix*b+j)+a])
						groups++
					}
				}
				for i, u := range want {
					compared++
					if buf[i] != u {
						if errors == 0 {
							t.Errorf("layer %d row %d col %d got=%08x want=%08x", l, r+64*b, i, buf[i], u)
						}
						errors++
					}
				}
			}
		}
	}
	fmt.Printf("SPLIT\tcut\tobservations\tarm_adds\tbit_mismatches\tbaseline\tprefix\tside\tweight_B\twrite_B\tmax_issue_ratio\tside8\tdma4_layer\tdma8_layer\n")
	fmt.Printf("SPLIT\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%d\t%.8f\t%d\t%d\t%d\n", splitAt, compared, groups, errors, base, high, low, reads, 4*groups, float64(max(high, low))/float64(base), wideSteps, stores, wideStores)
	if os.Getenv("FFN_ALL") == "yes" && (compared != q.L*128*2 || reads != q.L*128*q.F*5/8) {
		t.Fatal("coverage")
	}
	if path := os.Getenv("FFN_SPILL_VECTORS"); path != "" {
		if os.Getenv("FFN_ALL") != "yes" || t.Failed() {
			t.Fatal("need a complete replay")
		}
		if err := os.WriteFile(path, vectors, 0644); err != nil {
			t.Fatal(err)
		}
	}
}
