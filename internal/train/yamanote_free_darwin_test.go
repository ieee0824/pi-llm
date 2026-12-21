//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"os"
	"strconv"
	"strings"
	"testing"
)

// Use the actual ARM sampler compiled with the long-generation settings.
// All prompts are quote-free and the entire continuation fits the window.
func railGenerate(m *model, c pixelCodec, prompt string, seed uint32, n int) string {
	var s sampleState
	s.start(seed)
	d := decoder(m, c)
	var h vec
	seq := c.encode(prompt)
	if len(seq)+n > 256 || strings.ContainsAny(prompt, "「」") {
		panic("unexpected window or quote")
	}
	for _, z := range seq {
		h = d.push(z)
	}
	quote := '」'
	var result strings.Builder
	for i := range n {
		scores := (&tape{eval: true}).linear(m.emb, h).x[256:]
		scores[c.ids[quote]-256] = -1e20
		j := s.pick(scores, pixelSampling{temperature: 1, k: 20, penalty: 1}, true)
		r := c.letters[j]
		result.WriteRune(r)
		if r == '「' {
			quote = '「'
		} else if r == '」' {
			quote = '」'
		}
		if i+1 < n {
			h = d.push(symbol{256 + j, -1, -1, -1})
		}
	}
	return result.String()
}

func TestYamanoteFree(t *testing.T) {
	if os.Getenv("YAMANOTE") != "free" {
		t.Skip("YAMANOTE=free")
	}
	t.Chdir("../..")
	m, c := railLoad(t)
	var check sampleState
	check.start(42)
	probe := []float32{0, -2.99, -3}
	check.pick(probe, pixelSampling{temperature: 1, k: 20, penalty: 1}, false)
	if probe[1] <= 0 || probe[2] != 0 {
		t.Fatal("use CGO_CFLAGS='-O2 -g -DPIXEL_MIN_P=0.05f'")
	}
	if s := railGenerate(m, c, "雨の降る夜", 42, 24); s != "も見える。彼はある朝の午後に、今日はその後の旅が" {
		t.Fatalf("Pi smoke mismatch: %s", s)
	}
	var buf strings.Builder
	w := csv.NewWriter(&buf)
	mustWiki(w.Write([]string{"id", "side", "seed", "generated", "first"}))
	var counts [3]int
	for _, r := range railPairs() {
		if r.Condition != "gap64" || r.Form > 2 || r.Scene > 4 {
			continue
		}
		for i, p := range r.Prompt {
			for _, seed := range []uint32{42, 77} {
				s := railGenerate(m, c, p, seed, 32)
				first := 2
				for j, end := range r.End {
					if []rune(s)[0] == []rune(end)[0] {
						first = i ^ j
					}
				}
				counts[first]++
				mustWiki(w.Write([]string{r.id(), string("AB"[i]), strconv.Itoa(int(seed)), s, []string{"correct", "opposite", "other"}[first]}))
			}
		}
	}
	w.Flush()
	mustWiki(w.Error())
	t.Log("correct, opposite, other", counts)
	if counts[0]+counts[1]+counts[2] != 128 {
		t.Fatal(counts)
	}
	mustWiki(os.WriteFile(railRoot+"free.csv", []byte(buf.String()), 0644))
}
