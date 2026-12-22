package train

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ieee0824/pi-llm/internal/prepare"
)

const recallFormat = prepare.RecallFormat

type recallConfig prepare.RecallConfig

// PixelWeightedRecallText uses a learned mixture at every character.
// The memory is frozen once the prompt has been read.
func PixelWeightedRecallText(path, file, prompt string, count int) (string, error) {
	if count < 1 || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("pixel --chars requires a positive count and a non-empty UTF-8 prompt")
	}
	coefficients, err := prepare.ReadRecallWeights(path, file)
	w := recallWeights(coefficients)
	if err != nil {
		return "", err
	}
	m, c, err := loadPixel(path)
	if err != nil {
		return "", err
	}
	if c.Mode != "A" || c.Loop != "W2" || len(c.letters) == 0 {
		return "", fmt.Errorf("--recall-weights requires a Pixel A/W2 character model")
	}
	d := decoder(m, c)
	h, entries := recallStart(d, c.encode(prompt))
	t := &tape{eval: true}
	var out strings.Builder
	for i := range count {
		pair, err := newRecallPair(t.linear(m.emb, h).x[256:], h.x, entries)
		if err != nil {
			return "", fmt.Errorf("step %d: %w", i+1, err)
		}
		amount := w.amount(pair.x)
		id := pair.best(amount)
		if p := pair.probability(id, amount); !(p > 0 && p <= 1.00000001) {
			return "", fmt.Errorf("invalid character probability at step %d", i+1)
		}
		out.WriteRune(c.letters[id])
		if i+1 < count {
			h = d.push(symbol{256 + id, -1, -1, -1})
		}
	}
	return out.String(), nil
}
