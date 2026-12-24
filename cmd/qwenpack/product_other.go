//go:build !darwin || !cgo

package main

func product(x, w, y []float32, n, m, k int) {
	for a := 0; a < n; a++ {
		for b := 0; b < m; b++ {
			var v float32
			for c := 0; c < k; c++ {
				v += x[a*k+c] * w[b*k+c]
			}
			y[a*m+b] = v
		}
	}
}
