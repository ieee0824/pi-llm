//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func loopMaterials(t *testing.T, c pixelCodec) {
	t.Helper()
	mustWiki(os.MkdirAll(loopRoot, 0755))
	for _, group := range []struct {
		name string
		rows []railPair
	}{{"probes", loopProbes()}, {"train", fitExamples()}} {
		var buf strings.Builder
		for _, r := range group.rows {
			for i, p := range r.Prompt {
				for _, v := range p + r.End[i] {
					if _, ok := c.ids[v]; !ok {
						t.Fatalf("out of dictionary %q %s", v, p)
					}
				}
				if utf8.RuneCountInString(p)+128 > 256 {
					t.Fatal("length", r.id())
				}
			}
			b, e := json.Marshal(r)
			mustWiki(e)
			fmt.Fprintln(&buf, string(b))
		}
		h := fmt.Sprintf("%x", sha256.Sum256([]byte(buf.String())))
		if group.name == "train" && h != "8f291b402f5ead4aa25920bbec010183ce15b13986f721afeecf00d9a787af9a" {
			t.Fatal("training data changed")
		}
		fmt.Println(group.name, len(group.rows), h)
		mustWiki(os.WriteFile(loopRoot+group.name+".jsonl", []byte(buf.String()), 0644))
	}
}

func loopLoad(t *testing.T, a loopArm) (*model, pixelCodec) {
	t.Helper()
	m, c := railLoad(t)
	if a.seed > 0 {
		path := loopRoot + loopKey(a.trained, a.seed) + "-2048"
		if a.seed == 42 && a.trained == "" {
			path = fitRoot + "D-2048"
			b, e := os.ReadFile(path + ".safetensors")
			mustWiki(e)
			if fmt.Sprintf("%x", sha256.Sum256(b)) != "17feccf25cd9cab47c2f9dad39c3538ffb23e0fb034022c10ed43a47cd379c3e" {
				t.Fatal("D changed")
			}
		}
		w, cfg, e := loadPixel(path)
		mustWiki(e)
		if cfg.Loop != a.trained || cfg.Alphabet != c.Alphabet || w.shape != m.shape || cfg.Mode != c.Mode {
			t.Fatal("wrong checkpoint", path)
		}
		m = w
	}
	if m.count() != 996612 {
		t.Fatal("count", m.count())
	}
	c.Loop = a.eval
	return m, c
}

func loopDevice(t *testing.T) *metalDevice {
	d, e := newMetal(config{}, shape{})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(d.close)
	return d.(*metalDevice)
}

func TestRailLoopCheck(t *testing.T) {
	if os.Getenv("LOOP_CHECK") == "" {
		t.Skip("LOOP_CHECK=1")
	}
	t.Chdir("../..")
	a, c := railLoad(t)
	loopMaterials(t, c)
	b, _ := railLoad(t)
	g := loopDevice(t)
	// Switch plans at identical dimensions to exercise graph reuse.
	for _, s := range []string{"姉が妹に傘を手渡した。", "小さな声で言った。", "小さな声で言った"} {
		seq := c.encode(s)
		var first float64
		for _, l := range []pixelLoop{"", "W2", "M2", "W3", ""} {
			c.Loop = l
			a.clear()
			cpu := c.reference(a, seq)
			gpu, err := g.pixelBatch(b, c, [][]symbol{seq}, true)
			mustWiki(err)
			loss, grad, _ := compareMetal(t, a, b, cpu, gpu)
			if l == "" {
				if first != 0 && gpu.loss != first {
					t.Fatal("did not restore original plan")
				}
				first = gpu.loss
			} else if first == gpu.loss {
				t.Fatal("no change", l)
			}
			t.Log("mode", l, "len", len(seq)-1, "loss diff", loss, "relative gradient", grad)
		}
	}
	// Independent gradient audit for the 64x objective, with the same
	// causal mask and two columns used below.
	for _, l := range []pixelLoop{"", "M2", "W2"} {
		c.Loop = l
		p := fitExamples()[0]
		seq := [][]symbol{c.encode(p.Prompt[0] + p.End[0]), c.encode(p.Prompt[1] + p.End[1])}
		ans := [2]int{len(seq[0]) - 5, len(seq[1]) - 5}
		a.clear()
		var total metrics
		for i, col := range seq {
			var tr tape
			xs := make([]vec, len(col)-1)
			for j := range xs {
				xs[j] = c.input(a, &tr, col[j])
			}
			for range l.passes() {
				xs = a.cyclicPass(&tr, xs, 0, l)
			}
			for j, x := range xs {
				z := tr.linear(a.emb, tr.norm(a.final, x))
				loss, _ := crossEntropy(z, col[j+1][0])
				factor := 1
				if j+1 == ans[i] {
					factor = 64
					for k := range z.g {
						z.g[k] *= 64
					}
				}
				total.loss += loss * float64(factor)
				total.n += factor
			}
			tr.back()
		}
		gpu, e := fitWeighted(g, b, c, seq, ans, 64)
		mustWiki(e)
		loss, grad, _ := compareMetal(t, a, b, total, gpu)
		t.Log("weighted", l, "loss diff", loss, "relative gradient", grad)
	}
}

