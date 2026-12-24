package qwen

import (
	"math"
	"testing"
)

func TestCorrelationCost(t *testing.T) {
	const k = G * 2
	in := make([]float32, k*20)
	diag := make([]float64, k)
	for i := range in {
		in[i] = float32(math.Sin(float64(i%k)/11 + float64(i/k)/4))
		diag[i%k] += float64(in[i]) * float64(in[i])
	}
	corr := Correlations{}
	corr.Observe("test", in, k)
	w := importance(diag, k, false)
	h := offDiagonal(corr["test"], diag, w)
	var different int
	for b := 0; b < k; b += G {
		for i := 0; i < G; i++ {
			if h[b+i][i] != 0 {
				t.Fatal("diagonal")
			}
			for j := 0; j < G; j++ {
				if math.Abs(float64(h[b+i][j]*w[b+i]-h[b+j][i]*w[b+j])) > 1e-5 {
					t.Fatal("asymmetry")
				}
			}
		}
		for seed := 0; seed < 100; seed++ {
			var x Block
			for j := range x {
				x[j] = float32(math.Cos(float64(seed+j*37)) * float64(j%5+1))
			}
			scale, codes := fit(&x, (*Block)(w[b:]), true)
			value := func() float64 {
				var sum float64
				for i, v := range x {
					u := float64(float32(int(codes[i])-8)*scale - v)
					row := u
					for j, hij := range h[b+i] {
						row += float64(hij) * float64(float32(int(codes[j])-8)*scale-x[j])
					}
					sum += float64(w[b+i]) * u * row
				}
				return sum
			}
			before := value()
			adjust(&x, scale, &codes, h[b:b+G])
			after := value()
			if after > before+1e-5 {
				t.Fatal(seed, before, after)
			}
			if after < before-1e-4 {
				different++
			}
			for _, c := range codes {
				if c > 15 {
					t.Fatal(c)
				}
			}
		}
	}
	if different == 0 {
		t.Fatal("refinement never changed a code")
	}
}
