package prepare

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
)

// The published ARM fixtures use these specific held-out rows, including
// padding in the two smaller models. Only the input comes from the corpus.
func fixtureInput(name string) ([]int, error) {
	file, index, n := "hundred/dataset", 64, 63
	switch name {
	case "wm":
		file, index, n = "wm/rows", 0, 112
	case "ten":
		file, index, n = "ten/rows", 35, 64
	}
	f, e := os.Open(root + file + ".json")
	if e != nil {
		return nil, e
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	if _, e = dec.Token(); e != nil {
		return nil, e
	}
	var row []int
	for range index + 1 {
		if e = dec.Decode(&row); e != nil {
			return nil, e
		}
	}
	if name == "ten" {
		row = append(append([]int{1}, row...), 2)
		for len(row) < n {
			row = append(row, 0)
		}
	}
	if len(row) < n {
		return nil, fmt.Errorf("short input row")
	}
	for _, id := range row {
		if id < 0 || id >= models[name].v {
			return nil, fmt.Errorf("invalid ID %d", id)
		}
	}
	return row[:n], nil
}

func dot(x, y []float32) float32 {
	var sum float32
	for i, v := range x {
		sum += v * y[i]
	}
	return sum
}

func linear(w, x []float32) []float32 {
	out := make([]float32, len(w)/len(x))
	for i := range out {
		out[i] = dot(x, w[i*len(x):])
	}
	return out
}

func normed(x, w []float32) []float32 {
	scale := float32(1 / math.Sqrt(float64(dot(x, x))/float64(len(x))+1e-5))
	y := make([]float32, len(x))
	for i, v := range x {
		y[i] = v * scale * w[i]
	}
	return y
}

func rotate(x []float32, t int) {
	for i := 0; i < len(x); i += 2 {
		sn, cs := math.Sincos(float64(t) * math.Pow(10000, -float64(i)/float64(len(x))))
		a, b := x[i], x[i+1]
		x[i], x[i+1] = a*float32(cs)-b*float32(sn), a*float32(sn)+b*float32(cs)
	}
}

type cache [2][2][][]float32

func attention(q []float32, h, pos int, keys, values [][]float32) []float32 {
	ctx := make([]float32, len(q))
	scores := make([]float32, pos+1)
	for head := range len(q) / h {
		query := q[head*h : (head+1)*h]
		rotate(query, pos)
		start := head / 2 * h
		for i := range scores {
			scores[i] = dot(query, keys[i][start:]) / float32(math.Sqrt(float64(h)))
		}
		peak := slices.Max(scores)
		var total float32
		for i, x := range scores {
			scores[i] = float32(math.Exp(float64(x - peak)))
			total += scores[i]
		}
		for i, x := range scores {
			for j, v := range values[i][start : start+h] {
				ctx[head*h+j] += x / total * v
			}
		}
	}
	return ctx
}

// Each position sees the boundary followed by the pooled states of previous
// tokens. This causal order avoids repeatedly evaluating the whole sequence.
func (m layout) logits(w map[string][]float32, ids []int) [][]float32 {
	var kv cache
	half := m.d / 2
	for i := range 4 {
		b := w["boundary"][i*half : (i+1)*half]
		kv[i/2][i%2] = [][]float32{b}
	}
	out := make([][]float32, len(ids))
	for pos, id := range ids {
		x := slices.Clone(w["embed.weight"][id*m.d : (id+1)*m.d])
		var states [5][]float32
		for i := range 5 {
			states[i] = slices.Clone(x)
			layer := func(k string) []float32 { return w[fmt.Sprintf("layers.%d.%s.weight", i, k)] }
			q := linear(layer("q"), normed(x, layer("att")))
			z := attention(q, m.h, pos, kv[0][i%2], kv[1][i%2])
			for j, v := range linear(layer("out"), z) {
				x[j] += v
			}
			y := normed(x, layer("ff"))
			gate, up := linear(layer("gate"), y), linear(layer("up"), y)
			for j, v := range gate {
				up[j] *= v / (1 + float32(math.Exp(-float64(v))))
			}
			for j, v := range linear(layer("down"), up) {
				x[j] += v
			}
		}
		out[pos] = linear(w["embed.weight"], normed(x, w["final.weight"]))
		for r, prefix := range []string{"kmix.", "vmix."} {
			var pre [5][]float32
			for i, s := range states {
				pre[i] = normed(s, w[prefix+"pre.weight"])
			}
			weights := linear(w[prefix+"router.weight"], slices.Concat(pre[0], pre[2], pre[4]))
			for c := range 2 {
				mixed := make([]float32, m.d)
				for i, s := range pre {
					j := c*5 + i
					a := weights[j] + w[prefix+"router.bias"][j]
					for k, v := range s {
						mixed[k] += v * a
					}
				}
				proj := linear(w[fmt.Sprintf("%sproj.%d.weight", prefix, c)], normed(mixed, w[prefix+"post.weight"]))
				if r == 0 {
					for k := range slices.Chunk(proj, m.h) {
						copy(k, normed(k, w[fmt.Sprintf("kn.%d.weight", c)]))
						rotate(k, pos)
					}
				}
				kv[r][c] = append(kv[r][c], proj)
			}
		}
	}
	return out
}

func reference(name, path string) error {
	m, ok := models[name]
	if !ok || m.standard || name == "base" {
		return fmt.Errorf("unsupported reference model %q", name)
	}
	ids, e := fixtureInput(name)
	if e != nil {
		return e
	}
	w, e := readModel(path, m)
	if e != nil {
		return e
	}
	var pred []int
	for _, row := range m.logits(w, ids) {
		best := slices.Index(row, slices.Max(row))
		if best < 0 {
			return fmt.Errorf("invalid logits")
		}
		pred = append(pred, best)
	}
	var b strings.Builder
	emit := func(k string, values []int) {
		var nums []string
		for _, v := range values {
			nums = append(nums, strconv.Itoa(v))
		}
		fmt.Fprintf(&b, "static const int %s[] = {%s};\n", k, strings.Join(nums, ","))
	}
	emit("inputs", ids)
	emit("expected", pred)
	return save(name+"/reference.h", []byte(b.String()))
}

// Compare the full vocabulary at every position in one held-out fixture.
func checkWiden(path string) error {
	ids, e := fixtureInput("hundred")
	if e != nil {
		return e
	}
	base, e := readModel(path, models["base"])
	if e != nil {
		return e
	}
	wide, e := readModel(root+"hundred/wide.safetensors", models["hundred"])
	if e != nil {
		return e
	}
	a, b := models["base"].logits(base, ids), models["hundred"].logits(wide, ids)
	var delta float64
	equal := 0
	for i, row := range a {
		if slices.Index(row, slices.Max(row)) == slices.Index(b[i], slices.Max(b[i])) {
			equal++
		}
		for j, x := range row {
			delta = max(delta, math.Abs(float64(x)-float64(b[i][j])))
		}
	}
	fmt.Printf("widen: top1 %d/%d, max_abs %.8g\n", equal, len(ids), delta)
	if !(delta < .005) {
		return fmt.Errorf("widening changed logits beyond tolerance")
	}
	return nil
}
