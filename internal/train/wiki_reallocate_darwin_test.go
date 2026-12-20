//go:build darwin && cgo && metal

package train

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const reDir = "build/wiki/reallocate/"

type reConfig struct {
	name, mode string
	d, f       int
}

var reModels = []reConfig{{"A", "A", 96, 320}, {"G", "g", 96, 320}, {"G-FFN", "g", 96, 593}, {"G-Wide", "g", 128, 394}}

func (x reConfig) path(seed int) string {
	if x.f == 320 {
		return wikiKey(x.mode, seed)
	}
	return fmt.Sprintf("%s%s-%d", reDir, x.name, seed)
}
func reSetup(t *testing.T) (map[string]wikiCode, []string, []string) {
	if os.Getenv("WIKI_REALLOC") == "" {
		t.Skip("WIKI_REALLOC required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	mustWiki(os.MkdirAll(reDir, 0755))
	var test []string
	alpha, train, _, err := pixelWindows(&test, 2, 512)
	mustWiki(err)
	codes := map[string]wikiCode{"A": wikiDict("A", alpha, nil), "g": wikiDict("g", "", wikiCounts(wikiDir+"freq.tsv", true))}
	for mode, c := range codes {
		for seed := 42; seed <= 44; seed++ {
			dict, e := os.ReadFile(wikiKey(mode, seed) + ".dict")
			mustWiki(e)
			if !slices.Equal(c.table, dict) {
				t.Fatal("wrong baseline dictionary", mode, seed)
			}
		}
		for _, s := range test {
			if c.unpack(c.pack(s)) != s {
				t.Fatal(mode, s)
			}
		}
	}
	return codes, train, test
}
func TestReallocateFit(t *testing.T) {
	codes, train, _ := reSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for j := range 2 {
			x := reModels[2+(seed+j)%2]
			c := codes[x.mode]
			key := x.path(seed)
			if _, e := os.Stat(key + ".safetensors"); e == nil {
				continue
			}
			m := c.model(seed, x.d, x.f)
			g.graph = nil
			fmt.Println(key, m.count())
			if m.count() > 996612 || m.count() < 995000 {
				t.Fatal("budget", m.count())
			}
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
					fmt.Println(key, step+1, time.Since(start))
				}
			}
			mustWiki(os.WriteFile(key+".dict", c.table, 0644))
			mustWiki(m.export(key + ".safetensors"))
		}
	}
}

func TestReallocateScore(t *testing.T) {
	codes, _, test := reSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for _, x := range reModels {
			key := fmt.Sprintf("%s%s-%d", reDir, x.name, seed)
			if _, e := os.Stat(key + ".csv"); e == nil {
				continue
			}
			weights := x.path(seed) + ".safetensors"
			if _, err := os.Stat(weights); os.IsNotExist(err) {
				continue
			}
			c := codes[x.mode]
			m := c.model(seed, x.d, x.f)
			mustWiki(m.load(weights))
			scoreWikiCheckpoint(g, m, c, test, key, x, seed)
		}
	}
}

