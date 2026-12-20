//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const longDir = "build/wiki/long/"

func longSetup(t *testing.T) (map[string]wikiCode, []string, []string, []string) {
	if os.Getenv("WIKI_LONG") == "" {
		t.Skip("WIKI_LONG required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	mustWiki(os.MkdirAll(longDir, 0755))
	var test []string
	alpha, train, dev, e := pixelWindows(&test, 4, 512)
	mustWiki(e)
	codes := map[string]wikiCode{"A": wikiDict("A", alpha, nil), "g": wikiDict("g", "", wikiCounts(wikiDir+"freq.tsv", true))}
	for _, x := range reModels {
		for seed := 42; seed <= 44; seed++ {
			b, e := os.ReadFile(x.path(seed) + ".dict")
			mustWiki(e)
			if !slices.Equal(b, codes[x.mode].table) {
				t.Fatal("dictionary mismatch", x, seed)
			}
		}
	}
	return codes, train, dev, test
}
func longKey(x reConfig, seed int) string { return fmt.Sprintf("%s%s-%d", longDir, x.name, seed) }
func longBPB(g *metalDevice, m *model, c wikiCode, w []string) float64 {
	loss := 0.
	bytes := 0
	for i := 0; i < len(w); i += 4 {
		l, n, _ := wikiBatch(g, m, c, w[i:i+4], false)
		loss += l
		bytes += n
	}
	return loss / math.Ln2 / float64(bytes)
}
func TestWikiLongFit(t *testing.T) {
	codes, train, valid, _ := longSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for j := range 4 {
			x := reModels[(j+seed-42)%4]
			c := codes[x.mode]
			key := longKey(x, seed)
			m := c.model(seed, x.d, x.f)
			opt := newOptimizer(m)
			g.graph = nil
			fp := sha256.Sum256([]byte(fmt.Sprint(x, seed, string(c.table), train, valid, "wiki-long-4096-v1")))
			if _, e := os.Stat(key + ".state"); e == nil {
				mustWiki(opt.state(key+".state", fp, true))
			}
			rng := rand.New(rand.NewPCG(uint64(seed), 15))
			batch := make([]string, 4)
			for range 4 * opt.step {
				rng.IntN(len(train))
			}
			loss := 0.
			bytes := 0
			start := time.Now()
			for step := opt.step; step < 4096; step++ {
				for k := range batch {
					batch[k] = train[rng.IntN(len(train))]
				}
				l, n, _ := wikiBatch(g, m, c, batch, true)
				loss += l
				bytes += n
				mustWiki(opt.update(n, step, .001*min(1, float64(step+1)/8), true))
				done := step + 1
				if done != 64 && done%256 != 0 {
					continue
				}
				elapsed := time.Since(start).Seconds()
				if done == 512 {
					old := c.model(seed, x.d, x.f)
					mustWiki(old.load(x.path(seed) + ".safetensors"))
					var diff float64
					for k, v := range m.w {
						for i, a := range v.x {
							diff = max(diff, math.Abs(float64(a-old.w[k].x[i])))
						}
					}
					fmt.Println("replay", key, diff)
					if !(diff < .0001) {
						t.Fatal("replay mismatch", key, diff)
					}
				}
				val := longBPB(g, m, c, valid)
				row := fmt.Sprintf("%s,%d,%d,%.8f,%.8f,%.3f\n", x.name, seed, done, loss/math.Ln2/float64(bytes), val, elapsed)
				prefix := fmt.Sprintf("%s-%04d", key, done)
				mustWiki(os.WriteFile(prefix+".curve", []byte(row), 0644))
				mustWiki(m.export(prefix + ".safetensors"))
				mustWiki(opt.state(key+".state", fp, false))
				fmt.Print(row)
				loss = 0
				bytes = 0
				start = time.Now()
			}
		}
	}
}

var longSteps = []int{512, 1024, 2048, 3072, 4096}

func TestWikiLongScore(t *testing.T) {
	codes, _, valid, test := longSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for _, x := range reModels {
			c := codes[x.mode]
			for _, step := range longSteps {
				prefix := fmt.Sprintf("%s-%04d", longKey(x, seed), step)
				weights := prefix + ".safetensors"
				if _, e := os.Stat(weights); os.IsNotExist(e) {
					continue
				}
				_, err := os.Stat(prefix + ".dev")
				_, err2 := os.Stat(prefix + ".csv")
				needTest := (step == 512 || step == 4096) && os.IsNotExist(err2)
				if err == nil && !needTest {
					continue
				}
				m := c.model(seed, x.d, x.f)
				mustWiki(m.load(weights))
				if err != nil {
					hits := 0
					for _, s := range valid {
						z := []rune(s)
						out, ok := c.continuation(m, string(z[:4]), 1)
						if ok && out[0] == z[4] {
							hits++
						}
					}
					mustWiki(os.WriteFile(prefix+".dev", []byte(fmt.Sprint(hits)), 0644))
					fmt.Println("dev", prefix, hits)
				}
				if needTest {
					scoreWikiCheckpoint(g, m, c, test, prefix, x, seed)
				}
			}
		}
	}
}

