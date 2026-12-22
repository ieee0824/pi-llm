package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"unicode/utf8"
)

// The format fixes the six features, their order, the 31 prompt slots,
// a cosine scale of 12 and the half-sigmoid mapping to a mixture weight.
const recallFormat = "pixel-a-w2-recall31-v1"

type recallConfig struct {
	Format, Weight, Metadata string
	Coefficients             []*float64 // A JSON null must not silently become zero.
}

func readRecallWeights(path, file string) (recallWeights, error) {
	var w recallWeights
	data, err := os.ReadFile(file)
	if err != nil {
		return w, err
	}
	var cfg recallConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return w, fmt.Errorf("--recall-weights: %w", err)
	}
	if cfg.Format != recallFormat || len(cfg.Coefficients) != len(w) {
		return w, fmt.Errorf("invalid --recall-weights format or coefficient count")
	}
	for i, v := range cfg.Coefficients {
		if v == nil || math.IsNaN(*v) || math.IsInf(*v, 0) {
			return w, fmt.Errorf("invalid recall coefficient %d", i)
		}
		w[i] = *v
	}
	for _, f := range []struct{ suffix, hash string }{{".json", cfg.Metadata}, {".safetensors", cfg.Weight}} {
		raw, err := os.ReadFile(path + f.suffix)
		if err != nil {
			return w, err
		}
		if fmt.Sprintf("%x", sha256.Sum256(raw)) != f.hash {
			return w, fmt.Errorf("--recall-weights does not match %s", path+f.suffix)
		}
	}
	return w, nil
}

// PixelWeightedRecallText uses a learned mixture at every character.
// The memory is frozen once the prompt has been read.
func PixelWeightedRecallText(path, file, prompt string, count int) (string, error) {
	if count < 1 || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("pixel --chars requires a positive count and a non-empty UTF-8 prompt")
	}
	w, err := readRecallWeights(path, file)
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
