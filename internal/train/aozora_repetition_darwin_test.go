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

const repDir = "build/wiki/repetition/"
const repTestSize = 512

var repModes = []string{"4k4", "8k2", "16k1", "16k4"}

func repSetup(t *testing.T) (map[string]wikiCode, []string, []string, []string, []string) {
	if os.Getenv("AOZORA_REP") == "" {
		t.Skip("AOZORA_REP required")
	}
	mustWiki(os.Chdir("../.."))
	t.Cleanup(func() { mustWiki(os.Chdir("internal/train")) })
	mustWiki(os.MkdirAll(repDir, 0755))
	var prior, extra, test []string
	alpha, train, dev, e := pixelWindowsFollowup(&prior, 6, 1024, &extra, &test, repTestSize)
	mustWiki(e)
	codes := map[string]wikiCode{"A": wikiDict("A", alpha, nil), "g": wikiDict("g", "", wikiCounts(wikiDir+"freq.tsv", true))}
	for _, x := range reModels[:2] {
		for seed := 42; seed <= 44; seed++ {
			b, e := os.ReadFile(x.path(seed) + ".dict")
			mustWiki(e)
			if !slices.Equal(codes[x.mode].table, b) {
				t.Fatal("dictionary mismatch", x.name, seed)
			}
		}
	}
	return codes, train, dev, test, extra
}
func repKey(x reConfig, seed int, mode string) string {
	return fmt.Sprintf("%s%s-%s-%d", repDir, mode, x.name, seed)
}
func repPrefix(x reConfig, seed int, mode string) string {
	switch mode {
	case "4k4":
		return longKey(x, seed)
	case "16k1":
		return diversityPrefix(x, seed, "unique")
	}
	return repKey(x, seed, mode)
}
func repStream(base []string, seed int, mode string) []string {
	size, epochs := 8192, 2
	if mode == "16k4" {
		size, epochs = 16384, 4
	}
	stream := make([]string, 0, size*epochs)
	for epoch := range epochs {
		part := slices.Clone(base[:size])
		if epoch != 0 {
			r := rand.New(rand.NewPCG(uint64(seed), uint64(200+epoch)))
			r.Shuffle(size, func(i, j int) { part[i], part[j] = part[j], part[i] })
		}
		stream = append(stream, part...)
	}
	return stream
}
func loadRepStart(t *testing.T, x reConfig, c wikiCode, seed int, base, valid []string, opt *optimizer) {
	key := repPrefix(x, seed, "16k1")
	fp := sha256.Sum256([]byte(fmt.Sprint(x, seed, string(c.table), base, valid, "diversity-v1")))
	mustWiki(opt.state(key+".state", fp, true))
	if opt.step != 4096 {
		t.Fatal("unexpected starting step", opt.step)
	}
	old := c.model(seed, x.d, x.f)
	mustWiki(old.load(key + "-4096.safetensors"))
	for k, v := range old.w {
		if !slices.Equal(v.x, opt.m.w[k].x) {
			t.Fatal(key, k)
		}
	}
	fmt.Println("verified", key, opt.step)
}
func TestRepetitionFit(t *testing.T) {
	codes, train, dev, _, extra := repSetup(t)
	device, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer device.close()
	g := device.(*metalDevice)
	for _, mode := range []string{"8k2", "16k4"} {
		for seed := 42; seed <= 44; seed++ {
			base, _ := diversityStream(seed, train, extra)
			stream := repStream(base, seed, mode)
			for j := range 2 {
				x := reModels[(seed+j)%2]
				key := repKey(x, seed, mode)
				c := codes[x.mode]
				m := c.model(seed, x.d, x.f)
				opt := newOptimizer(m)
				g.graph = nil
				fp := sha256.Sum256([]byte(fmt.Sprint(x, seed, string(c.table), stream, dev, mode, "repetition-v1")))
				if _, e := os.Stat(key + ".state"); e == nil {
					mustWiki(opt.state(key+".state", fp, true))
				} else if mode == "16k4" {
					loadRepStart(t, x, c, seed, base, dev, opt)
				}
				if mode == "8k2" && opt.step == 0 {
					// Its first 2,048 updates use exactly the same examples as 16k1.
					// Recreate the moments from scratch and check the common checkpoint.
					fmt.Println("training", key)
				}
				loss := 0.
				bytes := 0
				start := time.Now()
				for step := opt.step; step < len(stream)/4; step++ {
					l, n, _ := wikiBatch(g, m, c, stream[step*4:step*4+4], true)
					loss += l
					bytes += n
					mustWiki(opt.update(n, step, .001*min(1, float64(step+1)/8), true))
					done := step + 1
					if done != 64 && done%256 != 0 {
						continue
					}
					elapsed := time.Since(start).Seconds()
					if mode == "8k2" && done == 2048 {
						old := c.model(seed, x.d, x.f)
						mustWiki(old.load(repPrefix(x, seed, "16k1") + "-2048.safetensors"))
						for k, v := range old.w {
							if !slices.Equal(v.x, m.w[k].x) {
								t.Fatal("common prefix mismatch", key, k)
							}
						}
						fmt.Println("prefix verified", key)
					}
					val := longBPB(g, m, c, dev)
					row := fmt.Sprintf("%s,%d,%d,%.8f,%.8f,%.3f\n", x.name, seed, done, loss/math.Ln2/float64(bytes), val, elapsed)
					prefix := fmt.Sprintf("%s-%04d", key, done)
					mustWiki(os.WriteFile(prefix+".curve", []byte(row), 0644))
					if done%4096 == 0 {
						mustWiki(m.export(prefix + ".safetensors"))
					}
					mustWiki(opt.state(key+".state", fp, false))
					fmt.Print(mode, ",", row)
					loss = 0
					bytes = 0
					start = time.Now()
				}
			}
		}
	}
}