// Use identical continuation, validity and repetition rules in both experiments.
func scoreWikiCheckpoint(g *metalDevice, m *model, c wikiCode, test []string, key string, x reConfig, seed int) {
	g.graph = nil
	var loss float64
	bytes, tokens := 0, 0
	for i := 0; i < len(test); i += 4 {
		l, n, k := wikiBatch(g, m, c, test[i:i+4], false)
		loss += l
		bytes += n
		tokens += k
	}
	var examples strings.Builder
	hits := make([]byte, len(test))
	correct, bad, matched, stopped, repeat, tri := 0, 0, 0, 0, 0, 0
	for i, s := range test {
		z := []rune(s)
		prompt := string(z[:4])
		limit := 1
		if i < 32 {
			limit = 12
		}
		out, valid := c.continuation(m, prompt, limit)
		if len(out) == 0 {
			bad++
		} else if out[0] == z[4] {
			hits[i] = 1
			correct++
		}
		if i < 32 {
			if !valid {
				stopped++
			}
			seen := map[string]bool{}
			for j, r := range out {
				if r == z[4+j] {
					matched++
				}
				if j >= 2 {
					w := string(out[j-2 : j+1])
					if seen[w] {
						repeat++
					}
					seen[w] = true
					tri++
				}
			}
			fmt.Fprintf(&examples, "%s\t%d\t%q\t%q\t%t\n", x.name, seed, prompt, string(out), valid)
		}
	}
	for _, prompt := range []string{"吾輩は猫である。", "雨の降る夜", "彼女は静かに"} {
		out, valid := c.continuation(m, prompt, 12)
		fmt.Fprintf(&examples, "%s\t%d\t%q\t%q\t%t\n", x.name, seed, prompt, string(out), valid)
	}
	row := fmt.Sprintf("%s,%d,%d,%d,%d,%d,%d,%.8f,%d,%d,%d,%d,%d,%d\n", x.name, seed, m.count(), len(c.table), 4*m.count()+len(c.table), bytes, tokens, loss/math.Ln2/float64(bytes), correct, bad, matched, stopped, repeat, tri)
	mustWiki(os.WriteFile(key+".hits", hits, 0644))
	mustWiki(os.WriteFile(key+".samples", []byte(examples.String()), 0644))
	mustWiki(os.WriteFile(key+".csv", []byte(row), 0644))
	fmt.Print(row)
}

func TestReallocateParity(t *testing.T) {
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	c := codec("B", "")
	for _, x := range reModels[2:] {
		a, b := c.model(42, x.d, x.f), c.model(42, x.d, x.f)
		batch := [][]symbol{c.encode("猫a\x00"), c.encode("ab"), c.encode("猫屋")}
		var ref metrics
		for _, s := range batch {
			v := c.reference(a, s)
			ref.loss += v.loss
			ref.n += v.n
		}
		got, e := dev.(*metalDevice).pixelBatch(b, c, batch, true)
		mustWiki(e)
		for _, m := range []*model{a, b} {
			mustWiki(newOptimizer(m).update(ref.n, 0, .000125, true))
		}
		loss, grad, weight := compareMetal(t, a, b, ref, got)
		t.Log(x.name, loss, grad, weight)
	}
}

// Resample whole windows with paired predictions across models and seeds.
// The interval is conditional on these three trained seeds and five works.
func TestReallocateSummary(t *testing.T) {
	if os.Getenv("WIKI_REALLOC") == "" {
		t.Skip("WIKI_REALLOC required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	var results, examples strings.Builder
	fmt.Fprintln(&results, "mode,seed,params,dict_bytes,fp32_plus_dict_bytes,raw_bytes,target_symbols,bpb,correct_512,invalid_first_512,correct_384,invalid_sequences_32,repeats,trigrams")
	fmt.Fprintln(&examples, "mode\tseed\tprompt\tcontinuation\tvalid")
	read := func(path string) []byte { b, e := os.ReadFile(path); mustWiki(e); return b }
	scores := map[string][]int{}
	for _, x := range reModels {
		sums := make([]int, 512)
		for seed := 42; seed <= 44; seed++ {
			key := fmt.Sprintf("%s%s-%d", reDir, x.name, seed)
			v := read(key + ".hits")
			if len(v) != len(sums) {
				t.Fatal(key)
			}
			for i, j := range v {
				if j > 1 {
					t.Fatal(key)
				}
				sums[i] += int(j)
			}
			results.Write(read(key + ".csv"))
			examples.Write(read(key + ".samples"))
		}
		scores[x.name] = sums
	}
	for _, x := range reModels[2:] {
		for _, baseline := range []string{"A", "G"} {
			rng := rand.New(rand.NewPCG(20261220, 512))
			ds := make([]float64, 10000)
			for j := range ds {
				n := 0
				for range 512 {
					i := rng.IntN(512)
					n += scores[x.name][i] - scores[baseline][i]
				}
				ds[j] = 100 * float64(n) / (512 * 3)
			}
			slices.Sort(ds)
			fmt.Printf("%s - %s [%.3f, %.3f] pp\n", x.name, baseline, ds[249], ds[9749])
		}
	}
	mustWiki(os.WriteFile(reDir+"results.csv", []byte(results.String()), 0644))
	mustWiki(os.WriteFile(reDir+"samples.tsv", []byte(examples.String()), 0644))
}