func TestWikiLongReport(t *testing.T) {
	_, _, _, test := longSetup(t)
	read := func(name string) string { b, e := os.ReadFile(name); mustWiki(e); return strings.TrimSpace(string(b)) }
	var curves, results, examples, intervals strings.Builder
	fmt.Fprintln(&curves, "mode,seed,step,train_bpb,dev_bpb,train_seconds,dev_correct_128")
	fmt.Fprintln(&results, "step,mode,seed,params,dict_bytes,fp32_plus_dict_bytes,raw_bytes,target_symbols,bpb,correct_512,invalid_first_512,correct_384,invalid_sequences_32,repeats,trigrams")
	fmt.Fprintln(&examples, "step\tmode\tseed\tprompt\tcontinuation\tvalid")
	fmt.Fprintln(&intervals, "step,model,baseline,difference_pp,low_pp,high_pp")
	scores := map[string][]int{}
	steps := []int{64}
	for j := 256; j <= 4096; j += 256 {
		steps = append(steps, j)
	}
	for _, x := range reModels {
		for seed := 42; seed <= 44; seed++ {
			for _, step := range steps {
				prefix := fmt.Sprintf("%s-%04d", longKey(x, seed), step)
				hits := ""
				if slices.Contains(longSteps, step) {
					hits = read(prefix + ".dev")
				}
				fmt.Fprintln(&curves, read(prefix+".curve")+","+hits)
				if step != 512 && step != 4096 {
					continue
				}
				row := read(prefix + ".csv")
				if !strings.HasPrefix(row, fmt.Sprintf("%s,%d,", x.name, seed)) {
					t.Fatal(prefix, row)
				}
				fmt.Fprintf(&results, "%d,%s\n", step, row)
				sample := strings.Split(read(prefix+".samples"), "\n")
				if len(sample) != 35 {
					t.Fatal(prefix)
				}
				for _, s := range sample {
					fmt.Fprintf(&examples, "%d\t%s\n", step, s)
				}
				id := fmt.Sprintf("%s-%d", x.name, step)
				if scores[id] == nil {
					scores[id] = make([]int, len(test))
				}
				v, e := os.ReadFile(prefix + ".hits")
				mustWiki(e)
				if len(v) != len(test) {
					t.Fatal(prefix, len(v))
				}
				n := 0
				for j, h := range v {
					if h > 1 {
						t.Fatal(prefix)
					}
					scores[id][j] += int(h)
					n += int(h)
				}
				if strings.Split(row, ",")[8] != fmt.Sprint(n) {
					t.Fatal("count mismatch", prefix)
				}
			}
		}
	}
	diff := func(a, b []int) []int {
		out := make([]int, len(a))
		for i := range out {
			out[i] = a[i] - b[i]
		}
		return out
	}
	report := func(phase, name, base string, vals []int) {
		rng := rand.New(rand.NewPCG(20261220, 4096))
		p := make([]float64, 10000)
		scale := 100.0 / float64(len(vals)*3)
		total := 0
		for _, v := range vals {
			total += v
		}
		for k := range p {
			n := 0
			for range vals {
				n += vals[rng.IntN(len(vals))]
			}
			p[k] = float64(n) * scale
		}
		slices.Sort(p)
		fmt.Fprintf(&intervals, "%s,%s,%s,%.4f,%.4f,%.4f\n", phase, name, base, float64(total)*scale, p[249], p[9749])
	}
	for _, x := range reModels {
		name := x.name
		report("gain", name, "self", diff(scores[name+"-4096"], scores[name+"-512"]))
		for _, base := range []string{"A", "G"} {
			if name == base {
				continue
			}
			d := func(step string) []int { return diff(scores[name+"-"+step], scores[base+"-"+step]) }
			report("512", name, base, d("512"))
			report("4096", name, base, d("4096"))
			report("gain", name, base, diff(d("4096"), d("512")))
		}
	}
	for name, data := range map[string]string{"curve.csv": curves.String(), "results.csv": results.String(), "samples.tsv": examples.String(), "intervals.csv": intervals.String()} {
		mustWiki(os.WriteFile(longDir+name, []byte(data), 0644))
	}
	fmt.Print(intervals.String())
}
