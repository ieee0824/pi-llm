package train

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
)

// Each point is a row. Use the covariance scatter matrix (normalizing
// constant cancels in the fractions). The largest matrix here is 96x96.
// Jacobi rotations cost little at this scale and handle repeated eigenvalues.
type spaceProjection struct {
	XYZ      [][3]float64
	Fraction [3]float64
	Raw      []byte // base64 in JSON, IEEE 754 binary32 little-endian in row order
}

func spaceProject(rows [][]float32) spaceProjection {
	n, d := len(rows), len(rows[0])
	if n < 2 || d < 3 {
		panic("need at least two points and three axes")
	}
	var out spaceProjection
	mean := make([]float64, d)
	for _, row := range rows {
		if len(row) != d {
			panic("inconsistent dimensions")
		}
		for i, x := range row {
			if math.IsNaN(float64(x)) || math.IsInf(float64(x), 0) {
				panic("invalid point")
			}
			mean[i] += float64(x) / float64(n)
			out.Raw = binary.LittleEndian.AppendUint32(out.Raw, math.Float32bits(x))
		}
	}
	a, v := make([][]float64, d), make([][]float64, d)
	for j := range d {
		a[j] = make([]float64, d)
		v[j] = make([]float64, d)
		v[j][j] = 1
	}
	z := make([]float64, d)
	for _, row := range rows {
		for j, x := range row {
			z[j] = float64(x) - mean[j]
			for k := 0; k <= j; k++ {
				a[j][k] += z[j] * z[k]
			}
		}
	}
	var total float64
	order := make([]int, d)
	for j := range d {
		total += a[j][j]
		order[j] = j
		for k := 0; k < j; k++ {
			a[k][j] = a[j][k]
		}
	}
	out.XYZ = make([][3]float64, n)
	if total == 0 {
		return out
	}
	for sweep := 0; sweep < 80; sweep++ {
		changed := false
		for p := range d {
			for q := p + 1; q < d; q++ {
				b := a[p][q]
				if math.Abs(b) <= total*1e-14 {
					continue
				}
				changed = true
				theta := (a[q][q] - a[p][p]) / (2 * b)
				t := math.Copysign(1, theta) / (math.Abs(theta) + math.Hypot(1, theta))
				c := 1 / math.Hypot(1, t)
				s := c * t
				a[p][p] -= b * t
				a[q][q] += b * t
				a[p][q], a[q][p] = 0, 0
				for k := range d {
					if k != p && k != q {
						x, y := a[k][p], a[k][q]
						a[k][p], a[p][k] = c*x-s*y, c*x-s*y
						a[k][q], a[q][k] = s*x+c*y, s*x+c*y
					}
					x, y := v[k][p], v[k][q]
					v[k][p], v[k][q] = c*x-s*y, s*x+c*y
				}
			}
		}
		if !changed {
			break
		}
		if sweep == 79 {
			panic("unconverged PCA")
		}
	}
	slices.SortStableFunc(order, func(i, j int) int {
		if a[i][i] > a[j][j] {
			return -1
		}
		if a[i][i] < a[j][j] {
			return 1
		}
		return 0
	})
	for i, k := range order[:3] {
		out.Fraction[i] = max(0, a[k][k]/total)
		var peak, ss float64
		for j := range d {
			if math.Abs(v[j][k]) > math.Abs(peak) {
				peak = v[j][k]
			}
		}
		for j, row := range rows {
			var y float64
			for l, x := range row {
				y += (float64(x) - mean[l]) * v[l][k]
			}
			out.XYZ[j][i] = y * math.Copysign(1, peak)
			ss += y * y
		}
		if math.Abs(ss-a[k][k]) > 1e-9*total {
			panic("wrong PCA scale")
		}
		for l := 0; l < i; l++ {
			var dot float64
			for _, p := range out.XYZ {
				dot += p[l] * p[i]
			}
			if math.Abs(dot) > 1e-9*total {
				panic("nonorthogonal PCA results")
			}
		}
	}
	return out
}

func spaceCos(a, b []float32) float64 {
	if len(a) != len(b) {
		panic("dimension mismatch")
	}
	var ab, aa, bb float64
	for i, y := range a {
		q, r := float64(y), float64(b[i])
		ab += q * r
		aa += q * q
		bb += r * r
	}
	if aa == 0 || bb == 0 {
		panic("invalid zero vector")
	}
	return min(1, max(-1, ab/math.Sqrt(aa*bb)))
}

func TestRepSpacePCA(t *testing.T) {
	// Tilted first two axes, nonzero center, and a constant fourth dimension.
	data := [][]float32{{6, 6, 1, 5}, {0, 0, 1, 5}, {5, 1, 1, 5}, {1, 5, 1, 5}, {3, 3, 2, 5}, {3, 3, 0, 5}}
	x := spaceProject(data)
	if len(x.Raw) != 4*4*6 || math.Float32frombits(binary.LittleEndian.Uint32(x.Raw[12:])) != 5 {
		t.Fatal("packing")
	}
	for i, s := range []float64{36, 16, 2} {
		if math.Abs(x.Fraction[i]-s/54) > 1e-10 {
			t.Fatal(x.Fraction)
		}
		if math.Abs(math.Abs(x.XYZ[2*i][i])-math.Sqrt(s/2)) > 1e-10 {
			t.Fatal(x.XYZ)
		}
	}
	for _, v := range [][][]float32{{{0, 0, 0}, {0, 0, 0}}, {{1, 1, 1}, {2, 2, 2}, {3, 3, 3}}} {
		a := spaceProject(v)
		if a.Fraction[1] > 1e-12 || a.Fraction[2] > 1e-12 {
			t.Fatal(a.Fraction)
		}
	}
	if spaceCos([]float32{0, 1}, []float32{1, 0}) != 0 || spaceCos([]float32{1, 1}, []float32{-2, -2}) != -1 {
		t.Fatal("cosine")
	}
}
