package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"golang.org/x/text/unicode/norm"
	"math"
	"os"
	"sort"
	"strings"
)

// Incremental inference for the 12-wide, three-head micro-diary models.
type layer struct {
	att, ff, qkv, proj, up, down []float32
	keys, values                 [52][12]float32
}
type expert struct {
	emb, pos, norm []float32
	layers         []layer
	shift          bool
}
type diary struct {
	chars   []string
	gate    map[string][]float32
	experts [4]expert
}

func loadExpert(tag string) (expert, error) {
	w, e := readWeights("ja/phrase/" + tag + "_41.safetensors")
	if e != nil {
		return expert{}, e
	}
	get := func(name string, n int) []float32 {
		v := w[name]
		delete(w, name)
		if len(v) != n && e == nil {
			e = fmt.Errorf("bad dimensions for %s/%s", tag, name)
		}
		return v
	}
	m := expert{emb: get("emb.weight", 52*12), pos: get("pos", 52*12), norm: get("norm.weight", 12), shift: tag == "time_shift"}
	depth, ff := 2, 30
	if tag == "person3" || m.shift {
		depth, ff = 3, 12
	}
	for i := range depth {
		p := fmt.Sprintf("layers.%d.", i)
		m.layers = append(m.layers, layer{att: get(p+"att.weight", 12), ff: get(p+"ff.weight", 12), qkv: get(p+"qkv.weight", 432), proj: get(p+"proj.weight", 144), up: get(p+"up.weight", ff*12), down: get(p+"down.weight", ff*12)})
	}
	if len(w) > 0 {
		return expert{}, fmt.Errorf("unexpected tensors in %s", tag)
	}
	return m, e
}
func loadDiary() (*diary, error) {
	m := &diary{}
	b, e := os.ReadFile("ja/phrase/gate_41_person3.json")
	if e != nil {
		return nil, e
	}
	if e = json.Unmarshal(b, &m.gate); e != nil {
		return nil, e
	}
	for c, v := range m.gate {
		if len(v) != 4 {
			return nil, fmt.Errorf("expected 4 weights")
		}
		if c != "<pad>" && c != "<end>" {
			m.chars = append(m.chars, c)
		}
	}
	sort.Strings(m.chars)
	m.chars = append([]string{"<pad>", "<end>"}, m.chars...)
	if len(m.chars) != 52 || len(m.gate) != 52 {
		return nil, fmt.Errorf("bad vocabulary")
	}
	for i, k := range []string{"grammar", "person3", "time_shift", "lex"} {
		m.experts[i], e = loadExpert(k)
		if e != nil {
			return nil, e
		}
	}
	return m, nil
}
func dot(a, b []float32) float32 {
	var v float32
	for j, x := range a {
		v += x * b[j]
	}
	return v
}
func project(dst, w, x []float32) {
	for i := range dst {
		dst[i] = dot(x, w[i*len(x):])
	}
}
func normalize(x [12]float32, w []float32) [12]float32 {
	scale := float32(1 / math.Sqrt(float64(dot(x[:], x[:])/12+1e-5)))
	for i := range x {
		x[i] *= scale * w[i]
	}
	return x
}
func softmax(x []float32) {
	high := x[0]
	for _, a := range x {
		high = max(a, high)
	}
	var sum float32
	for i, a := range x {
		x[i] = float32(math.Exp(float64(a - high)))
		sum += x[i]
	}
	for i := range x {
		x[i] /= sum
	}
}
func (l *layer) step(x [12]float32, t int, shift bool) [12]float32 {
	var qkv [36]float32
	h := normalize(x, l.att)
	project(qkv[:], l.qkv, h[:])
	copy(l.keys[t][:], qkv[12:24])
	copy(l.values[t][:], qkv[24:])
	var ctx [12]float32
	for head := 0; head < 12; head += 4 {
		var scores [52]float32
		for j := 0; j <= t; j++ {
			k := j
			// The first head binds the current value to a key two characters earlier.
			if head == 0 && shift {
				k -= 2
			}
			if k >= 0 {
				scores[j] = dot(qkv[head:head+4], l.keys[k][head:]) * .5
			}
		}
		softmax(scores[:t+1])
		for j, a := range scores[:t+1] {
			for i := head; i < head+4; i++ {
				ctx[i] += a * l.values[j][i]
			}
		}
	}
	for i := range x {
		x[i] += dot(ctx[:], l.proj[i*12:])
	}
	h = normalize(x, l.ff)
	var buf [30]float32
	y := buf[:len(l.up)/12]
	project(y, l.up, h[:])
	for i, f := range y {
		y[i] = f * .5 * float32(1+math.Erf(float64(f)/math.Sqrt2))
	}
	for i := range x {
		x[i] += dot(y, l.down[i*len(y):])
	}
	return x
}
func (m *expert) step(id, t int) [52]float32 {
	var x [12]float32
	for i := range x {
		x[i] = m.emb[12*id+i] + m.pos[12*t+i]
	}
	for i := range m.layers {
		x = m.layers[i].step(x, t, m.shift)
	}
	var p [52]float32
	if t >= 39 {
		x = normalize(x, m.norm)
		project(p[:], m.emb, x[:])
		softmax(p[:])
	}
	return p
}
func (m *diary) generate(prompt string) (string, error) {
	r := []rune(norm.NFC.String(prompt))
	if len(r) != 40 {
		return "", fmt.Errorf("指定の40文字で入力してください")
	}
	var out strings.Builder
	id := 0
	for t := range 52 {
		if t < len(r) {
			j := sort.SearchStrings(m.chars[2:], string(r[t]))
			id = j + 2
			if id >= 52 || m.chars[id] != string(r[t]) {
				return "", fmt.Errorf("語彙にない文字 %q", r[t])
			}
		}
		var prob [52]float32
		for i, a := range m.gate[m.chars[id]] {
			p := m.experts[i].step(id, t)
			for j, v := range p {
				prob[j] += a * v
			}
		}
		if t < 39 {
			continue
		}
		id = 0
		for j, p := range prob {
			if p > prob[id] {
				id = j
			}
		}
		if id == 1 {
			return out.String(), nil
		}
		out.WriteString(m.chars[id])
	}
	return out.String() + "[未完]", nil
}
func phrase(prompt string) error {
	m, e := loadDiary()
	if e != nil {
		return e
	}
	if prompt != "--check" {
		s, e := m.generate(prompt)
		if e == nil {
			fmt.Println(s)
		}
		return e
	}
	f, e := os.Open("ja/phrase/generated_41.jsonl")
	if e != nil {
		return e
	}
	defer f.Close()
	scan := bufio.NewScanner(f)
	n, matched, correct := 0, 0, 0
	for scan.Scan() {
		var r struct{ Prompt, Answer, Time_shift string }
		if e = json.Unmarshal(scan.Bytes(), &r); e != nil {
			return e
		}
		s, e := m.generate(r.Prompt)
		if e != nil {
			return e
		}
		n++
		if s == r.Time_shift {
			matched++
		}
		if s == r.Answer {
			correct++
		}
	}
	if e = scan.Err(); e != nil {
		return e
	}
	fmt.Printf("Go vs MLX %d/%d, correct %d/%d\n", matched, n, correct, n)
	if n != 960 || n != matched || correct != 939 {
		return fmt.Errorf("generation mismatch")
	}
	return nil
}
