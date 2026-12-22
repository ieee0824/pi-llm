//go:build darwin && cgo && metal

package train

import (
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func qOriginal(t *testing.T) (*model, pixelCodec) {
	path := loopRoot + "W2-42-2048"
	data, e := os.ReadFile(path + ".safetensors")
	if e != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != "ef7efa9a183d83f9608cf0906eb423d14d227004d94f4c0b2c497b7cdfe6e77d" {
		t.Fatal("W2-42 changed", e)
	}
	m, c := loopLoad(t, loopArm{"W2-42", "W2", "W2", 42})
	if m.count() != 996612 || c.QueryLoRA != "" || m.d != 96 || m.f != 320 {
		t.Fatal("not original W2")
	}
	return m, c
}
func qAdapt(t *testing.T, plan string, seed int) (*model, pixelCodec, *model) {
	m, c := qOriginal(t)
	var delta *model
	switch plan {
	case "Base":
		return m, c, nil
	case "FFN":
		m, delta = growRailFFN(m, 2, seed)
		c.FFNWidth = m.f
	default:
		c.QueryLoRA = qMode(plan)
		delta = m.attachQuery(c.QueryLoRA, seed)
	}
	if m.count() != 999492 || delta.count() != 2880 {
		t.Fatal(plan, m.count(), delta.count())
	}
	return m, c, delta
}
func qMode(plan string) queryLoRA {
	switch plan {
	case "Base", "FFN":
		return ""
	case "Small", "Second":
		return querySecond
	case "Both":
		return queryBoth
	case "QV", "QVSmall", "QVWide", "Varied":
		return queryValue
	case "QVBoth":
		return queryValueBoth
	default:
		panic("unknown plan: " + plan)
	}
}
func qKey(s string) (string, int) {
	if s == "Base" {
		return s, 0
	}
	k, seed, _ := strings.Cut(s, "-")
	n, err := strconv.Atoi(seed)
	if err != nil || !slices.Contains(qSeeds, n) {
		panic("invalid arm " + s)
	}
	return k, n
}

// Context is the number of prompt tokens. The last symbol supplies a loss
// label and is never fed to the model. The shorter cues get right padding.
func qBatch(c pixelCodec, groups []qGroup) ([][]symbol, []int) {
	var batch [][]symbol
	var ctx []int
	for _, r := range groups {
		for j := range 4 {
			p := c.encode(r.prompt(j))
			ctx = append(ctx, len(p))
			batch = append(batch, append(p, qSingle(c, r.answer(j))))
		}
	}
	return batch, ctx
}

func qLogits(g *metalDevice, row int) []float32 {
	op := g.forward[g.inferenceEnd-1]
	if int(op.args[0]) != g.labels || int(op.args[5]) != g.v {
		panic("wrong scores")
	}
	i := int(op.args[1]) + row*g.v
	return g.mem[i : i+g.v]
}

func qRefGrad(m *model, c pixelCodec, seq [][]symbol) metrics {
	m.clear()
	var met metrics
	for _, s := range seq {
		var tr tape
		x := make([]vec, len(s)-1)
		for j := range x {
			x[j] = c.input(m, &tr, s[j])
		}
		for pass := range 2 {
			x = m.runCyclic(&tr, x, 0, c.Loop, pass)
		}
		z := tr.linear(m.emb, tr.norm(m.final, x[len(x)-1]))
		loss, hit := crossEntropy(z, s[len(s)-1][0])
		met.loss += loss
		met.n++
		if hit {
			met.hits++
		}
		tr.back()
	}
	return met
}

func TestQLoRACheck(t *testing.T) {
	if os.Getenv("QL_CHECK") != "1" {
		t.Skip("QL_CHECK=1")
	}
	t.Chdir("../..")
	base, c := qOriginal(t)
	qVerifyMaterial(t, c)
	gpu := loopDevice(t)
	prompt := qData("dev")[0].prompt(0)
	first := qPass(base, c, prompt)
	for _, plan := range []string{"Second", "Both", "QV", "QVBoth", "QVWide", "Second", "FFN"} {
		m, c, delta := qAdapt(t, plan, 42)
		a, _, ad := qAdapt(t, plan, 42)
		if err, _ := growthDiff(c, base, m, prompt); err != 0 {
			t.Fatal(plan, "changed at initialization", err)
		}
		batch, ctx := qBatch(c, qData("train")[:qBatchGroups(plan)])
		opt, check := newOptimizer(delta), newOptimizer(ad)
		for step := range 2 {
			x := qRefGrad(a, c, batch)
			y, e := gpu.pixelContext(m, c, batch, ctx, true)
			mustWiki(e)
			if y.n != len(batch) || y.hits != x.hits {
				t.Fatal(plan, x, y)
			}
			loss, grad, _ := compareMetal(t, ad, delta, x, y)
			t.Log(plan, step, "loss", loss, "adapter gradient", grad)
			if grad > 0.0003 {
				t.Fatal(plan, grad)
			}
			var scores float64
			for j, s := range batch {
				d := decoder(m, c)
				var h vec
				for _, v := range s[:len(s)-1] {
					h = d.push(v)
				}
				tr := &tape{eval: true}
				z := tr.linear(m.emb, h)
				logit := qLogits(gpu, j*gpu.length+ctx[j]-1)
				for k, l := range z.x {
					scores = max(scores, math.Abs(float64(l-logit[k])))
				}
			}
			if !(scores < .001) {
				t.Fatal("incremental mismatch", plan, scores)
			}
			if step == 0 {
				mustWiki(opt.update(len(batch), 0, .004, true))
				mustWiki(check.update(len(batch), 0, .004, true))
				// Use precisely the same FP32 starting point for the next comparison.
				for _, k := range ad.names {
					copy(ad.w[k].x, delta.w[k].x)
				}
			}
		}
		growthFrozen(t, base, m)
		after := qPass(m, c, prompt)
		one, two := qDiff(first[1], after[1]), qDiff(first[2], after[2])
		t.Log(plan, "per-pass change", one, two)
		if (one == 0) != (plan == "Second" || plan == "QV" || plan == "QVWide") || !(two > 0) {
			t.Fatal("pass error", plan)
		}
		qSave(t, t.TempDir()+"/probe", m, c)
	}
}

func qSave(t *testing.T, path string, m *model, c pixelCodec) {
	t.Helper()
	mustWiki(m.export(path + ".safetensors"))
	mustWiki(saveJSON(path+".json", c))
	loaded, meta, err := loadPixel(path)
	if err != nil || meta.Loop != c.Loop || meta.QueryLoRA != c.QueryLoRA || meta.Alphabet != c.Alphabet || meta.FFNWidth != c.FFNWidth || loaded.count() != m.count() {
		t.Fatal("restore", path, err)
	}
	for _, k := range m.names {
		if !slices.Equal(loaded.w[k].x, m.w[k].x) {
			t.Fatal("tensor changed", k)
		}
	}
}

type qProgress struct {
	step, n, hits int
	loss          float64
}

func (p *qProgress) add(m metrics) { p.n += m.n; p.hits += m.hits; p.loss += m.loss }

func qDev(t *testing.T, g *metalDevice, m *model, c pixelCodec) (float64, int, int) {
	var a qProgress
	var all int
	for groups := range slices.Chunk(qData("dev"), 4) {
		batch, ctx := qBatch(c, groups)
		met, e := g.pixelContext(m, c, batch, ctx, false)
		mustWiki(e)
		a.add(met)
		for k := range groups {
			n := 0
			for j := range 4 {
				i := 4*k + j
				n += int(g.mem[g.hits+i*g.length+ctx[i]-1])
			}
			if n == 4 {
				all++
			}
		}
	}
	if a.n != 320 {
		t.Fatal(a.n)
	}
	return a.loss / 320 / math.Ln2, a.hits, all
}

func TestQLoRATrain(t *testing.T) {
	list := os.Getenv("QL_TRAIN")
	if list == "" {
		t.Skip("QL_TRAIN=arm-seed,...")
	}
	t.Chdir("../..")
	mustWiki(os.MkdirAll(qRoot, 0755))
	base, _ := qOriginal(t)
	g := loopDevice(t)
	for _, key := range strings.Split(list, ",") {
		plan, seed := qKey(key)
		if plan == "Base" {
			t.Fatal("untrained baseline")
		}
		m, c, delta := qAdapt(t, plan, seed)
		opt := newOptimizer(delta)
		start := time.Now()
		fmt.Println("start", key, start.Format(time.RFC3339), m.count(), delta.count())
		var csv strings.Builder
		fmt.Fprintln(&csv, "arm,step,questions,train_bits,train_correct,dev_bits,dev_correct,dev_all_four,elapsed_s")
		var p qProgress
		size := qBatchGroups(plan)
		stream := qStream(plan == "Small" || plan == "QVSmall", seed, size)
		if plan == "Varied" {
			stream = qPatternStream(seed)
		}
		for i := range qSteps {
			step := i + 1
			batch, ctx := qBatch(c, stream[i*size:step*size])
			met, e := g.pixelContext(m, c, batch, ctx, true)
			mustWiki(e)
			if met.n != 4*size {
				t.Fatal(key, i, met.n)
			}
			lr := .0004 + .0018*(1+math.Cos(math.Pi*float64(step-64)/(qSteps-64)))
			if step <= 64 {
				lr = .004 * float64(step) / 64
			}
			mustWiki(opt.update(met.n, i, lr, true))
			p.add(met)
			if step%100 == 0 || step == 10 {
				dev := ",,"
				if step == 400 || step == 800 || step == 1600 || step == qSteps {
					loss, n, all := qDev(t, g, m, c)
					dev = fmt.Sprintf("%.7f,%d,%d", loss, n, all)
					growthFrozen(t, base, m)
					qSave(t, fmt.Sprintf("%s%s-%04d", qRoot, key, step), m, c)
				}
				line := fmt.Sprintf("%s,%d,%d,%.7f,%d,%s,%.2f", key, step, p.n, p.loss/math.Ln2/float64(p.n), p.hits, dev, time.Since(start).Seconds())
				fmt.Println(line)
				fmt.Fprintln(&csv, line)
				mustWiki(os.WriteFile(qRoot+key+".csv", []byte(csv.String()), 0644))
				p = qProgress{}
			}
		}
		if opt.step != qSteps {
			t.Fatal("update count")
		}
		fmt.Println("complete", key, time.Now().Format(time.RFC3339))
	}
}

// Check the complete first clause. All longer prompts begin with one.
func TestQLoRABooks(t *testing.T) {
	if os.Getenv("QL_CHECK") != "1" {
		t.Skip("QL_CHECK=1")
	}
	t.Chdir("../..")
	clauses := map[string]bool{}
	lengths := map[int]bool{}
	for _, set := range []string{"train", "dev", "main", "item", "phrase", "gap64"} {
		for _, r := range qData(set) {
			for j := range 4 {
				start, _, ok := strings.Cut(r.prompt(j), "。")
				if !ok {
					t.Fatal(r.id())
				}
				clauses[start+"。"] = true
				lengths[len([]rune(start))+1] = true
			}
		}
	}
	works, chars, hits := 0, 0, 0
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
			for j, c := range text {
				if c != '。' {
					continue
				}
				for n := range lengths {
					if j+1 >= n && clauses[string(text[j+1-n:j+1])] {
						hits++
					}
				}
			}
		}
	}
	if works != 457 || chars != 12578913 {
		t.Fatal("corpus mismatch", works, chars)
	}
	t.Log("train works", works, "characters", chars, "different premises", len(clauses), "matches", hits)
	if hits != 0 {
		t.Fatal("premise overlap")
	}
}
