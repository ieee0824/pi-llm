package train

import (
	"math"
	"math/rand/v2"

	"github.com/ieee0824/pi-llm/internal/replay"
)

func sphereCodes(seed int) []float32 {
	var table [][8]float32
	for j := range 6 {
		for _, x := range []float32{-1, 1} {
			var row [8]float32
			row[j] = x
			row[6] = .5
			table = append(table, row)
		}
	}
	shuffle(table, replay.NewRandom(seed+1717))
	var out []float32
	for _, r := range table {
		out = append(out, r[:]...)
	}
	return out
}

func (c config) drills() bool {
	return c.Names == "ico" || c.Names == "sphere" || c.Names == "drill" || c.Names == "only" || c.Names == "extra"
}

func (c config) substitute() bool {
	return c.Names == "ico" || c.Names == "sphere" || c.Names == "extra"
}

func (c config) boundary() int {
	if c.Names == "ico" {
		return 1620
	}
	return 1080
}

// A repeated name shares its alias within this example only.
func (c config) aliases(step, j int) [2]vec {
	var pair [2]vec
	if c.Names == "" || c.Names == "plain" || c.Names == "only" {
		return pair
	}
	rng := rand.New(rand.NewPCG(uint64(c.Seed+7000), uint64(step*c.Batch+j)))
	for i := range pair {
		pair[i] = alloc(8)
		for k := range 8 {
			pair[i].x[k] = float32(rng.NormFloat64())
		}
	}
	if !c.substitute() {
		for _, a := range pair {
			for i := range a.x {
				a.x[i] *= .42
			}
		}
		return pair
	}
	dim, span := 3, .74
	if c.Names == "sphere" {
		dim, span = 6, .55
	}
	a, b := pair[0].x, pair[1].x
	cosine := float32(math.Tanh(float64(a[6]))*span - .2)
	unit := func(v []float32) {
		norm := float32(math.Sqrt(float64(dot(v, v)) + 1e-10))
		for i := range v {
			v[i] /= norm
		}
	}
	unit(a[:dim])
	axpy(b[:dim], a[:dim], -dot(a[:dim], b[:dim]))
	unit(b[:dim])
	for i := range dim {
		b[i] = cosine*a[i] + float32(math.Sqrt(1-float64(cosine*cosine)))*b[i]
	}
	for _, v := range pair {
		clear(v.x[dim:])
		v.x[dim] = .5
	}
	return pair
}

func (c config) drill(row []int, j int) example {
	if !c.drills() || j >= c.Batch/4 {
		return answer(row, true)
	}
	r := []int{row[0], 19, 19, 19, row[4], 19, 19, 19, 19, 19, row[10], 18, row[12], 19, 19}
	return example{r, []int{12}}
}
