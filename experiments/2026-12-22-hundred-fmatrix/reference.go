//go:build ignore

// Run with reference.sh in a pinned copy of FMatrix. No module dependency is
// added to pi-llm. Matrix coefficients are the exact q * group_step int8s.
package main

import (
	"fmatrix"
	"fmt"
	"os"
)

func read(p string) []byte {
	b, err := os.ReadFile(p)
	if err != nil {
		panic(err)
	}
	return b
}

func values(data []byte) []float32 {
	a := make([]float32, len(data))
	for i, b := range data {
		a[i] = float32(int8(b))
	}
	return a
}

func test(id, key string, raw, x []byte, m, k int) {
	a, b := values(raw[:m*k]), values(x[:k])
	gold := make([]int64, m)
	for i, v := range a {
		gold[i/k] += int64(v) * int64(b[i%k])
	}
	d := fmatrix.Patch(a, m, k, 32)
	c := make([]float32, m)
	d.Mul(c, b, 1)
	check := func() int {
		n := 0
		for i, v := range c {
			if float64(v) != float64(gold[i]) {
				panic(fmt.Sprintf("%s %s at %d: %g != %d", id, key, i, v, gold[i]))
			}
			n++
		}
		return n
	}
	matches := check()
	basis, refs, corr := d.ProductsPerColumn()
	packed, verified := 0, 0
	if p, ok := d.PackPatch16(b, 1); ok {
		packed = p.LeftBytes()
		clear(c)
		var work fmatrix.DictionaryWorkspace
		work.MulPatch16(c, p)
		verified = check()
	}
	fmt.Printf("%s,%s,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d,%d\n", id, key, m, k, d.Groups(), d.Bytes(), basis, refs, corr, matches, packed, verified, 4*m*k)
}

func main() {
	const D, F, V, L = 1152, 4352, 8192, 5
	const gate = V*(D+4) + 2*L*D*4 + 2*L*D*(D+4)
	const down = gate + L*F*(D+4)
	const up = down + L*D*(F+4)
	fmt.Println("model,field,rows,cols,groups,patch_bytes,basis,refs,corrections,exact,patch16_left,patch16_exact,fp32_bytes")
	for _, id := range []string{"Q4", "W50", "W75"} {
		w := read("../" + id + ".bin")
		x := read("../" + id + ".input")
		if len(w) != 101205328 || len(x) != D+F {
			panic("invalid shape")
		}
		test(id, "gate", w[gate:], x, F, D)
		test(id, "up", w[up:], x, F, D)
		test(id, "down", w[down:], x[D:], D, F)
	}
}
