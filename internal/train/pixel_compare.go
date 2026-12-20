package train

import (
	"fmt"
	"math/rand/v2"
	"unicode/utf8"
)

// Hits are in the original stream order. Count a character only when
// *all* of its conditional decisions are correct under the true prefix.
// This includes byte fallback in A and characters spanning RGB groups.
func characterHits(c pixelCodec, text string, hits []bool) (int, error) {
	correct := 0
	for _, r := range text {
		n := utf8.RuneLen(r)
		if _, known := c.ids[r]; known {
			n = 1
		}
		if n > len(hits) {
			return 0, fmt.Errorf("short prediction trace for %s", c.Mode)
		}
		hit := true
		for _, ok := range hits[:n] {
			hit = hit && ok
		}
		if hit {
			correct++
		}
		hits = hits[n:]
	}
	if len(hits) > 0 {
		return 0, fmt.Errorf("extra predictions for %s", c.Mode)
	}
	return correct, nil
}

// Exclude malformed bytes and incomplete tails from n-grams. Never join
// fragments across an invalid byte or a generation boundary.
func repeatedTriples(b []byte) (duplicates, total int) {
	seen := map[[3]rune]bool{}
	var last [3]rune
	valid := 0
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		b = b[n:]
		if r == utf8.RuneError && n == 1 {
			valid = 0
			continue
		}
		last = [3]rune{last[1], last[2], r}
		valid++
		if valid >= 3 {
			total++
			if seen[last] {
				duplicates++
			}
			seen[last] = true
		}
	}
	return
}

type pixelContinuation struct {
	Prompt                     string
	Text                       string
	Invalid, Incomplete        int
	Bytes, Duplicates, Triples int
}

func continuePixel(m *model, c pixelCodec, prompt string, index int, sample bool) pixelContinuation {
	var rng *rand.Rand
	if sample {
		rng = rand.New(rand.NewPCG(42, uint64(index)))
	}
	b, _ := decoder(m, c).generate(prompt, 36, rng)
	bad, tail := invalidBytes(b)
	dup, total := repeatedTriples(b)
	return pixelContinuation{prompt, string(b), bad, tail, len(b), dup, total}
}
