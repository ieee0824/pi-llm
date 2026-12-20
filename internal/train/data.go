package train

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"

	"github.com/ieee0824/pi-llm/internal/replay"
)

type config struct {
	Names                      string
	Staged, Repair             bool
	Task, Arch                 string
	Seed, Batch, Width, Tokens int
	Rate                       float64
}

type dataset struct {
	rows   []example
	pools  [3][4][]int
	valid  []example
	digest [32]byte
}

func (c config) spec() (shape, string, error) {
	s := shape{8, 24, 24, 4, 5, c.Arch, 0}
	if c.Arch != "tf" && c.Arch != "wm" {
		return s, "", fmt.Errorf("arch must be tf or wm")
	}
	if c.Width != 8 {
		if c.Task != "relation" && c.Task != "trace" || c.Width < 8 || c.Width > 256 || c.Width%8 != 0 {
			return s, "", fmt.Errorf("width requires relation or trace and a multiple of 8 in [8,256]")
		}
		s.d, s.f = c.Width, 3*c.Width
	}
	switch c.Task {
	case "relation", "trace":
		if c.Task == "relation" {
			s.v = 22
		}
		return s, "relations/train.jsonl", nil
	case "identity":
		return s, "identity/identity.jsonl", nil
	case "kin", "mix-A", "mix-O", "mix-L", "mix-P":
		if c.Task == "mix-A" {
			s.f = 88
		}
		return s, "kin/train.jsonl", nil
	case "direct", "step", "rotate", "multi-trace":
		tag := c.Task
		if tag == "rotate" {
			tag = "step"
		}
		if tag == "multi-trace" {
			tag = "trace"
		}
		return s, fmt.Sprintf("multi/%s-%d.json", tag, c.Seed), nil
	case "grammar", "person", "person_aux", "person3", "time", "time3", "time_shift", "lex", "joint", "large", "large3":
		if c.Arch != "tf" {
			return s, "", fmt.Errorf("phrase models require tf")
		}
		s = shape{12, 30, 52, 4, 2, "phrase", 0}
		switch c.Task {
		case "person3", "time3", "time_shift":
			s.depth, s.f = 3, 12
			if c.Task == "time_shift" {
				s.shift = 2
			}
		case "large":
			s.d, s.h, s.f = 24, 8, 72
		case "large3":
			s.d, s.h, s.f, s.depth = 24, 8, 42, 3
		}
		return s, "phrase/train.jsonl", nil
	case "ja":
		s = shape{128, 384, 256, 16, 5, c.Arch, 0}
	case "wm":
		s = shape{128, 384, 576, 16, 5, c.Arch, 0}
	case "ten":
		s = shape{384, 1152, 4096, 32, 5, c.Arch, 0}
	case "context":
		return shape{128, 384, 8192, 16, 5, c.Arch, 0}, "hundred/dataset.json", nil
	case "base":
		return shape{384, 1152, 8192, 32, 5, c.Arch, 0}, "hundred/dataset.json", nil
	case "hundred":
		return shape{1152, 4352, 8192, 32, 5, c.Arch, 0}, "hundred/dataset.json", nil
	case "merged", "authors":
		path := "merged/rows.json"
		if c.Task == "authors" {
			path = "merged/authors/rows.json"
		}
		return shape{1152, 1152, 8192, 32, 5, c.Arch, 0}, path, nil
	default:
		return s, "", fmt.Errorf("unknown task %q", c.Task)
	}
	return s, c.Task + "/rows.json", nil
}

type record struct {
	IDs, Roles            []int
	Prompt, Answer, Split string
}

func alphabet() map[rune]int {
	chars := []rune("凛澪杏結葵楓朝昼夕夜森海山庭家浜鳥を眺め貝を集め星を見花を植え本を調べ砂を固めの姉は。、がで次前（）日記予定たる：")
	slices.Sort(chars)
	ids := map[rune]int{}
	for i, r := range slices.Compact(chars) {
		ids[r] = i + 2
	}
	return ids
}

func diary(a record, task string, ids map[rune]int, r *replay.Random) (example, error) {
	prompt := []rune(a.Prompt)
	if len(prompt) != 40 || len(a.Roles) != len([]rune(a.Answer))+1 || len(a.Roles) > 13 {
		return example{}, fmt.Errorf("bad diary example")
	}
	if task == "time3" || task == "time_shift" {
		parts := strings.Split(string(prompt[12:27]), "、")
		if len(parts) != 4 {
			return example{}, fmt.Errorf("bad route")
		}
		order := r.Sample([]int{0, 1, 2, 3}, 4)
		var route []string
		for _, i := range order {
			route = append(route, parts[i])
		}
		copy(prompt[12:27], []rune(strings.Join(route, "、")))
	}
	var x example
	for _, ch := range string(prompt) + a.Answer {
		if ids[ch] == 0 {
			return x, fmt.Errorf("unknown character %c", ch)
		}
		x.ids = append(x.ids, ids[ch])
	}
	x.ids = append(x.ids, 1)
	role := map[string]int{"grammar": 0, "person": 1, "person3": 1, "time": 2, "time3": 2, "time_shift": 2, "lex": 3}
	if task == "person_aux" {
		task = "person"
	}
	j, expert := role[task]
	for i, v := range a.Roles {
		if !expert || v == j {
			x.targets = append(x.targets, 40+i)
		}
	}
	return x, nil
}

