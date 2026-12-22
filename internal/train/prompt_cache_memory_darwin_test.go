//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"math"
	"slices"
	"strings"
	"testing"
)

// Each entry holds the decoder output just before the stored character.
// The current query must never already have its target in the memory.
const ncCap = ncPrefix - 1

type ncKey [96]float32
type ncSlot struct {
	h  ncKey
	id int
}
type ncMemory [ncCap]ncSlot
type ncMix struct{ Lambda, Scale float64 }

var ncModes = []string{"Raw", "Count", "Key", "Slide", "Same", "Other"}
var ncLambdas = []float64{.01, .03, .06, .10, .20}
var ncScales = []float64{4, 12, 32, 64}

func ncUnit(x []float32) ncKey {
	var n float64
	if len(x) != 96 {
		panic("dimension")
	}
	for _, a := range x {
		n += float64(a) * float64(a)
	}
	if !(n > 0) || !finite(n) {
		panic("state norm")
	}
	inv := 1 / math.Sqrt(n)
	var z ncKey
	for j, a := range x {
		z[j] = float32(float64(a) * inv)
	}
	return z
}
func (mem *ncMemory) slide(h ncKey, id int) {
	copy(mem[:], mem[1:])
	mem[ncCap-1] = ncSlot{h, id}
}
func (mem *ncMemory) weights(h ncKey, scale float64) [ncCap]float64 {
	var scores [ncCap]float64
	var total float64
	for i, s := range mem {
		var dot float64
		if scale != 0 {
			for j, x := range s.h {
				dot += float64(x) * float64(h[j])
			}
		}
		// An upper bound of one is enough to stabilize the exponential.
		scores[i] = math.Exp(scale * (dot - 1))
		total += scores[i]
	}
	for i := range scores {
		scores[i] /= total
	}
	return scores
}
func (mem *ncMemory) share(h ncKey, scale float64, id int) float64 {
	var x float64
	for i, v := range mem.weights(h, scale) {
		if mem[i].id == id {
			x += v
		}
	}
	return x
}
func ncProbabilities(z []float32, start int) []float64 {
	peak := float64(slices.Max(z[start:]))
	p := make([]float64, len(z))
	var den float64
	for j := start; j < len(z); j++ {
		p[j] = math.Exp(float64(z[j]) - peak)
		den += p[j]
	}
	if !finite(den) || den <= 0 {
		panic("invalid logits")
	}
	for j := start; j < len(z); j++ {
		p[j] /= den
	}
	return p
}

// Do not mutate the raw probabilities. The best non-memory character
// can only be displaced by a character present in this memory.
func (mem *ncMemory) answer(h ncKey, cfg ncMix, p []float64, best, id int) (int, float64) {
	if cfg.Lambda == 0 {
		return best, p[id]
	}
	scores := mem.weights(h, cfg.Scale)
	var merged [ncCap]float64
	for i, s := range mem {
		merged[i] = scores[i]
		for j := 0; j < i; j++ {
			if mem[j].id == s.id {
				merged[i] += scores[j]
			}
		}
	}
	peak := p[best] * (1 - cfg.Lambda)
	gold := p[id] * (1 - cfg.Lambda)
	for i, s := range mem {
		val := p[s.id]*(1-cfg.Lambda) + merged[i]*cfg.Lambda
		if val > peak || val == peak && s.id < best {
			best, peak = s.id, val
		}
		if s.id == id {
			gold = val
		}
	}
	return best, gold
}
func ncQuery(d *pixelDecoder, z symbol) (ncKey, []float32) {
	h := d.push(z)
	return ncUnit(h.x), d.c.logits(d.m, &tape{eval: true}, h, absent, 0).x
}
func ncStart(m *model, c pixelCodec, opening []symbol) (*pixelDecoder, ncMemory) {
	if len(opening) != ncPrefix {
		panic("opening")
	}
	d := decoder(m, c)
	var mem ncMemory
	for i, z := range opening[:ncCap] {
		if opening[i+1][0] < 256 {
			panic("non-character")
		}
		mem[i] = ncSlot{ncUnit(d.push(z).x), opening[i+1][0]}
	}
	return d, mem
}
func ncContinue(m *model, c pixelCodec, opening []symbol, cfg ncMix, update bool) string {
	d, mem := ncStart(m, c, opening)
	last := opening[ncCap]
	var out strings.Builder
	for range ncGen {
		h, z := ncQuery(d, last)
		p := ncProbabilities(z, 256)
		best, _ := mem.answer(h, cfg, p, 256+namesTop(z[256:]), 0)
		if best < 256 {
			panic("byte output")
		}
		out.WriteRune(c.letters[best-256])
		if update {
			mem.slide(h, best)
		}
		last = symbol{best, -1, -1, -1}
	}
	return out.String()
}

func TestPromptCacheMemory(t *testing.T) {
	var mem ncMemory
	h := ncKey{1}
	for i := range mem {
		mem[i] = ncSlot{ncKey{0, 1}, 256 + (i % 7)}
	}
	mem[0].h = h
	if math.Abs(mem.share(h, 0, 256)-5.0/31) > 1e-12 || mem.share(h, 32, 256) < .999999 {
		t.Fatal("similarity")
	}
	p := make([]float64, 270)
	for i := 256; i < 270; i++ {
		p[i] = 1.0 / 14
	}
	for _, cfg := range []ncMix{{}, {.01, 0}, {.1, 4}, {.2, 64}} {
		// Independent dense check, including duplicates and equal probabilities.
		dense := make([]float64, len(p))
		for i, z := range p {
			dense[i] = z * (1 - cfg.Lambda)
		}
		for i, a := range mem.weights(h, cfg.Scale) {
			dense[mem[i].id] += a * cfg.Lambda
		}
		best := slices.Index(dense, slices.Max(dense))
		for i, z := range dense {
			pred, v := mem.answer(h, cfg, p, 256, i)
			if pred != best || math.Abs(v-z) > 1e-12 {
				t.Fatal("dense", i, v, z, pred, best)
			}
		}
	}
	ref := mem
	mem.slide(h, 265)
	if !slices.Equal(mem[:30], ref[1:]) || mem[30].id != 265 || ref[30].id == 265 {
		t.Fatal("sliding")
	}
	if !slices.Equal(ncProbabilities([]float32{4, 3, 3}, 1), []float64{0, .5, .5}) {
		t.Fatal("byte mass")
	}
}