func TestRepetitionData(t *testing.T) {
	codes, train, dev, test, extra := repSetup(t)
	var previous []string
	_, _, _, e := pixelWindows(&previous, 0, 2560)
	mustWiki(e)
	seen := map[string]bool{}
	for _, set := range [][]string{train, dev, previous, extra, test} {
		for _, s := range set {
			if seen[s] || len([]rune(s)) != 17 {
				t.Fatal(s)
			}
			seen[s] = true
		}
	}
	for seed := 42; seed <= 44; seed++ {
		base, _ := diversityStream(seed, train, extra)
		for _, mode := range []string{"8k2", "16k4"} {
			seq := repStream(base, seed, mode)
			epochs := 2
			if mode == "16k4" {
				epochs = 4
			}
			size := len(seq) / epochs
			for epoch := range epochs {
				m := map[string]bool{}
				for _, s := range seq[epoch*size : (epoch+1)*size] {
					m[s] = true
				}
				for _, s := range base[:size] {
					if !m[s] {
						t.Fatal("missing example", seed, epoch)
					}
				}
			}
		}
		for _, x := range reModels[:2] {
			c := codes[x.mode]
			loadRepStart(t, x, c, seed, base, dev, newOptimizer(c.model(seed, x.d, x.f)))
		}
	}
	fmt.Println("new windows", len(test))
}

func TestRepetitionScore(t *testing.T) {
	codes, _, _, test, _ := repSetup(t)
	dev, e := newMetal(config{}, shape{})
	mustWiki(e)
	defer dev.close()
	g := dev.(*metalDevice)
	for seed := 42; seed <= 44; seed++ {
		for _, x := range reModels[:2] {
			for _, mode := range repModes {
				key := repKey(x, seed, mode)
				if _, e := os.Stat(key + ".csv"); e == nil {
					continue
				}
				step := 4096
				if mode == "16k4" {
					step = 16384
				}
				path := fmt.Sprintf("%s-%04d.safetensors", repPrefix(x, seed, mode), step)
				if _, e := os.Stat(path); os.IsNotExist(e) {
					continue
				}
				c := codes[x.mode]
				m := c.model(seed, x.d, x.f)
				mustWiki(m.load(path))
				g.graph = nil
				bpb := longBPB(g, m, c, test)
				var samples strings.Builder
				var counts []byte
				var hit, matched, rep, tri, stops, anyRep int
				distinct := map[string]bool{}
				for _, s := range test {
					z := []rune(s)
					prompt := string(z[:4])
					out, ok := c.continuation(m, prompt, 12)
					if !ok {
						stops++
					}
					distinct[string(out)] = true
					correct, dups, triples := 0, 0, 0
					seen := map[string]bool{}
					for j, r := range out {
						if r == z[j+4] {
							matched++
							if j == 0 {
								correct = 1
							}
						}
						if j >= 2 {
							w := string(out[j-2 : j+1])
							if seen[w] {
								dups++
							}
							triples++
							seen[w] = true
						}
					}
					if dups > 0 {
						anyRep++
					}
					hit += correct
					rep += dups
					tri += triples
					counts = append(counts, byte(correct), byte(dups), byte(triples))
					fmt.Fprintf(&samples, "%s\t%s\t%d\t%q\t%q\t%t\n", mode, x.name, seed, prompt, string(out), ok)
				}
				for _, s := range []string{"吾輩は猫である。", "雨の降る夜", "彼女は静かに"} {
					out, ok := c.continuation(m, s, 12)
					fmt.Fprintf(&samples, "%s\t%s\t%d\t%q\t%q\t%t\n", mode, x.name, seed, s, string(out), ok)
				}
				mustWiki(os.WriteFile(key+".samples", []byte(samples.String()), 0644))
				mustWiki(os.WriteFile(key+".pairs", counts, 0644))
				row := fmt.Sprintf("%s,%s,%d,%d,%d,%.8f,%d,%d,%d,%d,%d,%d,%d\n", mode, x.name, seed, step, len(test), bpb, hit, matched, rep, tri, stops, anyRep, len(distinct))
				mustWiki(os.WriteFile(key+".csv", []byte(row), 0644))
				fmt.Print(row)
			}
		}
	}
}

