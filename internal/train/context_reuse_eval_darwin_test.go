//go:build darwin && cgo && metal && pixelsampler

package train

import (
	"encoding/csv"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

var crArms = []string{"Base", "Plain", "Refresh", "Role", "Joint"}

type crAnswer struct {
	Exact, Name, Listed, First bool
	Bits, Alt                  float64
}
type crEval struct {
	Model, Weight, Split, Input string
	Results                     [][4]crAnswer
}

// Generate from a copy of the cached prompt. No candidates or length
// hint enter this branch. The other branch scores the exact names only.
func crFree(d *pixelDecoder, x []float32) string {
	w := namesFork(d)
	var out []rune
	for i := range 3 {
		id := namesTop(x[256:]) + 256
		out = append(out, d.c.letters[id-256])
		if id == d.c.ids['。'] || i == 2 {
			break
		}
		x = namesLogits(w, symbol{id, -1, -1, -1})
	}
	return string(out)
}
func crNLL(d *pixelDecoder, x []float32, word string) float64 {
	w := namesFork(d)
	z := d.c.encode(word)
	loss := 0.
	for i, v := range z {
		loss += namesLoss(x[256:], v[0]-256)
		if i+1 < len(z) {
			x = namesLogits(w, v)
		}
	}
	return loss
}

func crAnswerFor(x, y, out string, loss, alt float64) crAnswer {
	return crAnswer{out == x+namesStop, strings.HasPrefix(out, x), strings.HasPrefix(out, x) || strings.HasPrefix(out, y), strings.HasPrefix(out, string([]rune(x)[0])), loss, alt}
}
func crScore(m *model, c pixelCodec, h crGroup) ([4]crAnswer, [4]string) {
	var result [4]crAnswer
	var replies [4]string
	for i := 0; i < 4; i += 2 {
		prefix := strings.TrimSuffix(h.prompt(i), h.Ask[0])
		if !strings.HasPrefix(h.prompt(i+1), prefix) {
			panic("prefix")
		}
		src := decoder(m, c)
		for _, v := range c.encode(prefix) {
			src.push(v)
		}
		for j, q := range h.Ask {
			k := i + j
			d := namesFork(src)
			ids := c.encode(q)
			for _, v := range ids[:len(ids)-1] {
				d.push(v)
			}
			logits := namesLogits(d, ids[len(ids)-1])
			out := crFree(d, logits)
			x, y := h.answer(k), h.foil(k)
			result[k] = crAnswerFor(x, y, out, crNLL(d, logits, x), crNLL(d, logits, y))
			replies[k] = out
		}
	}
	return result, replies
}

func crModel(t *testing.T, arm string, seed int) (*model, pixelCodec, string) {
	if slices.Contains(ulArms, arm) {
		return ulLoad(t, arm, seed)
	}
	key := pgName(arm, seed)
	r := crReadRun(t, crRoot, key)
	m, c, err := loadPixel(crRoot + key)
	mustWiki(err)
	if m.count() != 999492 || m.query != queryValue || c.Loop != "W2" || c.Alphabet != pgCodec(t).Alphabet || r.Weight != pgHash(t, crRoot+key+".safetensors") {
		t.Fatal("weights", key)
	}
	return m, c, r.Weight
}

func crReadEval(t *testing.T, dir, name, split string) crEval {
	var v crEval
	pgJSON(dir+name+"-"+split+"-answers.json", &v)
	if v.Model != name || v.Split != split || len(v.Weight) != 64 || v.Input != crHash(crMaterial(split)) || len(v.Results) != 384 {
		t.Fatal("eval", name)
	}
	return v
}

func crAssess(t *testing.T, m *model, c pixelCodec, name, split, weight string) {
	groups := crMaterial(split)
	stem := crRoot + name + "-" + split
	if _, e := os.Stat(stem + "-answers.json"); e == nil {
		v := crReadEval(t, crRoot, name, split)
		if v.Weight != weight {
			t.Fatal("cache", name)
		}
		fmt.Println("checked", stem)
		return
	}
	start := time.Now()
	v := crEval{name, weight, split, crHash(groups), make([][4]crAnswer, len(groups))}
	local := make([][4]string, len(groups))
	pgParallel(len(groups), func(i int) { v.Results[i], local[i] = crScore(m, c, groups[i]) })
	var raw strings.Builder
	w := csv.NewWriter(&raw)
	mustWiki(w.Write([]string{"kind", "topic", "unit", "row", "prompt", "expected", "generated"}))
	exact, all := 0, 0
	for i, h := range groups {
		ok := 0
		for k, out := range local[i] {
			if i%32 == 0 {
				// The standard greedy generator does not share any prefix cache.
				actual := pgSelectors[0].generate(m, c, h.prompt(k), 1101, 3)
				if !strings.HasPrefix(actual, out) {
					t.Fatalf("greedy %d %s %s", i, actual, out)
				}
			}
			if h.Kind < "E" && v.Results[i][k].Exact {
				ok++
			}
			mustWiki(w.Write([]string{h.Kind, h.Topic, fmt.Sprint(i), fmt.Sprint(k), h.prompt(k), h.answer(k) + namesStop, out}))
		}
		exact += ok
		all += qBool(ok == 4)
	}
	w.Flush()
	mustWiki(w.Error())
	mustWiki(os.WriteFile(stem+"-local.csv", []byte(raw.String()), 0644))
	mustWiki(saveJSON(stem+"-answers.json", v))
	fmt.Printf("%s %s %s exact=%d/1024 all=%d/256 %.1fs\n", time.Now().Format(time.RFC3339), name, split, exact, all, time.Since(start).Seconds())
}
func TestContextReuseEval(t *testing.T) {
	key := os.Getenv("REUSE_EVAL")
	if key == "" {
		t.Skip("REUSE_EVAL=42,77,123")
	}
	t.Chdir("../..")
	crValidate(t, pgCodec(t))
	arms := append(slices.Clone(crArms), "Fixed")
	if subset := os.Getenv("REUSE_ARMS"); subset != "" {
		arms = strings.Split(subset, ",")
	}
	for _, seed := range ulSeed(key) {
		for _, a := range arms {
			if !slices.Contains(crArms, a) && a != "Fixed" {
				t.Fatal(a)
			}
			name := pgName(a, seed)
			m, c, digest := crModel(t, a, seed)
			ulEval(t, m, c, name, "reserve", digest)
			if a != "Fixed" {
				crAssess(t, m, c, name, "test", digest)
			}
		}
	}
}