func (c config) dataset(s shape, path string) (*dataset, error) {
	raw, e := os.ReadFile("build/prepare/" + path)
	if e != nil {
		return nil, e
	}
	d := &dataset{}
	hash := sha256.New()
	json.NewEncoder(hash).Encode(c)
	hash.Write(raw)
	copy(d.digest[:], hash.Sum(nil))
	if strings.HasSuffix(path, "jsonl") {
		dec := json.NewDecoder(bytes.NewReader(raw))
		ids := alphabet()
		rng := replay.NewRandom(175)
		for dec.More() {
			if s.kind == "phrase" {
				var a record
				if e = dec.Decode(&a); e != nil {
					return nil, e
				}
				ex, e := diary(a, c.Task, ids, rng)
				if e != nil {
					return nil, e
				}
				d.rows = append(d.rows, ex)
				continue
			}
			var a struct {
				IDs   []int
				Split string
			}
			if e = dec.Decode(&a); e != nil {
				return nil, e
			}
			row := a.IDs
			switch c.Task {
			case "identity", "trace", "relation":
				if len(row) != 13 {
					return nil, fmt.Errorf("bad relation row")
				}
				if c.Task == "trace" {
					person, swap := 0, 0
					if row[10] == row[4] {
						person = 1
					}
					if row[8] == 20 {
						swap = 1
					}
					row = append(row[:12], 22+person, 22+(person^swap), row[12])
				}
			default:
				if len(row) != 7 || row[2] < 12 || row[2] > 14 {
					return nil, fmt.Errorf("bad fact row")
				}
				k := 0
				if row[0] != row[5] {
					k += 2
				}
				if row[2] != row[3] {
					k++
				}
				j := row[2] - 12
				if c.Task == "kin" {
					j = 0
				}
				d.pools[j][k] = append(d.pools[j][k], len(d.rows))
			}
			x := answer(row, c.Task == "trace")
			if c.Task == "identity" && a.Split != "train" {
				d.valid = append(d.valid, x)
			} else {
				d.rows = append(d.rows, x)
			}
		}
	} else {
		var rows [][]int
		if e = json.Unmarshal(raw, &rows); e != nil {
			return nil, e
		}
		held := 256
		if c.Task == "merged" || c.Task == "authors" {
			// Adaptation rows contain training windows only. Share the original
			// validation set without retaining the other 100M training examples.
			f, err := os.Open("build/prepare/hundred/dataset.json")
			if err != nil {
				return nil, err
			}
			defer f.Close()
			dec := json.NewDecoder(f)
			if _, err = dec.Token(); err != nil {
				return nil, err
			}
			prefix := make([][]int, held)
			for i := range prefix {
				if err = dec.Decode(&prefix[i]); err != nil {
					return nil, err
				}
			}
			rows = append(prefix, rows...)
		}
		for i, row := range rows {
			if s.v == 24 {
				if len(row) < 5 {
					return nil, fmt.Errorf("short exchange row")
				}
				d.rows = append(d.rows, answer(row, c.Task == "multi-trace"))
				continue
			}
			if c.Task == "ten" {
				row = append(append([]int{1}, row...), 2)
			}
			if c.Tokens > 0 && len(row) > c.Tokens+1 {
				row = row[:c.Tokens+1]
			}
			for len(row) > 1 && row[len(row)-1] == 0 {
				row = row[:len(row)-1]
			}
			x := example{ids: row}
			for j := 1; j < len(row); j++ {
				if row[j] != 0 {
					x.targets = append(x.targets, j)
				}
			}
			if i < held {
				d.valid = append(d.valid, x)
			} else {
				d.rows = append(d.rows, x)
			}
		}
	}
	if len(d.rows) == 0 {
		return nil, fmt.Errorf("empty dataset")
	}
	for _, group := range [][]example{d.rows, d.valid} {
		for _, x := range group {
			if len(x.ids) < 2 || len(x.ids) > 113 || len(x.targets) == 0 {
				return nil, fmt.Errorf("invalid sequence length or mask")
			}
			for _, id := range x.ids {
				if id < 0 || id >= s.v {
					return nil, fmt.Errorf("bad token %d", id)
				}
			}
		}
	}
	if c.fixedKin() {
		for j, g := range d.pools {
			if j > 0 && c.Task == "kin" {
				break
			}
			for _, p := range g {
				if len(p) == 0 {
					return nil, fmt.Errorf("missing training pool")
				}
			}
		}
	}
	return d, nil
}

