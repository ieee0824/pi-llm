//go:build nucdraft

// Train a proposal-only classifier for 1.5B. Run train.sh from this directory.
// No labels or input from the new speed measurements are used here.
package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"time"

	q "github.com/ieee0824/pi-llm/internal/qwen"
)

const (
	old    = "experiments/2026-12-27-nuc-coder-15/"
	width  = 1536
	in     = 2 * width
	hidden = 256
	out    = 1024
	mb     = 512
	pieces = 151665
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}
func read(name string) []byte { b, err := os.ReadFile(name); check(err); return b }

func questions() []string {
	var prefixes map[string]string
	check(json.Unmarshal(read(old+"prefixes.json"), &prefixes))
	var prompts []string
	for _, line := range strings.Split(strings.TrimSpace(string(read(old+"dev.jsonl"))), "\n") {
		var a struct{ Prompt string }
		check(json.Unmarshal([]byte(line), &a))
		prompts = append(prompts, a.Prompt)
	}
	if len(prompts) != 40 {
		panic("old development set")
	}
	for _, s := range teacherPrompts() {
		found := false
		for _, lang := range []string{"Python", "Go", "Rust", "JavaScript", "C"} {
			if strings.HasPrefix(s, lang+"で") || strings.Contains(s, " "+lang+" ") || strings.Contains(s, " "+lang+"?") {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		if len(prompts)%4 != 0 {
			s = prefixes["B"] + s
		}
		prompts = append(prompts, s)
		if len(prompts) == 320 {
			break
		}
	}
	unique := map[string]bool{}
	for _, p := range prompts {
		if p == "" || unique[p] {
			panic("duplicate training question")
		}
		unique[p] = true
	}
	if len(prompts) != 320 {
		panic(len(prompts))
	}
	return prompts
}

type corpus struct {
	x         []float32
	y, runner []int
}

// Teacher record: previous normalized head input, committed embedding,
// current greedy label and runner. No per-request KV is stored here.
func (c *corpus) collect(path string) {
	f, e := os.Open(path)
	check(e)
	defer f.Close()
	info, e := f.Stat()
	check(e)
	const size = 4 * (in + 2)
	n := int(info.Size()) / size
	if n == 0 || int64(n*size) != info.Size() || n > 320*111 {
		panic("record count")
	}
	c.x = make([]float32, n*in)
	for i := range n {
		var data [size]byte
		_, e := io.ReadFull(f, data[:])
		check(e)
		x := c.x[i*in:][:in]
		for j := range x {
			x[j] = math.Float32frombits(binary.LittleEndian.Uint32(data[4*j:]))
			if math.IsInf(float64(x[j]), 0) || math.IsNaN(float64(x[j])) {
				panic("nonfinite teacher")
			}
		}
		unit(x[:width])
		unit(x[width:])
		y := int(binary.LittleEndian.Uint32(data[in*4:]))
		z := int(binary.LittleEndian.Uint32(data[in*4+4:]))
		if y >= pieces || z >= pieces || y == z {
			panic("teacher id")
		}
		c.y = append(c.y, y)
		c.runner = append(c.runner, z)
	}
}

// ReLU classifier and Adam as in the Pi study. A rare class means abstain.
// The runner receives 10% of the label mass and cannot be committed by the draft.
func (c *corpus) fit() []byte {
	counts := make([]int, pieces)
	order := make([]int, len(c.y))
	for j, id := range c.y {
		counts[id]++
		order[j] = j
	}
	ids := make([]int, pieces)
	for i := range ids {
		ids[i] = i
	}
	slices.SortFunc(ids, func(a, b int) int {
		if n := cmp.Compare(counts[b], counts[a]); n != 0 {
			return n
		}
		return cmp.Compare(a, b)
	})
	labels := make([]int, pieces)
	for i, id := range ids {
		labels[id] = min(i, out-1)
	}
	ids[out-1] = -1
	rng := rand.New(rand.NewPCG(42, 15))
	w := initMat(rng, in, hidden)
	h := initMat(rng, hidden, out)
	vec := func(n int) []float32 { return make([]float32, n) }
	x, mid, y := vec(mb*in), vec(mb*hidden), vec(mb*out)
	xt, mt, yt := vec(len(x)), vec(len(mid)), vec(len(y))
	ht, dx, dh, dw := vec(len(h)), vec(len(mid)), vec(len(h)), vec(len(w))
	var aw, ah adamState
	const epochs = 16
	for epoch := range epochs {
		rng.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
		lr := float32(.0015 * (.6 + .4*math.Cos(float64(epoch)*math.Pi/epochs)))
		correct := 0
		for batch := range slices.Chunk(order, mb) {
			n := len(batch)
			for j, i := range batch {
				copy(x[j*in:], c.x[i*in:][:in])
			}
			product(x, w, mid, n, hidden, in)
			for i, v := range mid[:n*hidden] {
				mid[i] = max(0, v)
			}
			product(mid, h, y, n, out, hidden)
			for j, i := range batch {
				p := y[j*out:][:out]
				if ids[soft(p)] == c.y[i] {
					correct++
				}
				p[labels[c.y[i]]] -= .9
				p[labels[c.runner[i]]] -= .1
				for k := range p {
					p[k] /= float32(n)
				}
			}
			transData(h, ht, out, hidden)
			product(y, ht, dx, n, hidden, out)
			for j, v := range mid[:n*hidden] {
				if v <= 0 {
					dx[j] = 0
				}
			}
			transData(y, yt, n, out)
			transData(mid, mt, n, hidden)
			product(yt, mt, dh, out, hidden, n)
			transData(dx, mt, n, hidden)
			transData(x, xt, n, in)
			product(mt, xt, dw, hidden, in, n)
			aw.step(w, dw, lr)
			ah.step(h, dh, lr)
		}
		fmt.Printf("epoch=%d training_token_hits=%d/%d\n", epoch+1, correct, len(order))
	}
	buf := append(pack(w, in), pack(h, hidden)...)
	for _, id := range ids[:out] {
		buf = binary.LittleEndian.AppendUint32(buf, uint32(id))
	}
	return buf
}

// Standard QW41 C planes, not the Pi's striped inference layout.
func pack(w []float32, cols int) []byte {
	b := make([]byte, len(w)*5/8)
	for i := range len(w) / 32 {
		v := w[i*32:][:32]
		var peak float32
		for _, x := range v {
			if math.Abs(float64(x)) > math.Abs(float64(peak)) {
				peak = x
			}
		}
		scale := peak / (-8)
		if math.IsInf(float64(scale), 0) || math.IsNaN(float64(scale)) {
			panic("scale")
		}
		binary.LittleEndian.PutUint32(b[len(w)/2+i*4:], math.Float32bits(scale))
		row, col := i*32/cols, i*32%cols
		for j, x := range v {
			code := 0
			if scale != 0 {
				code = min(7, max(-8, int(math.Round(float64(x/scale)))))
			}
			p := row/16*cols*8 + (col+j)/8*64 + row%16*4 + j%4
			b[p] |= byte(8+code) << (j % 8 / 4 * 4)
		}
	}
	return b
}

func main() {
	path := os.Args[1] + "/"
	if os.Args[2] == "inputs" {
		prompts := questions()
		manifest, e := json.Marshal(prompts)
		check(e)
		check(os.WriteFile(path+"questions.json", manifest, 0644))
		fmt.Printf("training=%d prompts_sha256=%x limit=112 streams=32 pcg=42,15 epochs=16\n", len(prompts), sha256.Sum256(manifest))
		tok, e := q.OpenTokenizer("build/asm-comparison/qwen-1.5b")
		check(e)
		ids := [][]int{tok.Prompt("1+1は？ 数字だけで答えて。")}
		for _, p := range prompts {
			ids = append(ids, tok.Prompt(p))
		}
		manifest, e = json.Marshal(ids)
		check(e)
		check(os.WriteFile(path+"inputs.json", manifest, 0644))
		return
	}
	if os.Args[2] != "fit" {
		panic("inputs or fit")
	}
	start := time.Now()
	var c corpus
	c.collect(path + "teacher.bin")
	b := c.fit()
	check(os.WriteFile(path+"guide.bin", b, 0644))
	fmt.Printf("bytes=%d sha256=%x elapsed=%s\n", len(b), sha256.Sum256(b), time.Since(start).Round(time.Second))
}
