package train

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"unicode/utf8"
)

// PixelText returns only the continuation. In the character experiments the
// 256 byte IDs can encode an unknown prompt character, but they must never
// compete with full characters for the next output position.
func PixelText(path, prompt string, count int) (string, error) {
	if count < 1 || prompt == "" || !utf8.ValidString(prompt) {
		return "", fmt.Errorf("pixel --chars requires a positive count and a non-empty UTF-8 prompt")
	}
	m, c, err := loadPixel(path)
	if err != nil {
		return "", err
	}
	if c.Mode != "A" || len(c.letters) == 0 {
		return "", fmt.Errorf("pixel --chars requires Pixel A with a character alphabet")
	}
	return pixelChars(m, c, prompt, count)
}

func pixelChars(m *model, c pixelCodec, prompt string, count int) (string, error) {
	d := decoder(m, c)
	var h vec
	for _, v := range c.encode(prompt) {
		h = d.push(v)
	}
	t := &tape{eval: true}
	var out strings.Builder
	for i := range count {
		scores := t.linear(m.emb, h).x[256:]
		peak := slices.Max(scores)
		if math.IsNaN(float64(peak)) || math.IsInf(float64(peak), 0) {
			return "", fmt.Errorf("non-finite character score at step %d", i+1)
		}
		id := slices.Index(scores, peak)
		out.WriteRune(c.letters[id])
		if i+1 < count {
			h = d.push(symbol{id + 256, -1, -1, -1})
		}
	}
	return out.String(), nil
}
