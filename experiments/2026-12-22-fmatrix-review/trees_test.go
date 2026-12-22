package main

import (
	"math/rand/v2"
	"slices"
	"testing"
)

// Check Prim against a separately constructed list of all edges including
// root edges, then Kruskal. Include zero, repeated and signed rows.
func TestResidualProducts(t *testing.T) {
	rng := rand.New(rand.NewPCG(42, 77))
	for n := 1; n <= 13; n++ {
		for k := 1; k <= 11; k++ {
			a := make([]int8, (n+1)*k)
			for j := range n * k {
				a[j] = int8(rng.IntN(5) - 2)
			}
			if n > 5 {
				copy(a[k:2*k], a[:k])
				clear(a[2*k : 3*k])
			}
			s, order, parent := mst(a[:n*k], k)
			verify(a[:n*k], k, s, order, parent)
			type edge struct{ j, l, d int }
			var es []edge
			for j := range n + 1 {
				for l := range j {
					d := 0
					for m := range k {
						if a[j*k+m] != a[l*k+m] {
							d++
						}
					}
					es = append(es, edge{j, l, d})
				}
			}
			slices.SortFunc(es, func(a, b edge) int { return a.d - b.d })
			id := make([]int, n+1)
			for i := range id {
				id[i] = i
			}
			expected := 0
			for _, e := range es {
				u, v := id[e.j], id[e.l]
				if u == v {
					continue
				}
				expected += e.d
				for j := range id {
					if id[j] == v {
						id[j] = u
					}
				}
			}
			if s.Products != expected {
				t.Fatalf("%d x %d: products=%d, want %d", n, k, s.Products, expected)
			}
		}
	}
}

func TestNearestEven(t *testing.T) {
	w := []float32{0, 0, 0, 0, 7, -7, 1.5, -2.5}
	if !slices.Equal(quantized(w, 4, 4), []int8{0, 0, 0, 0, 7, -7, 2, -2}) {
		t.Fatal("row scale or rounding")
	}
}

func TestSharedProjections(t *testing.T) {
	for _, name := range []string{"vmix.proj.0.a.weight", "vmix.proj.1.b.weight", "layers.0.q_lora.weight", "final.weight"} {
		if family(name) != "" {
			t.Fatalf("included extra tensor %s", name)
		}
	}
	for _, name := range []string{"kmix.proj.0.weight", "vmix.proj.1.weight"} {
		if family(name) != "kv" {
			t.Fatalf("missed tensor %s", name)
		}
	}
}
