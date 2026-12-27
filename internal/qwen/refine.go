package qwen

// Correlations holds one uncentred second-moment matrix per group of
// 32 channels, in float64. No extra statistics are sent to the Pi.
type Correlations map[string][]float64

func (c Correlations) Observe(key string, x []float32, k int) {
	if key == Emb {
		return // tied lookup rows also need to work as input embeddings
	}
	if c[key] == nil {
		c[key] = make([]float64, k*G)
	}
	a := c[key]
	for off := 0; off < len(x); off += G {
		block := (*Block)(x[off:])
		base := (off % k) * G
		for i, v := range block {
			dst := (*[G]float64)(a[base+i*G:])
			for j := 0; j < i; j++ {
				dst[j] += float64(v) * float64(block[j])
			}
		}
	}
}

// Predivide each off-diagonal entry by its diagonal. The latter equals
// 0.05 + 0.95 * E[x_i^2]/mean. Retain half the strength of correlations.
func offDiagonal(a, diagonal []float64, w []float32) []Block {
	h := make([]Block, len(w))
	var total float64
	for _, d := range diagonal {
		total += d
	}
	if total == 0 {
		return h
	}
	f := .475 * float64(len(w)) / total
	for base := 0; base < len(w); base += G {
		for i := 0; i < G; i++ {
			for j := 0; j < i; j++ {
				t := f * a[(base+i)*G+j]
				h[base+i][j] = float32(t / float64(w[base+i]))
				h[base+j][i] = float32(t / float64(w[base+j]))
			}
		}
	}
	return h
}

// Hold the signed scale fixed. Minimize the group quadratic error over
// one integer at a time. Residuals are in units of the signed scale.
func adjust(x *Block, scale float32, codes *[G]byte, gram []Block) {
	if scale == 0 {
		return
	}
	var target, residual Block
	for i, v := range x {
		target[i] = v / scale
		residual[i] = float32(int(codes[i])-8) - target[i]
	}
	for pass := 0; pass < 2; pass++ {
		changed := false
		for i, h := range gram {
			var b float32
			for j, v := range h {
				b += v * residual[j]
			}
			y := round4(target[i] - b)
			if c := byte(y + 8); c != codes[i] {
				codes[i] = c
				residual[i] = float32(y) - target[i]
				changed = true
			}
		}
		if !changed {
			break
		}
	}
}

func PackCorrelated(m Model, imp Importance, c Correlations) ([]byte, error) {
	return Coder05.pack(m, "C", imp, c)
}
