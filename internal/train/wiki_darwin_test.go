//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
)

const wikiDir = "build/wiki/"

func wikiKey(mode string, seed int) string {
	if mode == strings.ToLower(mode) {
		mode = "char-" + strings.ToUpper(mode)
	}
	return fmt.Sprintf("%s%s-%d", wikiDir, mode, seed)
}

func wikiSetup(t *testing.T) (map[string]wikiCode, []string, []string) {
	if os.Getenv("WIKI_RUN") == "" {
		t.Skip("WIKI_RUN required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	var test []string
	alpha, train, _, e := pixelSplitAfter(&test, true)
	mustWiki(e)
	codecs := map[string]wikiCode{}
	for _, modes := range []string{"ABEFG", "efg"} {
		counts := wikiCounts(wikiDir+"freq.tsv", modes == "efg")
		for _, r := range modes {
			mode := string(r)
			c := wikiDict(mode, alpha, counts)
			codecs[mode] = c
			for _, s := range train {
				if c.unpack(c.pack(s[:3]))+c.unpack(c.pack(s[3:])) != s {
					t.Fatal(mode, s)
				}
			}
		}
	}
	return codecs, train, test
}
func wikiBatch(g *metalDevice, m *model, c wikiCode, windows []string, train bool) (float64, int, int) {
	batch := make([][]symbol, len(windows))
	ctx := make([]int, len(batch))
	n, k := 0, 0
	for i, s := range windows {
		a, b := c.pack(s[:3]), c.pack(s[3:])
		batch[i] = append(a, b...)
		ctx[i] = len(a)
		n += len(s) - 3
		k += len(b)
	}
	res, e := g.pixelContext(m, c.pixelCodec, batch, ctx, train)
	mustWiki(e)
	if res.n != k {
		panic("mask mismatch")
	}
	return res.loss, n, k
}
func TestWikiFit(t *testing.T) {
	codecs, train, test := wikiSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	modes := "ABEFGefg"
	for seed := 42; seed <= 44; seed++ {
		for _, ch := range modes {
			mode := string(ch)
			c := codecs[mode]
			key := wikiKey(mode, seed)
			if _, err := os.Stat(key + ".csv"); err == nil {
				continue
			}
			m := c.model(seed, 96, 320)
			g.graph = nil
			opt := newOptimizer(m)
			rng := rand.New(rand.NewPCG(uint64(seed), 15))
			batch := make([]string, 4)
			start := time.Now()
			for step := range 512 {
				for i := range batch {
					batch[i] = train[rng.IntN(len(train))]
				}
				_, n, _ := wikiBatch(g, m, c, batch, true)
				mustWiki(opt.update(n, step, .001*min(1, float64(step+1)/8), true))
				if step%128 == 127 {
					fmt.Println(mode, seed, step+1, time.Since(start))
				}
			}
			seconds := time.Since(start).Seconds()
			loss := 0.
			bytes, k := 0, 0
			for i := 0; i < len(test); i += 4 {
				l, n, j := wikiBatch(g, m, c, test[i:i+4], false)
				loss += l
				bytes += n
				k += j
			}
			mustWiki(m.export(key + ".safetensors"))
			mustWiki(os.WriteFile(key+".dict", c.table, 0644))
			row := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%.8f,%.3f\n", mode, seed, m.count(), len(c.table), 4*m.count()+len(c.table), bytes, k, loss/math.Ln2/float64(bytes), seconds)
			fmt.Print(row)
			mustWiki(os.WriteFile(key+".csv", []byte(row), 0644))
		}
		modes = strings.Join([]string{modes[3:], modes[:3]}, "")
	}
}

// Compare the masked training loss and gradients with an independent
// full-sequence reference minus the causal prefix's contribution.
func TestWikiMask(t *testing.T) {
	d, err := newMetal(config{}, shape{})
	mustWiki(err)
	defer d.close()
	for _, mode := range []string{"A", "B", "E", "F", "G"} {
		c := wikiDict(mode, "猫", map[string]int{"猫": 4, "犬犬": 3})
		a, b := c.model(42, 16, 32), c.model(42, 16, 32)
		windows := []string{"空猫犬犬", "猫犬犬無", "雨猫a"}
		var total float64
		for _, s := range windows {
			prefix := c.pack(s[:3])
			total += c.reference(a, append(prefix, c.pack(s[3:])...)).loss
			if len(prefix) > 1 {
				neg := c.model(42, 16, 32)
				total -= c.reference(neg, prefix).loss
				for k, v := range a.w {
					for j := range v.g {
						v.g[j] -= neg.w[k].g[j]
					}
				}
			}
		}
		loss, _, _ := wikiBatch(d.(*metalDevice), b, c, windows, true)
		if math.Abs(total-loss) > 1e-4 {
			t.Fatal(mode, total, loss)
		}
		var delta, norm float64
		for k, v := range a.w {
			for j, x := range v.g {
				diff := float64(x - b.w[k].g[j])
				delta += diff * diff
				norm += float64(x) * float64(x)
			}
		}
		rel := math.Sqrt(delta / norm)
		t.Log(mode, rel)
		if !(rel < .001) {
			t.Fatal("gradient mismatch")
		}
	}
}
