package qwen

import (
	"fmt"
	"math"
	"runtime"
	"sync"
)

// Importance contains the second moment of the input to each linear layer.
// Accumulation and clipping live only on the host.
type Importance map[string][]float64
type Block [G]float32

func round4(v float32) int {
	return max(0, min(15, int(v+8.5))) - 8
}

// Fit a signed scale for levels [-8,7]. Try either orientation and several
// clipping thresholds. Alternate nearest codes and a 1-D least-squares
// projection. Retain the original solution if re-fitting doesn't help.
func fit(x *Block, w *Block, tune bool) (float32, [G]byte) {
	var peak, abs float32
	for _, v := range x {
		a := v
		if a < 0 {
			a = -a
		}
		if a > abs {
			abs, peak = a, v
		}
	}
	var codes [G]byte
	if abs == 0 {
		for i := range codes {
			codes[i] = 8
		}
		return 0, codes
	}
	best := peak / (-8)
	if tune {
		loss := float32(math.MaxFloat32)
		for _, step := range [...]float32{-8, -8.75, -9.75, 7, 8, 9} {
			s := peak / step
			for iter := 0; iter < 4; iter++ {
				inv := 1 / s
				var xy, yy float32
				for i, v := range x {
					y := float32(round4(v * inv))
					wy := w[i] * y
					xy += wy * v
					yy += wy * y
				}
				if yy == 0 {
					break
				}
				// With weights fixed, minimize error = xx - xy^2/yy.
				next := xy / yy
				if score := -xy * next; score < loss {
					loss, best = score, next
				}
				if s == next {
					break
				}
				s = next
			}
		}
	}
	inv := 1 / best
	for i, v := range x {
		codes[i] = byte(round4(v*inv) + 8)
	}
	return best, codes
}

func importance(v []float64, cols int, emb bool) []float32 {
	r := make([]float32, cols)
	var total float64
	for _, x := range v {
		total += x
	}
	for i := range r {
		r[i] = 1
		if total > 0 {
			// Smooth the diagonal to limit the effect of rare activations in a
			// small calibration corpus. The tied lookup needs every component.
			a := v[i] * float64(cols) / total
			floor := 0.05
			if emb {
				floor = 0.5
			}
			r[i] = float32(floor + (1-floor)*a)
		}
	}
	return r
}

func packMatrix(b []byte, t Tensor, x, w []float32, tune bool, gram []Block) {
	c := t.Cols
	var wg sync.WaitGroup
	workers := min(runtime.GOMAXPROCS(0), t.Rows/16)
	for worker := 0; worker < workers; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for row := worker * 16; row < t.Rows; row += workers * 16 {
				for lane := 0; lane < 16; lane++ {
					for j := 0; j < c; j += G {
						i := (row+lane)*c + j
						scale, codes := fit((*Block)(x[i:]), (*Block)(w[j:]), tune)
						if gram != nil {
							adjust((*Block)(x[i:]), scale, &codes, gram[j:j+G])
						}
						LE.PutUint32(b[t.Scales+4*(i/G):], math.Float32bits(scale))
						p := t.Off + row*c/2 + lane*4 + j*8
						for a := 0; a < G; a += 8 {
							for k := 0; k < 4; k++ {
								b[p+k] = codes[a+k] | codes[a+k+4]<<4
							}
							p += 64
						}
					}
				}
			}
		}()
	}
	wg.Wait()
}

func Pack(m Model, variant string, imp Importance) ([]byte, error) {
	return Coder05.Pack(m, variant, imp)
}

func (p Profile) Pack(m Model, variant string, imp Importance) ([]byte, error) {
	return p.pack(m, variant, imp, nil)
}

func (p Profile) pack(m Model, variant string, imp Importance, corr Correlations) ([]byte, error) {
	if variant != "A" && variant != "B" && variant != "C" {
		return nil, fmt.Errorf("unknown quantizer %q", variant)
	}
	b := make([]byte, p.Size())
	copy(b, p.ArchiveHeader())
	for _, t := range p.Layout() {
		x := m[t.Key]
		if len(x) != t.Rows*max(1, t.Cols) {
			return nil, fmt.Errorf("wrong shape %s", t.Key)
		}
		if t.Cols == 0 {
			for i, v := range x {
				LE.PutUint32(b[t.Off+4*i:], math.Float32bits(v))
			}
			continue
		}
		var v []float64
		if variant == "C" {
			v = imp[t.Key]
			if len(v) != t.Cols {
				return nil, fmt.Errorf("missing calibration for %s", t.Key)
			}
		}
		w := importance(v, t.Cols, t.Key == Emb)
		var gram []Block
		if corr != nil && t.Key != Emb {
			if len(corr[t.Key]) != t.Cols*G {
				return nil, fmt.Errorf("missing input moments for %s", t.Key)
			}
			gram = offDiagonal(corr[t.Key], v, w)
		}
		packMatrix(b, t, x, w, variant != "A", gram)
	}
	return b, nil
}
