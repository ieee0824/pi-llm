//go:build ignore

package qpu

import (
	"fmt"
	q "github.com/ieee0824/pi-llm/internal/qwen"
	"os"
	"slices"
	"testing"
)

// The input pair is copied from the FFN fixture at the same layer. It
// exercises every coefficient and the zero correction under both paths.
func TestProject(t *testing.T) {
	d := readPayload(t)
	for _, spec := range []struct {
		key, base, fold string
		rows            int
	}{{"q", "sixloop", "foldsix", 1152}, {"o", "issue2", "fold2", 768}} {
		read := func(name string) mode { return mode{name: name, code: program(t, "gemv4qwen"+name), contiguous: true} }
		ref, test := read(spec.base), read(spec.fold)
		if len(test.code)*8 > 4096 {
			t.Fatal("program size")
		}
		num, req, steps0, steps1 := 0, 0, 0, 0
		for l := range q.L {
			if os.Getenv("QUICK") == "yes" && l != 0 && l != 23 {
				continue
			}
			w := d.ts[q.Layer(l, "self_attn."+spec.key+"_proj.weight")]
			if w.Rows != 896 || w.Cols != 896 {
				t.Fatal("projection shape")
			}
			if spec.rows == 1152 {
				for i, key := range []string{"k", "v"} {
					z := d.ts[q.Layer(l, "self_attn."+key+"_proj.weight")]
					r := 896 + i*128
					if z.Off != w.Off+r*896/2 || z.Scales != w.Scales+4*r*896/32 || z.Rows != 128 || z.Cols != 896 {
						t.Fatal("qkv planes")
					}
				}
				w.Rows = 1152
			}
			for id := range 192 {
				if os.Getenv("QUICK") == "yes" && id%16 != 0 && id%16 != 15 {
					continue
				}
				f := func(packed bool) data {
					return fixture(d.b, w, spec.rows, id, 2, d.x[l][0], packed, false, false, false, false)
				}
				raw, packed := f(false), f(true)
				if !slices.Equal(raw.weights, packed.weights) || !slices.Equal(raw.results, packed.results) {
					t.Fatal("address set")
				}
				want, c0 := executeRow(t, raw, ref, id)
				got, c1 := executeRow(t, packed, test, id)
				if !slices.Equal(want, got) {
					t.Fatalf("%s L%d id=%d got %08x want %08x", spec.key, l, id, got, want)
				}
				num += len(got)
				req += len(packed.weights)
				steps0 = max(steps0, c0.steps)
				steps1 = max(steps1, c1.steps)
			}
		}
		fmt.Printf("PROJECT %s %s -> %s outputs=%d reads=%d code=%dB issues=%d->%d mismatch=0\n", spec.key, spec.base, spec.fold, num, req, 8*len(test.code), steps0, steps1)
	}
}
