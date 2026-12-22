package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// A separate frozen readout for Pixel A/W2. The gate uses the final
// normalized state. The pointer uses the first head of layer four on
// pass two, including the boundary position. Neither needs a name list.
const pixelCopyFormat = "pixel-w2-p2-l4-h0-v1"

type pixelGate struct {
	Format, Weight, Metadata string
	Coefficients             []float64
}

func (g pixelGate) check(path string) error {
	if g.Format != pixelCopyFormat || len(g.Coefficients) != 97 {
		return fmt.Errorf("invalid Pixel copy gate")
	}
	for _, v := range g.Coefficients {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("invalid gate coefficient")
		}
	}
	for _, p := range []struct{ suffix, want string }{{".json", g.Metadata}, {".safetensors", g.Weight}} {
		b, err := os.ReadFile(path + p.suffix)
		if err != nil {
			return err
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != p.want {
			return fmt.Errorf("copy gate does not match %s", path+p.suffix)
		}
	}
	return nil
}

func gateValue(coeff []float64, h []float32) float64 {
	x := coeff[len(h)]
	for i, v := range h {
		x += float64(v) * coeff[i]
	}
	return 1 / (1 + math.Exp(-x))
}

type pixelChoice struct {
	logits, attention []float32
	mixed             []float64 // indexed by the original token id
	gate, borrowed    float64
}

// Observes exactly the same second-pass prefix as the decoder.
// Replaying its first three layers is read-only. No future position,
// not even the character currently being read, is in the pointer cache.
func (d *pixelDecoder) copyAttention(t *tape, x vec) []float32 {
	m := d.m
	cache := d.cache[1][2+d.pos%2]
	for l := 0; l <= 3; l++ {
		q := t.rotate(m.projectQuery(t, x, l, 1), m.h, d.pos)
		past := cache[l%2]
		if l == 3 {
			p := make([]float32, len(past))
			scale := float32(1 / math.Sqrt(float64(m.h)))
			for j, z := range past {
				p[j] = scale * dot(q.x[:m.h], z.k.x[:m.h])
			}
			softmax(p)
			return p
		}
		x = m.layer(t, m.blocks[l], x, q, past)
	}
	panic("missing fourth layer")
}

// Keep the original normalization support. Whole-character generation
// omits the byte fallback. Teacher evaluation retains all the tokens.
// Tokens with multiple occurrences get the sum of their pointer weights.
func mixPixel(logits, attn []float32, history []symbol, gate float64, first int) pixelChoice {
	if len(attn) != len(history)+1 {
		panic("misaligned pointer history")
	}
	v := pixelChoice{logits: logits, attention: attn, gate: gate, mixed: make([]float64, len(logits))}
	for j, z := range history {
		if z[0] >= 256 {
			v.borrowed += float64(attn[j+1])
		}
	}
	// A float32 softmax can round its mass slightly above one. Normalize
	// in float64 before mixing so that the vocabulary never gets negative.
	total := v.borrowed + float64(attn[0])
	for j, z := range history {
		if z[0] < 256 {
			total += float64(attn[j+1])
		}
	}
	factor := gate / total
	v.borrowed = math.Min(gate, v.borrowed*factor)
	peak := float64(slices.Max(logits[first:]))
	sum := 0.
	for j := first; j < len(logits); j++ {
		x := math.Exp(float64(logits[j]) - peak)
		v.mixed[j] = x
		sum += x
	}
	mul := (1 - v.borrowed) / sum
	for j := first; j < len(logits); j++ {
		v.mixed[j] *= mul
	}
	for j, z := range history {
		if z[0] >= 256 {
			v.mixed[z[0]] += factor * float64(attn[j+1])
		}
	}
	return v
}

func (d *pixelDecoder) copyStep(z symbol, history []symbol, coeff []float64, first int) pixelChoice {
	t := &tape{eval: true}
	x := d.pass(t, d.c.input(d.m, t, z), 0)
	p := d.copyAttention(t, x)
	h := t.norm(d.m.final, d.pass(t, x, 1))
	d.pos++
	logits := d.c.logits(d.m, t, h, absent, 0).x
	return mixPixel(logits, p, history, gateValue(coeff, h.x), first)
}

func (v pixelChoice) best() int {
	p := slices.Max(v.mixed)
	if !(p > 0) || p > 1.00000001 {
		return -1
	}
	return slices.Index(v.mixed, p)
}

// PixelCopyText generates exactly count complete characters. The two
// hashes bind the learned gate both to its model and its alphabet.
func PixelCopyText(path, gateFile, prompt string, count int) (string, error) {
	if count < 1 || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("pixel --chars requires a positive count and a non-empty UTF-8 prompt")
	}
	b, err := os.ReadFile(gateFile)
	if err != nil {
		return "", err
	}
	var g pixelGate
	if err = json.Unmarshal(b, &g); err != nil {
		return "", err
	}
	if err = g.check(path); err != nil {
		return "", err
	}
	m, c, err := loadPixel(path)
	if err != nil {
		return "", err
	}
	if c.Mode != "A" || c.Loop != "W2" || m.d != 96 || m.shift != 0 || len(c.letters) == 0 {
		return "", fmt.Errorf("copy requires a Pixel A/W2 character model")
	}
	d := decoder(m, c)
	seq := c.encode(prompt)
	for _, s := range seq[:len(seq)-1] {
		d.push(s)
	}
	var out strings.Builder
	for i := range count {
		n := len(seq) - 1
		id := d.copyStep(seq[n], seq[:n], g.Coefficients, 256).best()
		if id < 256 {
			return "", fmt.Errorf("invalid copy distribution at step %d", i+1)
		}
		out.WriteRune(c.letters[id-256])
		seq = append(seq, symbol{id, -1, -1, -1})
	}
	return out.String(), nil
}