func loopOrder(books [][]symbol, seed int) ([][]symbol, []railPair) {
	base := blockEpoch(books, 42, 256)[:fitSteps]
	rows := fitExamples()
	if seed != 42 {
		// Keep a pair of consecutive updates together, including the book
		// itself and the cut point between synthetic and book text.
		rng := rand.New(rand.NewPCG(20261221, uint64(seed)))
		rng.Shuffle(len(rows), func(i, j int) {
			rows[i], rows[j] = rows[j], rows[i]
			for k := range 2 {
				a, b := 2*i+k, 2*j+k
				base[a], base[b] = base[b], base[a]
			}
		})
	}
	return base, rows
}

func TestRailLoopTrain(t *testing.T) {
	arms := selectedLoops(t, os.Getenv("LOOP_TRAIN"))
	t.Chdir("../..")
	_, c := railLoad(t)
	loopMaterials(t, c)
	books, _, _, hash := novelCorpus(t, c, true)
	fp := novelFingerprint(256, "cool", hash)
	g := loopDevice(t)
	for _, a := range arms {
		if a.seed == 0 || a.name != loopKey(a.trained, a.seed) {
			t.Fatal("not a training arm", a)
		}
		m, c := railLoad(t)
		c.Loop = a.trained
		opt := newOptimizer(m)
		checkNovelState(t, opt, nightRoot+"cool256/20480", fp, 135168)
		blocks, rows := loopOrder(books, a.seed)
		if m.count() != 996612 || len(blocks) != fitSteps || len(rows) != fitSteps/2 {
			t.Fatal(a)
		}
		fmt.Println("start", a.name, time.Now().Format(time.RFC3339), m.count())
		fitContinue(t, g, m, c, opt, "D", loopRoot+a.name, blocks, rows)
		if opt.step != 135168+fitSteps {
			t.Fatal("optimizer step", opt.step)
		}
		fmt.Println("complete", a.name, time.Now().Format(time.RFC3339), "arena MiB", math.Round(float64(g.size)*4/(1<<20)))
	}
}

func TestRailLoopEval(t *testing.T) {
	arms := selectedLoops(t, os.Getenv("LOOP_EVAL"))
	t.Chdir("../..")
	mustWiki(os.MkdirAll(loopRoot, 0755))
	_, c := railLoad(t)
	samples := longUnseen(c, 513)
	g := loopDevice(t)
	for _, a := range arms {
		start := time.Now()
		m, c := loopLoad(t, a)
		fmt.Println("evaluating", a.name, time.Now().Format(time.RFC3339))
		fitEvaluate(t, g, m, c, loopRoot, a.name, loopProbes(), samples)
		fmt.Println("evaluated", a.name, time.Since(start).Round(time.Second))
	}
}

