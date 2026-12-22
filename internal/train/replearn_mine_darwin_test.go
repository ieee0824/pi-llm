//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

const ulPrefix = 16
const ulLength = 48

type ulOutput struct {
	tokens []symbol
	text   []rune
	margin []float64
}

// Never supply any of the held-out continuation to the decoder.
func ulGenerate(m *model, c pixelCodec, prompt []symbol) ulOutput {
	if len(prompt) != ulPrefix {
		panic("opening")
	}
	d := decoder(m, c)
	o := ulOutput{slices.Clone(prompt), make([]rune, ulLength), make([]float64, ulLength)}
	for _, z := range prompt[:len(prompt)-1] {
		d.push(z)
	}
	for j := range o.text {
		logits := namesLogits(d, o.tokens[len(o.tokens)-1])[256:]
		top := namesTop(logits)
		next := float32(math.Inf(-1))
		for k, v := range logits {
			if k != top {
				next = max(next, v)
			}
		}
		o.margin[j] = float64(logits[top]) - float64(next)
		o.text[j] = c.letters[top]
		o.tokens = append(o.tokens, symbol{top + 256, -1, -1, -1})
	}
	return o
}

// Return zero-based completion indices. If three copies start at a comma,
// prefer a close decision inside that copy to blindly punishing punctuation.
func ulSites(o ulOutput) (int, int, int) {
	end, second, _, p := rnEvent(o.text)
	if end < 0 {
		return -1, -1, 0
	}
	if p == 1 {
		return end - 2, end - 1, p
	}
	pivot := second
	for i := second + 1; i < second+p; i++ {
		if o.margin[i] < o.margin[pivot] {
			pivot = i
		}
	}
	return pivot, pivot + p, p
}

type ulMined struct {
	Candidates         [2]int
	Used               [2]int
	Unique             int
	Penalties          int
	Completions, Order string
}

func ulMine(m *model, c pixelCodec, openings [][]symbol, seed, block int) ([][]ulNegative, ulMined) {
	if len(openings) != 256 {
		panic("prompt count")
	}
	var info ulMined
	generated := make([]ulOutput, len(openings))
	pgParallel(len(openings), func(i int) { generated[i] = ulGenerate(m, c, openings[i]) })
	h := sha256.New()
	var choices [2][]int
	examples := make([]ulNegative, len(generated))
	for i, o := range generated {
		a, b, p := ulSites(o)
		fmt.Fprintf(h, "%d,%s,%d,%d,%d\n", i, string(o.text), a, b, p)
		if p == 0 {
			continue
		}
		if o.text[a] != o.text[b] || b-a != p {
			panic("positions are not repeated")
		}
		examples[i] = ulMark(o.tokens, ulPrefix+a, ulPrefix+b)
		choices[i/128] = append(choices[i/128], i)
	}
	info.Completions = fmt.Sprintf("%x", h.Sum(nil))
	info.Candidates = [2]int{len(choices[0]), len(choices[1])}
	scheduled := make([][]ulNegative, 256)
	if len(choices[0])+len(choices[1]) == 0 {
		return scheduled, info
	}
	var indices [2][]int
	for k, list := range choices {
		if len(list) == 0 {
			list = choices[1-k]
		}
		rng := rand.New(rand.NewPCG(20261222, uint64(seed*100+block*2+k)))
		for len(indices[k]) < 256 {
			for _, i := range rng.Perm(len(list)) {
				indices[k] = append(indices[k], list[i])
			}
		}
	}
	seen := map[int]bool{}
	h.Reset()
	for j := range scheduled {
		for k := range 2 {
			id := indices[k][j]
			seen[id] = true
			fmt.Fprintf(h, "%d\n", id)
			scheduled[j] = append(scheduled[j], examples[id])
			info.Used[id/128]++
			info.Penalties += 2
		}
	}
	info.Unique = len(seen)
	info.Order = fmt.Sprintf("%x", h.Sum(nil))
	return scheduled, info
}

func TestRepLearnSites(t *testing.T) {
	for _, r := range []struct {
		v                    string
		weak, first, last, p int
	}{
		{"あいうえお", -1, -1, -1, 0}, {"。あああああ", -1, -1, -1, 0},
		{"。ああああああ", -1, 4, 5, 1}, {"猫は猫は猫は", -1, 2, 4, 2},
		{"猫は猫は猫は", 3, 3, 5, 2}, {"その時、その時、その時、", 6, 6, 10, 4},
		{"一日の後、その時、その時、その時、", 10, 10, 14, 4},
		{"猫は猫は猫は猫は猫は", 7, 2, 4, 2},
	} {
		o := ulOutput{text: []rune(r.v), margin: make([]float64, len([]rune(r.v)))}
		for i := range o.margin {
			o.margin[i] = 1
		}
		if r.weak >= 0 {
			o.margin[r.weak] = 0
		}
		a, b, p := ulSites(o)
		if a != r.first || b != r.last || p != r.p {
			t.Errorf("%s got (%d,%d,%d) want (%d,%d,%d)", r.v, a, b, p, r.first, r.last, r.p)
		}
	}
}