func answer(row []int, trace bool) example {
	n := len(row) - 1
	idx := []int{n}
	if trace {
		idx = []int{n - 2, n - 1, n}
	}
	return example{row, idx}
}

func (c config) fixedKin() bool { return c.Task == "kin" || strings.HasPrefix(c.Task, "mix-") }
func (c config) fixed() bool {
	return c.substitute() || c.fixedKin() || c.Task == "step" || c.Task == "rotate" || c.Task == "direct" || c.Task == "multi-trace"
}

func shuffle[T any](a []T, r *replay.Random) {
	for i := len(a) - 1; i > 0; i-- {
		j := r.Below(i + 1)
		a[i], a[j] = a[j], a[i]
	}
}

func (c config) stream(d *dataset, s shape) func() example {
	r := replay.NewRandom(c.Seed)
	if c.Repair {
		r = replay.NewRandom(c.Seed + 500)
	}
	if c.Names == "extra" {
		r = replay.NewRandom(c.Seed + 1000)
	}
	i := 0
	order := make([]int, len(d.rows))
	for j := range order {
		order[j] = j
	}
	if c.Task == "ten" {
		slices.SortStableFunc(order, func(i, j int) int { return len(d.rows[i].ids) - len(d.rows[j].ids) })
		batches := slices.Collect(slices.Chunk(order, 64))
		shuffle(batches, replay.NewRandom(409))
		order = slices.Concat(batches...)
	}
	return func() example {
		j := i
		i++
		switch {
		case c.Task == "kin":
			g := d.pools[0][j%4]
			return d.rows[g[r.Below(len(g))]]
		case strings.HasPrefix(c.Task, "mix-"):
			selected := strings.IndexByte("OLP", c.Task[4])
			if selected < 0 {
				selected = j % 3
			}
			var ix int
			for k := range 3 {
				g := d.pools[k][j%4]
				v := g[r.Below(len(g))]
				if k == selected {
					ix = v
				}
			}
			return d.rows[ix]
		case s.kind == "phrase" || c.Task == "ja":
			return d.rows[r.Below(len(order))]
		case c.Task == "relation" || c.Task == "trace" || c.Task == "identity":
			if c.Names != "" && c.Names != "extra" && j == c.boundary()*c.Batch {
				r = replay.NewRandom(c.Seed + 500)
			}
			if j%len(order) == 0 {
				for k := range order {
					order[k] = k
				}
				if c.Staged && j < 20*len(order) {
					var simple []int
					for k, x := range d.rows {
						if x.ids[8] == 21 {
							simple = append(simple, k)
						}
					}
					if len(simple) > 0 {
						for k := range order {
							order[k] = simple[k%len(simple)]
						}
					}
				}
				shuffle(order, r)
			}
		}
		return d.rows[order[j%len(order)]]
	}
}

// Fixed icosahedral entity codes with a fresh rigid rotation for each batch.
func codes(seed int) []float32 {
	phi := (1 + math.Sqrt(5)) / 2
	var vs [][8]float32
	for i := range 3 {
		for _, a := range []float64{-1, 1} {
			for _, b := range []float64{-1, 1} {
				v := [3]float64{0, a, b * phi}
				var code [8]float32
				for j := range 3 {
					code[j] = float32(v[(j+i)%3] / math.Sqrt(1+phi*phi))
				}
				code[3] = .5
				vs = append(vs, code)
			}
		}
	}
	shuffle(vs, replay.NewRandom(seed+1717))
	var out []float32
	for _, v := range vs {
		out = append(out, v[:]...)
	}
	return out
}

func rotateCodes(dst, src []float32, r *replay.Random) {
	var q [4]float64
	var ss float64
	for i := 0; i < 4; i += 2 {
		angle := 2 * math.Pi * r.Uniform()
		rad := math.Sqrt(-2 * math.Log(1-r.Uniform()))
		q[i], q[i+1] = rad*math.Cos(angle), rad*math.Sin(angle)
		ss += rad * rad
	}
	for i := range q {
		q[i] /= math.Sqrt(ss)
	}
	w, x, y, z := q[0], q[1], q[2], q[3]
	mat := [3][3]float64{{1 - 2*(y*y+z*z), 2 * (x*y - z*w), 2 * (x*z + y*w)}, {2 * (x*y + z*w), 1 - 2*(x*x+z*z), 2 * (y*z - x*w)}, {2 * (x*z - y*w), 2 * (y*z + x*w), 1 - 2*(x*x+y*y)}}
	copy(dst, src)
	for i := 0; i < len(src); i += 8 {
		for j, row := range mat {
			var sum float64
			for k, v := range row {
				sum += v * float64(src[i+k])
			}
			dst[i+j] = float32(sum)
		}
	}
}
