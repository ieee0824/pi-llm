package train

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// The keys come from the prompt alone. Generated text goes into the
// decoder as usual but never into this additional memory.
type recallEntry struct {
	key    []float32
	letter int
}

const recallSlots = 31

func recallUnit(x []float32) []float32 {
	var sum float64
	for _, v := range x {
		sum += float64(v) * float64(v)
	}
	out := make([]float32, len(x))
	if sum > 0 {
		scale := 1 / math.Sqrt(sum)
		for j, v := range x {
			out[j] = float32(float64(v) * scale)
		}
	}
	return out
}

func recallStart(d *pixelDecoder, tokens []symbol) (vec, []recallEntry) {
	var h vec
	entries := make([]recallEntry, 0, recallSlots)
	for i, s := range tokens {
		if i > 0 && i >= len(tokens)-recallSlots && s[0] >= 256 {
			entries = append(entries, recallEntry{recallUnit(h.x), s[0] - 256})
		}
		h = d.push(s)
	}
	return h, entries
}

// Mix probabilities over dictionary characters only. Multiple matching
// positions contribute to the same character.
func recallDistribution(logits, state []float32, entries []recallEntry, weight, scale float64) ([]float64, error) {
	peak := float64(slices.Max(logits))
	if math.IsNaN(peak) || math.IsInf(peak, 0) {
		return nil, fmt.Errorf("non-finite character score")
	}
	if len(entries) == 0 {
		weight = 0
	}
	p := make([]float64, len(logits))
	var sum float64
	for j, v := range logits {
		p[j] = math.Exp(float64(v) - peak)
		sum += p[j]
	}
	for j := range p {
		p[j] = p[j] / sum * (1 - weight)
	}
	if weight == 0 {
		return p, nil
	}
	q := recallUnit(state)
	var scores [recallSlots]float64
	for i, e := range entries {
		for j, v := range q {
			scores[i] += float64(v) * float64(e.key[j])
		}
	}
	top := slices.Max(scores[:len(entries)])
	sum = 0
	for i := range entries {
		scores[i] = math.Exp(scale * (scores[i] - top))
		sum += scores[i]
	}
	for i, e := range entries {
		p[e.letter] += weight * (scores[i] / sum)
	}
	return p, nil
}

func recallBest(logits, state []float32, entries []recallEntry, weight, scale float64) (int, error) {
	if weight == 0 || len(entries) == 0 {
		peak := slices.Max(logits)
		if math.IsNaN(float64(peak)) || math.IsInf(float64(peak), 0) {
			return 0, fmt.Errorf("non-finite character score")
		}
		return slices.Index(logits, peak), nil
	}
	p, err := recallDistribution(logits, state, entries, weight, scale)
	if err != nil {
		return 0, err
	}
	id := slices.Index(p, slices.Max(p))
	if id < 0 {
		return 0, fmt.Errorf("invalid prompt memory probability")
	}
	return id, nil
}

// PixelRecallText uses up to 31 known prompt symbols, each paired with
// the state just before that symbol. A zero scale uses plain frequencies.
func PixelRecallText(path, prompt string, count int, weight, scale float64) (string, error) {
	return pixelRecall(path, prompt, count, weight, scale, false)
}

// PixelDampedText limits reuse of sequences from the continuation only.
// Setting weight to zero disables prompt recall but keeps dampening.
func PixelDampedText(path, prompt string, count int, weight, scale float64) (string, error) {
	return pixelRecall(path, prompt, count, weight, scale, true)
}

func pixelRecall(path, prompt string, count int, weight, scale float64, dampen bool) (string, error) {
	if !(weight >= 0 && weight <= 1 && scale >= 0) || math.IsInf(scale, 0) {
		return "", fmt.Errorf("--recall requires a weight in [0,1] and a finite non-negative scale")
	}
	if count < 1 || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("pixel --chars requires a positive count and a non-empty UTF-8 prompt")
	}
	m, c, err := loadPixel(path)
	if err != nil {
		return "", err
	}
	if c.Mode != "A" || len(c.letters) == 0 {
		return "", fmt.Errorf("--recall requires Pixel A with a character alphabet")
	}
	return produceRecall(m, c, prompt, count, weight, scale, dampen)
}

func recallText(m *model, c pixelCodec, prompt string, count int, weight, scale float64) (string, error) {
	return produceRecall(m, c, prompt, count, weight, scale, false)
}

func produceRecall(m *model, c pixelCodec, prompt string, count int, weight, scale float64, dampen bool) (string, error) {
	var history outputHistory
	d := decoder(m, c)
	h, entries := recallStart(d, c.encode(prompt))
	var out strings.Builder
	t := &tape{eval: true}
	for j := range count {
		logits := t.linear(m.emb, h).x[256:]
		var id int
		var e error
		if dampen {
			var p []float64
			p, e = recallDistribution(logits, h.x, entries, weight, scale)
			if e == nil {
				history.discount(p)
				id = slices.Index(p, slices.Max(p))
				if id < 0 {
					e = fmt.Errorf("invalid output probability")
				} else {
					history.push(id)
				}
			}
		} else {
			id, e = recallBest(logits, h.x, entries, weight, scale)
		}
		if e != nil {
			return "", fmt.Errorf("step %d: %w", j+1, e)
		}
		out.WriteRune(c.letters[id])
		if j+1 < count {
			h = d.push(symbol{256 + id, -1, -1, -1})
		}
	}
	return out.String(), nil
}

// Each earlier letter can extend a suffix of the *generated* text.
// Keep the strongest matching context per distinct next character.
// This is a finite discount, even if a name occurs many times.
type outputHistory struct {
	ids [256]int
	n   int
}

func (h *outputHistory) push(id int) {
	if h.n == len(h.ids) {
		copy(h.ids[:], h.ids[1:])
		h.n--
	}
	h.ids[h.n] = id
	h.n++
}
func (h *outputHistory) discount(p []float64) {
	if h.n < 4 {
		return
	}
	v := h.ids[:h.n]
	longest := make(map[int]int)
	for i := 3; i < len(v); i++ {
		n := 0
		for n < min(i, 6) && v[i-n-1] == v[len(v)-n-1] {
			n++
		}
		if n >= 3 && n > longest[v[i]] {
			longest[v[i]] = n
		}
	}
	if len(longest) == 0 {
		return
	}
	var total float64
	for i, l := range longest {
		p[i] = math.Ldexp(p[i], -(1 << (l - 3)))
	}
	for _, x := range p {
		total += x
	}
	for i := range p {
		p[i] /= total
	}
}