// Post-hoc diagnostic: inspect the final query position before RMSNorm.
// Reading hidden states does not resample or change the trained model.
func TestRailLoopTrace(t *testing.T) {
	arms := selectedLoops(t, os.Getenv("LOOP_TRACE"))
	t.Chdir("../..")
	mustWiki(os.MkdirAll(loopRoot, 0755))
	for _, a := range arms {
		m, c := loopLoad(t, a)
		if c.Loop != "W2" && c.Loop != "W3" {
			t.Fatal(a)
		}
		var out strings.Builder
		fmt.Fprintln(&out, "arm,id,side,pass,input_rms,output_rms,delta_rms,cosine")
		var total [3][4]float64
		count := 0
		for _, r := range loopFresh() {
			if !loopMatches("fresh64")(r.Condition) || r.Scene > 2 {
				continue
			}
			for side, p := range r.Prompt {
				tr := &tape{eval: true}
				var xs []vec
				for _, z := range c.encode(p) {
					xs = append(xs, c.input(m, tr, z))
				}
				for pass := range c.Loop.passes() {
					u := xs[len(xs)-1].x
					xs = m.cyclic(tr, xs, 0)
					v := xs[len(xs)-1].x
					var u2, v2, d2, uv float64
					for j, f := range u {
						x, y := float64(f), float64(v[j])
						u2 += x * x
						v2 += y * y
						d2 += (x - y) * (x - y)
						uv += x * y
					}
					rms := func(x float64) float64 { return math.Sqrt(x / float64(m.d)) }
					stats := [4]float64{rms(u2), rms(v2), rms(d2), uv / math.Sqrt(u2*v2)}
					for j, z := range stats {
						if !finite(z) {
							t.Fatal(r.id())
						}
						total[pass][j] += z
					}
					fmt.Fprintf(&out, "%s,%s,%d,%d,%.9f,%.9f,%.9f,%.9f\n", a.name, r.id(), side, pass+1, stats[0], stats[1], stats[2], stats[3])
				}
				count++
			}
		}
		if count != 64 {
			t.Fatal(count)
		}
		for pass, row := range total[:c.Loop.passes()] {
			fmt.Printf("%s pass %d mean RMS %.5f -> %.5f delta %.5f cosine %.5f\n", a.name, pass+1, row[0]/64, row[1]/64, row[2]/64, row[3]/64)
		}
		mustWiki(os.WriteFile(loopRoot+a.name+"-trace.csv", []byte(out.String()), 0644))
	}
}

// Audit the published split without putting text from Aozora in the report.
// A short shared phrase is not itself evidence of a leaked answer.
func TestRailLoopBooks(t *testing.T) {
	if os.Getenv("LOOP_CHECK") == "" {
		t.Skip("LOOP_CHECK=1")
	}
	t.Chdir("../..")
	matches := map[[17]rune]int{}
	for _, p := range loopFresh() {
		for i, s := range p.Prompt {
			text := []rune(s + p.End[i])
			for j := 0; j+17 <= len(text); j++ {
				matches[[17]rune(text[j:j+17])] = 0
			}
		}
	}
	works, chars := 0, 0
	for _, set := range [][2]string{{originalRoot + "manifest.json", originalRoot + "books/"}, {moreRoot + "catalog.json", moreRoot}} {
		for _, b := range readLongManifest(set[0]) {
			if b.Split != "train" {
				continue
			}
			text := readLongText(set[1], b.ID)
			if set[1] != moreRoot {
				text = text[b.Start : b.Start+b.Used]
			}
			works++
			chars += len(text)
			for j := 0; j+17 <= len(text); j++ {
				k := [17]rune(text[j : j+17])
				if _, ok := matches[k]; ok {
					matches[k]++
				}
			}
		}
	}
	if works != 457 || chars != 12578913 {
		t.Fatal("corpus mismatch", works, chars)
	}
	count := 0
	for _, n := range matches {
		if n > 0 {
			count++
		}
	}
	t.Logf("%d works, %d characters, %d of %d fresh 17-character strings present", works, chars, count, len(matches))
}
