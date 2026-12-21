package train

import (
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"unicode/utf8"
)

// An absent channel is -1. A zero byte is real data.
type symbol [4]int

var absent = symbol{-1, -1, -1, -1}

// Loop is an execution plan, never an additional set of weights. The
// empty plan preserves the original Pixel checkpoint and execution.
type pixelLoop string

func (l pixelLoop) passes() int {
	switch l {
	case "", "M2":
		return 1
	case "W2":
		return 2
	case "W3":
		return 3
	default:
		panic("invalid pixel loop")
	}
}

func (l pixelLoop) applications(block int) int {
	if l == "M2" && block == 2 {
		return 2
	}
	return 1
}

type pixelCodec struct {
	Loop      pixelLoop `json:",omitempty"`
	QueryLoRA queryLoRA `json:",omitempty"`
	FFNWidth  int       `json:",omitempty"`
	Mode      string
	Alphabet  string
	ids       map[rune]int
	letters   []rune
	widths    []int
}

func codec(mode, alphabet string) pixelCodec {
	c := pixelCodec{Mode: mode}
	switch mode {
	case "A":
		c.Alphabet = alphabet
		c.letters = []rune(alphabet)
		c.ids = map[rune]int{}
		for _, r := range alphabet {
			c.ids[r] = 256 + len(c.ids)
		}
		c.widths = []int{256 + len(c.ids)}
	case "B":
		c.widths = []int{256}
	case "C":
		c.widths = []int{256, 256, 256}
	case "D":
		c.widths = []int{179, 64, 64, 64}
	}
	return c
}

func (c pixelCodec) encode(s string) []symbol {
	var out []symbol
	if c.Mode == "C" {
		for len(s) > 0 {
			z := absent
			n := min(3, len(s))
			for j := range n {
				z[j] = int(s[j])
			}
			out = append(out, z)
			s = s[n:]
		}
		return out
	}
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		z := absent
		if id, ok := c.ids[r]; ok {
			z[0] = id
			out = append(out, z)
		} else if c.Mode == "D" {
			z[0] = int(s[0])
			if n > 1 {
				z[0] -= 0xc2 - 128
			}
			for j := 1; j < n; j++ {
				z[j] = int(s[j] & 63)
			}
			out = append(out, z)
		} else {
			for j := range n {
				z[0] = int(s[j])
				out = append(out, z)
			}
		}
		s = s[n:]
	}
	return out
}

func firstByte(id int) byte {
	if id < 128 {
		return byte(id)
	}
	return byte(id + 0xc2 - 128)
}

func utfWidth(id int) int {
	switch b := firstByte(id); {
	case b < 128:
		return 1
	case b < 0xe0:
		return 2
	case b < 0xf0:
		return 3
	default:
		return 4
	}
}

func secondRange(id int) (int, int) {
	switch firstByte(id) {
	case 0xe0:
		return 32, 64
	case 0xed:
		return 0, 32
	case 0xf0:
		return 16, 64
	case 0xf4:
		return 0, 16
	}
	return 0, 64
}

func (c pixelCodec) bytes(z symbol) []byte {
	if c.Mode == "A" && z[0] >= 256 {
		return []byte(string(c.letters[z[0]-256]))
	}
	var b []byte
	for j, id := range z {
		if id < 0 {
			break
		}
		if c.Mode == "D" {
			if j == 0 {
				b = append(b, firstByte(id))
			} else {
				b = append(b, byte(128+id))
			}
		} else {
			b = append(b, byte(id))
		}
	}
	return b
}

func channelName(prefix string, j int) string { return fmt.Sprintf("%s.%d", prefix, j) }

// Match the total parameter budget by changing only the FFN width.
func (c pixelCodec) model(seed, d, f int) *model {
	if f == 0 {
		probe := c.model(seed, d, 8)
		f = max(8, 8*int(math.Round(float64(1000000-probe.count())/float64(15*d*8)))+8)
	}
	s := shape{d, f, c.widths[0], 8, 5, "wm", 0}
	m := newModel(s, seed)
	if len(c.widths) == 1 {
		return m
	}
	delete(m.w, "embed.weight")
	delete(m.shapes, "embed.weight")
	m.emb = vec{}
	rng := rand.New(rand.NewPCG(uint64(seed), 73))
	add := func(name string, dims ...int) {
		n := 1
		for _, v := range dims {
			n *= v
		}
		a := alloc(n)
		if len(dims) > 1 {
			for j := range a.x {
				a.x[j] = float32(rng.NormFloat64() / math.Sqrt(float64(dims[1])))
			}
		}
		m.w[name] = a
		m.shapes[name] = dims
	}
	if c.Mode == "C" {
		add("rgb.weight", d, 3)
		add("rgb.bias", d)
	}
	for j, width := range c.widths {
		if c.Mode == "D" {
			add(channelName("input", j), width, d)
		}
		add(channelName("head", j), width, d)
		add(channelName("bias", j), width)
		if j+1 < len(c.widths) {
			add(channelName("cond", j), width, d)
		}
	}
	m.names = slices.Sorted(maps.Keys(m.w))
	return m
}

// Independent Go reference for CPU generation and gradient checks.
func (c pixelCodec) input(m *model, t *tape, z symbol) vec {
	if len(c.widths) == 1 {
		return m.emb.part(z[0]*m.d, m.d)
	}
	if c.Mode == "C" {
		rgb := alloc(3)
		for i := range 3 {
			rgb.x[i] = float32(max(0, z[i]))/127.5 - 1
		}
		return t.add(t.linear(m.w["rgb.weight"], rgb), m.w["rgb.bias"])
	}
	x := m.w["input.0"].part(z[0]*m.d, m.d)
	for i := 1; i < 4 && z[i] >= 0; i++ {
		x = t.add(x, m.w[channelName("input", i)].part(z[i]*m.d, m.d))
	}
	return x
}

func (c pixelCodec) logits(m *model, t *tape, h vec, z symbol, j int) vec {
	if len(c.widths) == 1 {
		return t.linear(m.emb, h)
	}
	for k := 0; k < j; k++ {
		h = t.add(h, m.w[channelName("cond", k)].part(z[k]*m.d, m.d))
	}
	y := t.add(t.linear(m.w[channelName("head", j)], h), m.w[channelName("bias", j)])
	if c.Mode == "D" && j == 1 {
		lo, hi := secondRange(z[0])
		for k := range y.x {
			if k < lo || k >= hi {
				y.x[k] = float32(math.Inf(-1))
			}
		}
	}
	return y
}

func (c pixelCodec) reference(m *model, seq []symbol) metrics {
	var t tape
	var r metrics
	inputs := make([]vec, len(seq)-1)
	for i := range inputs {
		inputs[i] = c.input(m, &t, seq[i])
	}
	for pass := range c.Loop.passes() {
		inputs = m.runCyclic(&t, inputs, 0, c.Loop, pass)
	}
	for i, v := range inputs {
		h := t.norm(m.final, v)
		z := seq[i+1]
		for j := range c.widths {
			if z[j] < 0 {
				break
			}
			loss, hit := crossEntropy(c.logits(m, &t, h, z, j), z[j])
			r.loss += loss
			r.n++
			if hit {
				r.hits++
			}
		}
	}
	t.back()
	return r
}
