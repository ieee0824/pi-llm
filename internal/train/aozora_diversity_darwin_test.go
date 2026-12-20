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

const diversityDir = "build/wiki/diversity/"

func diversitySetup(t *testing.T) (map[string]wikiCode, []string, []string, []string, []string) {
	if os.Getenv("AOZORA_MORE") == "" {
		t.Skip("AOZORA_MORE required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	mustWiki(os.MkdirAll(diversityDir, 0755))
	var test, extra []string
	alpha, train, dev, e := pixelWindowsExtra(&test, 6, 1024, &extra)
	mustWiki(e)
	codes := map[string]wikiCode{"A": wikiDict("A", alpha, nil), "g": wikiDict("g", "", wikiCounts(wikiDir+"freq.tsv", true))}
	for _, x := range reModels[:2] {
		for seed := 42; seed <= 44; seed++ {
			b, e := os.ReadFile(x.path(seed) + ".dict")
			mustWiki(e)
			if !slices.Equal(codes[x.mode].table, b) {
				t.Fatal("dictionary mismatch", x.name, seed)
			}
			if _, e := os.Stat(longKey(x, seed) + "-4096.safetensors"); e != nil {
				t.Fatal(e)
			}
		}
	}
	return codes, train, dev, test, extra
}

// Replay the old draws. Replace repeats only, without changing the RNG stream.
func diversityStream(seed int, train, extra []string) ([]string, int) {
	rng := rand.New(rand.NewPCG(uint64(seed), 15))
	seen := map[string]bool{}
	windows := make([]string, 4096*4)
	next := 0
	for i := range windows {
		s := train[rng.IntN(len(train))]
		if seen[s] {
			s = extra[next]
			next++
		}
		if seen[s] {
			panic("duplicate replacement")
		}
		windows[i] = s
		seen[s] = true
	}
	return windows, len(windows) - next
}
func TestDiversityFit(t *testing.T) {
	codes, train, valid, _, extra := diversitySetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		stream, kept := diversityStream(seed, train, extra)
		fmt.Printf("seed=%d kept=%d replaced=%d\n", seed, kept, len(stream)-kept)
		for j := range 2 {
			x := reModels[(j+seed)%2]
			c := codes[x.mode]
			key := fmt.Sprintf("%s%s-%d", diversityDir, x.name, seed)
			m := c.model(seed, x.d, x.f)
			opt := newOptimizer(m)
			g.graph = nil
			fp := sha256.Sum256([]byte(fmt.Sprint(x, seed, string(c.table), stream, valid, "diversity-v1")))
			if _, e := os.Stat(key + ".state"); e == nil {
				mustWiki(opt.state(key+".state", fp, true))
			}
			var loss float64
			bytes := 0
			start := time.Now()
			for step := opt.step; step < 4096; step++ {
				l, n, _ := wikiBatch(g, m, c, stream[step*4:step*4+4], true)
				loss += l
				bytes += n
				mustWiki(opt.update(n, step, .001*min(1, float64(step+1)/8), true))
				done := step + 1
				if done != 64 && done%256 != 0 {
					continue
				}
				elapsed := time.Since(start).Seconds()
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

func diversityKey(x reConfig, seed int, variant string) string {
	return fmt.Sprintf("%s%s-%s-%d", diversityDir, variant, x.name, seed)
}
func diversityPrefix(x reConfig, seed int, variant string) string {
	if variant == "repeat" {
		return longKey(x, seed)
	}
	return fmt.Sprintf("%s%s-%d", diversityDir, x.name, seed)
}

func TestDiversityScore(t *testing.T) {
	codes, _, valid, test, _ := diversitySetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for _, x := range reModels[:2] {
			for _, variant := range []string{"unique", "repeat"} {
				c := codes[x.mode]
				key := diversityKey(x, seed, variant)
				if _, e := os.Stat(key + ".csv"); e == nil {
					continue
				}
				prefix := diversityPrefix(x, seed, variant)
				if _, e := os.Stat(prefix + "-4096.safetensors"); os.IsNotExist(e) {
					continue
				}
				m := c.model(seed, x.d, x.f)
				for _, step := range longSteps {
					path := fmt.Sprintf("%s-%04d", prefix, step)
					mustWiki(m.load(path + ".safetensors"))
					if variant == "repeat" {
						continue
					}
					correct := 0
					for _, s := range valid {
						z := []rune(s)
						out, ok := c.continuation(m, string(z[:4]), 1)
						if ok && out[0] == z[4] {
							correct++
						}
					}
					mustWiki(os.WriteFile(path+".dev", []byte(fmt.Sprint(correct)), 0644))
				}
				fmt.Println(variant, key)
				scoreWikiCheckpoint(g, m, c, test, key, x, seed)
			}
		}
	}
}

func TestDiversityData(t *testing.T) {
	_, train, dev, test, extra := diversitySetup(t)
	if len(test) != 1024 || len(train) != 4096 || len(dev) != 128 {
		t.Fatal("split sizes")
	}
	var old []string
	_, baseline, original, e := pixelWindows(&old, 0, 1536)
	mustWiki(e)
	if !slices.Equal(baseline, train) || !slices.Equal(dev, original) {
		t.Fatal("baseline changed")
	}
	all := map[string]bool{}
	for _, group := range [][]string{train, dev, old, test, extra} {
		for _, s := range group {
			if all[s] || len([]rune(s)) != 17 {
				t.Fatal("duplicate or wrong length", s)
			}
			all[s] = true
		}
	}
	for seed := 42; seed <= 44; seed++ {
		stream, n := diversityStream(seed, train, extra)
		rng := rand.New(rand.NewPCG(uint64(seed), 15))
		used := map[string]bool{}
		before, after := map[rune]bool{}, map[rune]bool{}
		for _, w := range stream {
			s := train[rng.IntN(len(train))]
			if (s == w) == used[s] {
				t.Fatal("incorrect replacement", seed)
			}
			used[s] = true
			for _, r := range s[3:] {
				before[r] = true
			}
			for _, r := range w[3:] {
				after[r] = true
			}
		}
		if n != len(used) || len(stream) != 16384 {
			t.Fatal(n)
		}
		fmt.Printf("coverage,%d,%d,%d,%d,%d\n", seed, n, len(stream), len(before), len(after))
	}
}

func TestDiversityReport(t *testing.T) {
	_, _, _, test, _ := diversitySetup(t)
	read := func(name string) string { b, e := os.ReadFile(name); mustWiki(e); return strings.TrimSpace(string(b)) }
	var curves, results, examples, intervals strings.Builder
	fmt.Fprintln(&curves, "variant,mode,seed,step,train_bpb,dev_bpb,train_seconds,dev_correct_128")
	fmt.Fprintln(&results, "variant,mode,seed,params,dict_bytes,fp32_plus_dict_bytes,raw_bytes,target_symbols,bpb,correct_1024,invalid_first_1024,correct_384,invalid_sequences_32,repeats,trigrams")
	fmt.Fprintln(&examples, "variant\tmode\tseed\tprompt\tcontinuation\tvalid")
	fmt.Fprintln(&intervals, "condition,baseline,difference_pp,low_pp,high_pp")
	scores := map[string][]int{}
	steps := []int{64}
	for j := 256; j <= 4096; j += 256 {
		steps = append(steps, j)
	}
	for _, x := range reModels[:2] {
		for _, variant := range []string{"repeat", "unique"} {
			id := variant + "-" + x.name
			scores[id] = make([]int, len(test))
			for seed := 42; seed <= 44; seed++ {
				for _, step := range steps {
					prefix := fmt.Sprintf("%s-%04d", diversityPrefix(x, seed, variant), step)
					hits := ""
					if slices.Contains(longSteps, step) {
						hits = read(prefix + ".dev")
					}
					fmt.Fprintln(&curves, variant+","+read(prefix+".curve")+","+hits)
				}
				key := diversityKey(x, seed, variant)
				row := read(key + ".csv")
				if !strings.HasPrefix(row, fmt.Sprintf("%s,%d,", x.name, seed)) {
					t.Fatal(key, row)
				}
				fmt.Fprintln(&results, variant+","+row)
				sample := strings.Split(read(key+".samples"), "\n")
				if len(sample) != 35 {
					t.Fatal(key)
				}
				for _, s := range sample {
					fmt.Fprintln(&examples, variant+"\t"+s)
				}
				v, e := os.ReadFile(key + ".hits")
				mustWiki(e)
				if len(v) != len(test) {
					t.Fatal(key)
				}
				n := 0
				for j, h := range v {
					if h > 1 {
						t.Fatal(key)
					}
					scores[id][j] += int(h)
					n += int(h)
				}
				if strings.Split(row, ",")[8] != fmt.Sprint(n) {
					t.Fatal("count mismatch", key)
				}
			}
		}
	}
	diff := func(a, b []int) []int {
		v := make([]int, len(a))
		for i := range v {
			v[i] = a[i] - b[i]
		}
		return v
	}
	scores["gain-A"] = diff(scores["unique-A"], scores["repeat-A"])
	scores["gain-G"] = diff(scores["unique-G"], scores["repeat-G"])
	for _, pair := range [][2]string{{"unique-A", "repeat-A"}, {"unique-G", "repeat-G"}, {"unique-G", "unique-A"}, {"repeat-G", "repeat-A"}, {"gain-G", "gain-A"}} {
		vals := diff(scores[pair[0]], scores[pair[1]])
		rng := rand.New(rand.NewPCG(20261220, 16384))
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
		fmt.Fprintf(&intervals, "%s,%s,%.4f,%.4f,%.4f\n", pair[0], pair[1], float64(total)*scale, p[249], p[9749])
	}
	for name, data := range map[string]string{"curve.csv": curves.String(), "results.csv": results.String(), "samples.tsv": examples.String(), "intervals.csv": intervals.String()} {
		mustWiki(os.WriteFile(diversityDir+name, []byte(data), 0644))
	}
	fmt.Print(intervals.String())
}