type repCount struct{ hit, repeated, total int }

func (r *repCount) add(x repCount) { r.hit += x.hit; r.repeated += x.repeated; r.total += x.total }
func (r repCount) rate(accuracy bool) float64 {
	if accuracy {
		return float64(r.hit) * 100 / (3 * repTestSize)
	}
	return float64(r.repeated) * 100 / float64(r.total)
}

// Keep both training seeds and model comparisons paired by prompt. For early
// decoding stops recompute the repetition denominator on each resample.
func repInterval(a, b []repCount, accuracy bool) (float64, float64, float64) {
	n := len(a)
	rng := rand.New(rand.NewPCG(20261220, 4))
	delta := func(pick bool) float64 {
		var x, y repCount
		for j := range n {
			if pick {
				j = rng.IntN(n)
			}
			x.add(a[j])
			y.add(b[j])
		}
		return x.rate(accuracy) - y.rate(accuracy)
	}
	v := make([]float64, 10000)
	for i := range v {
		v[i] = delta(true)
	}
	slices.Sort(v)
	return delta(false), v[249], v[9749]
}

func TestRepetitionReport(t *testing.T) {
	_, _, _, test, _ := repSetup(t)
	var res, curve, intervals, samples strings.Builder
	fmt.Fprintln(&res, "mode,model,seed,updates,prompts,bpb,correct_first,correct_all,repeated,trigrams,stops,repetitive_prompts,distinct_outputs")
	fmt.Fprintln(&curve, "mode,model,seed,step,train_bpb,dev_bpb,train_seconds")
	fmt.Fprintln(&intervals, "model,condition,reference,metric,difference_pp,low_pp,high_pp")
	fmt.Fprintln(&samples, "mode\tmodel\tseed\tprompt\tcontinuation\tvalid")
	read := func(path string) []byte { data, e := os.ReadFile(path); mustWiki(e); return data }
	for _, x := range reModels[:2] {
		pairs := map[string][]repCount{}
		for _, mode := range repModes {
			pairs[mode] = make([]repCount, len(test))
			for seed := 42; seed <= 44; seed++ {
				key := repKey(x, seed, mode)
				raw := read(key + ".pairs")
				if len(raw) != 3*len(test) {
					t.Fatal(key)
				}
				var whole repCount
				for i := range test {
					v := repCount{int(raw[3*i]), int(raw[3*i+1]), int(raw[3*i+2])}
					if v.hit > 1 || v.repeated > v.total || v.total > 10 {
						t.Fatal(key, i)
					}
					pairs[mode][i].add(v)
					whole.add(v)
				}
				row := string(read(key + ".csv"))
				cols := strings.Split(row, ",")
				if !strings.HasPrefix(row, fmt.Sprintf("%s,%s,%d,", mode, x.name, seed)) || cols[6] != fmt.Sprint(whole.hit) || cols[8] != fmt.Sprint(whole.repeated) || cols[9] != fmt.Sprint(whole.total) {
					t.Fatal(key)
				}
				res.WriteString(row)
				prompts := string(read(key + ".samples"))
				if strings.Count(prompts, "\n") != len(test)+3 {
					t.Fatal(key)
				}
				samples.WriteString(prompts)
				steps := 4096
				if mode == "16k4" {
					steps = 16384
				}
				for step := 0; step <= steps; step += 256 {
					index := max(step, 64)
					use := mode
					if mode == "16k4" && index <= 4096 {
						use = "16k1"
					}
					fn := fmt.Sprintf("%s-%04d.curve", repPrefix(x, seed, use), index)
					curve.WriteString(mode + "," + string(read(fn)))
				}
			}
		}
		for _, p := range [][2]string{{"16k4", "16k1"}, {"8k2", "16k1"}, {"8k2", "4k4"}, {"16k1", "4k4"}, {"16k4", "4k4"}, {"16k4", "8k2"}} {
			for _, metric := range []string{"accuracy", "repetition"} {
				d, lo, hi := repInterval(pairs[p[0]], pairs[p[1]], metric == "accuracy")
				fmt.Fprintf(&intervals, "%s,%s,%s,%s,%.4f,%.4f,%.4f\n", x.name, p[0], p[1], metric, d, lo, hi)
			}
		}
	}
	for name, s := range map[string]string{"results.csv": res.String(), "curve.csv": curve.String(), "intervals.csv": intervals.String(), "samples.tsv": samples.String()} {
		mustWiki(os.WriteFile(repDir+name, []byte(s), 0644))
	}
	fmt.Print(intervals.String())
}
